package main

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"cratebug-viva/icons"
	"cratebug-viva/internal/gamerun"
	"cratebug-viva/internal/workspace"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type folderEditor struct {
	Action      folderAction
	Folder      Folder
	Name        string
	Destination Folder
	Error       string
	Accepted    bool
	acceptedAt  time.Duration
	open        bool
	fileCount   int
	counted     bool
	countPath   *string
	countError  string
}

func countFolderMods(folders Folders, mods []Mod) map[Folder]int {
	parents := make(map[Folder]Folder, len(folders.nodes))
	for _, node := range folders.nodes {
		parents[node.ID] = node.Parent
	}
	counts := make(map[Folder]int, len(folders.nodes)+1)
	for _, item := range mods {
		counts[item.Folder]++
		for parent := parents[item.Folder]; parent != Root; parent = parents[parent] {
			counts[parent]++
		}
	}
	return counts
}

func (a *app) folderRows(c ui.C) {
	clear(a.folderIDs)
	ui.Row(c).Height(30).Shrink(0).PadLeft(sidebarPadding).PadRight(4).MarginTop(14).Items(ui.Center).Justify(ui.Between).Children(func() {
		a.sectionLabel(c, "Folders")
		if a.chromeEditable() {
			add := ui.Row(c).Size(24, 24).Shrink(0).Center().Radius(a.p.ControlRadius).Hit(ui.ID(c), "New folder").Tooltip("New folder")
			a.interactive(add, a.p.Surface, a.p.SurfaceHover)
			if add.Children(func() { ui.Icon(c, icons.Plus).Size(iconSize, iconSize).Color(a.p.MutedForeground) }).Clicked() {
				a.openFolderEditor(folderNew, a.installFolder(), Root, false)
			}
		}
	})
	scroll := ui.Scroll(c).Grow(1).Shrink(1).Gap(2)
	if a.winterFrost() {
		scroll.PadTop(3)
	}
	scroll.Children(func() {
		for _, each := range a.folders.visible(a.expanded) {
			a.folderRow(c, each.ID, each.Depth)
		}
	})
}

func (a *app) folderRow(c ui.C, folder Folder, depth int) {
	p := &a.p
	const indent = 14
	shown := min(depth, 6)
	name := a.folders.displayName(folder)
	active := a.page == PageLibrary && a.scope == Scope{Kind: scopeFolder, Folder: folder}
	expandable := folder != Root && a.folders.hasChildren(folder)
	expanded := a.expanded[folder]
	var accessory func()
	if expandable {
		accessory = func() {
			icon, verb := icons.ChevronRight, "Show"
			if expanded {
				icon, verb = icons.ChevronDown, "Hide"
			}
			label := fmt.Sprintf("%s subfolders of %s", verb, name)
			toggle := ui.Row(c).Size(24, 24).Shrink(0).Center().Radius(a.p.ControlRadius).Hit(ui.ID(c), label).Tooltip(label)
			a.interactive(toggle, p.SurfaceHover, p.SurfaceActive)
			if toggle.Children(func() { ui.Icon(c, icon).Size(chevronSize, chevronSize).Color(p.MutedForeground) }).Clicked() {
				a.expanded[folder] = !expanded
			}
		}
	}
	ui.Stack(c.KeyInt(int(folder))).Children(func() {
		for level := range shown {
			ui.Row(c.KeyInt(level)).Absolute().Left(float32(indent*level) + sidebarPadding + 8).Top(-1).Bottom(-1).Width(1).Background(p.Border)
		}
		ui.Row(c).PadLeft(float32(indent * shown)).Children(func() {
			row := ui.Row(c).Grow(1)
			id := ui.ID(c)
			a.folderIDs[id] = folder
			a.navFill(c, row, id, name, icons.Folder, a.folderCounts[folder], active, 1, accessory).Height(a.controlHeight())
			if depth > 0 {
				row.Tooltip(a.folders.displayPath(folder))
			}
			if !a.canEdit() {
				if row.Clicked() {
					a.openScope(Scope{Kind: scopeFolder, Folder: folder})
				}
				return
			}
			if folder != Root {
				row.DragSource(&a.folderDrag)
			}
			row.DropTarget(&a.modDrag, a.acceptModDrop, a.dropMod)
			row.DropTarget(&a.folderDrag, a.acceptFolderDrop, a.dropFolder)
			if a.modDrag.Dragging() && a.modDrag.Target() == id {
				row.Background(p.ListActive)
			}
			if row.Clicked() {
				a.openScope(Scope{Kind: scopeFolder, Folder: folder})
			}
			ui.ContextMenu(c, row, func(menu *ui.MenuItems) {
				if path, ok := a.folders.relative(folder); ok && menu.Item("Show in File Explorer").Icon(icons.FolderOpen).Clicked() {
					a.showInExplorer(c, filepath.Join(a.location.Path, path))
				}
				menu.Separator()
				actions := []folderAction{folderNew}
				if folder != Root {
					actions = []folderAction{folderNew, folderRename, folderMove, folderDelete}
				}
				for _, action := range actions {
					item := menu.Item(action.title())
					if action == folderDelete {
						item = item.Destructive()
					}
					if item.Clicked() {
						a.openFolderEditor(action, folder, Root, false)
					}
				}
			})
		})
	})
}

func (a *app) acceptModDrop(source, target gfx.ID) bool {
	_, ok := a.folderIDs[target]
	return ok
}

func (a *app) dropMod(source, target gfx.ID) {
	folder, ok := a.folderIDs[target]
	if !ok {
		return
	}
	for row, index := range a.visible {
		if a.list.RowID(row) == source {
			a.openOperation(operationRequest{Kind: requestBatch, Batch: batchMoveTo, Folder: folder, IDs: []int{a.mods[index].ID}})
			return
		}
	}
}

func (a *app) acceptFolderDrop(source, target gfx.ID) bool {
	dragged, ok := a.folderIDs[source]
	destination, found := a.folderIDs[target]
	return ok && found && !a.folders.contains(dragged, destination)
}

func (a *app) dropFolder(source, target gfx.ID) {
	if a.acceptFolderDrop(source, target) {
		a.openFolderEditor(folderMove, a.folderIDs[source], a.folderIDs[target], true)
	}
}

// dragGhost paints the name of what is dragged beside the pointer.
func (a *app) dragGhost(c ui.C) {
	label, at := "", gfx.Point{}
	switch {
	case a.modDrag.Dragging():
		at = a.modDrag.At()
		for row, index := range a.visible {
			if a.list.RowID(row) == a.modDrag.Source() {
				label = a.mods[index].Name
			}
		}
	case a.folderDrag.Dragging():
		at = a.folderDrag.At()
		if folder, ok := a.folderIDs[a.folderDrag.Source()]; ok {
			label = a.folders.displayName(folder)
		}
	}
	if label == "" {
		return
	}
	c.Canvas().RequestFrame()
	bounds := gfx.Rect{X: at.X + 12, Y: at.Y + 12, Width: 260, Height: 36}
	ui.Overlay(c, ui.OverlaySpec{Band: ui.LayerDrag, Bounds: bounds}).Children(func() {
		ui.Row(c).Children(func() {
			ui.Text(c, label).FontSize(secondarySize).PadX(12).PadY(8).Radius(a.p.ControlRadius).Background(a.p.Popover).
				Shadow(gfx.ShadowMD).Ellipsis().MaxWidth(260)
		})
	})
}

func (a *app) openFolderEditor(action folderAction, folder, destination Folder, explicit bool) {
	if !a.canEdit() {
		return
	}
	editor := &folderEditor{Action: action, Folder: folder, open: true}
	switch action {
	case folderNew:
		editor.Destination = folder
	case folderDelete:
		if relative, ok := a.folders.relative(folder); ok {
			path := filepath.Join(a.location.Path, relative)
			editor.countPath = &path
		}
	default:
		editor.Name = a.folders.name(folder)
		editor.Destination = Root
		if node := a.folders.node(folder); node != nil {
			editor.Destination = node.Parent
		}
	}
	if explicit {
		editor.Destination = destination
	}
	a.folderEdit = editor
}

func (a *app) submitFolder(editor *folderEditor) {
	if err := gamerun.Check(); err != nil {
		editor.Error = err.Error()
		return
	}
	if !a.canEdit() {
		return
	}
	from, validFrom := a.folders.relative(editor.Folder)
	parent, validParent := a.folders.relative(editor.Destination)
	if !validFrom || !validParent {
		editor.Error = "The selected folder is unavailable."
		return
	}
	change := workspace.FolderChange{From: from, Parent: parent, Name: editor.Name, Delete: editor.Action == folderDelete}
	if editor.Action == folderNew {
		change.From = ""
		a.expanded[editor.Destination] = true
	}
	a.workTask = &workspaceTask{folder: &change, library: a.taskLibrary()}
	a.folderEdit = nil
}

func (a *app) folderDialog(c ui.C) {
	editor := a.folderEdit
	if editor == nil {
		return
	}
	p := &a.p
	if editor.Action == folderDelete {
		a.folderDeleteDialog(c, editor)
		return
	}
	a.modal(c, &editor.open, editor.Action.title(), ui.ModalSpec{Width: 440}, func() {
		ui.Column(c).Gap(16).Children(func() {
			if editor.Action == folderNew {
				a.muted(c, "Create in "+a.folders.displayPath(editor.Destination))
			}
			if editor.Action == folderMove {
				ui.Text(c, a.folders.displayPath(editor.Folder))
				var ids []Folder
				for _, option := range a.folders.options() {
					if !a.folders.contains(editor.Folder, option.ID) {
						ids = append(ids, option.ID)
					}
				}
				choice(a, c, &editor.Destination, ids, a.folders.displayPath, "Destination folder")
			} else {
				if a.input(c, &editor.Name, "Folder name").Placeholder("Folder name").AutoFocus().Submitted() {
					c.After(func() { a.submitFolder(editor) })
				}
			}
			if editor.Error != "" {
				a.callout(c, icons.TriangleAlert, p.Warning, func() { ui.Wrap(c, editor.Error) })
			}
		})
	}, func() {
		if ui.Button(c, "Cancel").Ghost().Radius(a.p.ButtonRadius).Clicked() {
			editor.open = false
		}
		if ui.Button(c, "Apply").Radius(a.p.ButtonRadius).Clicked() {
			c.After(func() { a.submitFolder(editor) })
		}
	})
	if !editor.open && a.folderEdit == editor {
		a.folderEdit = nil
	}
}

func (a *app) folderDeleteDialog(c ui.C, editor *folderEditor) {
	branch := a.folders.branch(editor.Folder)
	count := 0
	for i := range a.mods {
		if branch[a.mods[i].Folder] {
			count++
		}
	}
	if !editor.counted && editor.countPath != nil {
		ui.Effect(c, a.folderFileCount, editor.countPath)
		if files, err, done := a.folderFileCount.Take(); done {
			editor.counted, editor.fileCount = true, files
			if err != nil {
				editor.countError = err.Error()
			}
		}
	}
	canvas := c.Canvas()
	wait := 0
	if a.prefs.ConfirmationDelay && editor.Accepted {
		wait = confirmationSeconds(canvas.Now(), editor.acceptedAt)
		if wait > 0 {
			canvas.RequestFrame()
		}
	}
	a.modal(c, &editor.open, editor.Action.title(), ui.ModalSpec{Width: 440}, func() {
		ui.Column(c).Gap(16).Children(func() {
			ui.Wrap(c, fmt.Sprintf("Delete %s and all its contents?", a.folders.path(editor.Folder)))
			if workspace.RecycleBin != nil {
				a.muted(c, "The folder goes to the Recycle Bin.")
			} else {
				ui.Wrap(c, "Cratebug saves a recovery copy of every file, including files that aren't mods.").Color(a.p.MutedForeground)
			}
			switch {
			case editor.countError != "":
				ui.Wrap(c, editor.countError).Color(a.p.Warning)
			case editor.counted:
				a.muted(c, modCount(count)+" · "+plural(editor.fileCount, "file", "files"))
			default:
				a.muted(c, "Counting files…")
			}
			if ui.Checkbox(c, &editor.Accepted, "I reviewed the folder and its contents.").Changed() {
				editor.acceptedAt = canvas.Now()
				if editor.Accepted && a.prefs.ConfirmationDelay {
					wait = confirmationSeconds(canvas.Now(), editor.acceptedAt)
					canvas.RequestFrame()
				}
			}
		})
	}, func() {
		if ui.Button(c, "Cancel").Ghost().Radius(a.p.ButtonRadius).Clicked() {
			editor.open = false
		}
		label := "Delete"
		if wait > 0 && editor.Accepted {
			label = fmt.Sprintf("%s (%ds)", label, wait)
		}
		if ui.Button(c, label).Icon(icons.Trash).Radius(a.p.ButtonRadius).Destructive().Disabled(!editor.Accepted || wait > 0).Clicked() {
			c.After(func() { a.submitFolder(editor) })
		}
	})
	if !editor.open && a.folderEdit == editor {
		a.folderEdit = nil
	}
}

func countFolderFiles(ctx context.Context, root *string) (int, error) {
	count := 0
	err := filepath.WalkDir(*root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			count++
		}
		return nil
	})
	return count, err
}
