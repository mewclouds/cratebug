package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"cratebug-viva/internal/workspace"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type installGroup struct {
	destination string
	bundles     []workspace.Bundle
}

type workspaceTask struct {
	sources       []string
	installs      []workspace.Bundle
	installGroups []installGroup
	changes       []workspace.Change
	folder        *workspace.FolderChange
	destination   string
	library       string
}

func runWorkspaceTask(ctx context.Context, task *workspaceTask) (bundles []workspace.Bundle, err error) {
	if task.sources != nil {
		bundles, err := workspace.PrepareInstall(ctx, task.sources)
		if err == nil {
			if settings, settingsErr := settingsPath(); settingsErr == nil {
				// Missing portrait data must not block installation.
				_ = workspace.InspectBundles(ctx, bundles, filepath.Join(filepath.Dir(settings), "character-ids.json"))
			}
		}
		return bundles, err
	}
	settings, err := settingsPath()
	if err != nil {
		return nil, err
	}
	config := filepath.Dir(settings)
	folder, err := workspace.OpenLibrary(task.library, config)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, folder.Close()) }()
	switch {
	case task.folder != nil:
		err = folder.ChangeFolder(ctx, *task.folder)
	case task.installGroups != nil:
		for _, group := range task.installGroups {
			if err = folder.Install(ctx, group.destination, group.bundles); err != nil {
				break
			}
		}
	case task.installs != nil:
		err = folder.Install(ctx, task.destination, task.installs)
	default:
		err = folder.Apply(ctx, task.changes)
	}
	return nil, err
}

func (a *app) canEdit() bool {
	return a.location.ready() && a.workTask == nil
}

func (a *app) refreshing() bool {
	return a.location.loading() && len(a.mods) > 0
}

// Keep controls visible during a refresh. Actions still check canEdit.
func (a *app) chromeEditable() bool {
	return a.canEdit() || a.refreshing()
}

func (a *app) taskLibrary() string {
	return a.location.Path
}

func (a *app) showError(title string, err error) { a.toaster.Show(title, err.Error(), ui.ToastError) }

func (f *Folders) relative(id Folder) (string, bool) {
	if id == Root {
		return "", true
	}
	node := f.node(id)
	if node == nil {
		return "", false
	}
	parent, ok := f.relative(node.Parent)
	return filepath.Join(parent, node.Name), ok
}

func (a *app) chooseInstall() {
	paths, err := openModFiles(vapp.OpenFileOptions{Title: "Choose mods to install", AllowMultiple: true,
		Filters: []vapp.FileFilter{{Name: "Mod files", Pattern: "*.zip;*.pak;*.utoc;*.ucas"}}})
	if errors.Is(err, vapp.ErrCanceled) {
		return
	}
	if err != nil {
		a.showError("Could not choose mod files", err)
		return
	}
	a.prepareInstall(paths)
}

func (a *app) prepareInstall(paths []string) {
	if len(paths) == 0 || !a.canEdit() || a.op != nil {
		return
	}
	a.op = &operation{Title: "Install mods", Request: operationRequest{Kind: requestInstall}, Phase: phaseRunning, open: true}
	a.op.Folders = Folders{nodes: slices.Clone(a.folders.nodes), next: a.folders.next}
	a.op.Draft.Folder = a.installFolder()
	folder, ok := a.folders.relative(a.installFolder())
	if !ok {
		a.op.Phase, a.op.Failure = phaseFinished, "The destination folder is unavailable."
		return
	}
	a.drawer = false
	a.workTask = &workspaceTask{sources: slices.Clone(paths), destination: folder, library: a.taskLibrary()}
}

func (a *app) installReview(op *operation, bundles []workspace.Bundle, folder string) {
	op.installBundles = bundles
	if len(op.installFolders) != len(bundles) {
		defaultFolder := op.folderIDForRelative(folder)
		op.installFolders = make([]Folder, len(bundles))
		for index := range op.installFolders {
			op.installFolders[index] = defaultFolder
		}
	}
	if len(op.installSelected) != len(bundles) {
		op.installSelected = make([]bool, len(bundles))
		for index := range op.installSelected {
			op.installSelected[index] = true
		}
	}
	op.Installs = nil
	op.installAssignments = nil
	op.Plan.Entries = nil
	op.InstallDestination = folder
	occupied := map[string]bool{}
	for _, existing := range a.entries {
		occupied[workspace.EntryKey(existing.Folder, existing.Name)] = true
		display, _ := workspace.NamePriority(existing.Name)
		occupied[workspace.EntryKey(existing.Folder, display)] = true
	}
	for index, bundle := range bundles {
		destination := op.installFolders[index]
		relative, ok := op.Folders.relative(destination)
		if !ok {
			relative = folder
			destination = Root
		}
		key := workspace.EntryKey(relative, bundle.Name)
		display, _ := workspace.NamePriority(bundle.Name)
		displayKey := workspace.EntryKey(relative, display)
		var details []string
		status := entryReady
		selectable := !bundle.Incomplete && !occupied[key] && !occupied[displayKey]
		switch {
		case bundle.Incomplete:
			details = append(details, "Missing files")
			status = entrySkipped
		case occupied[key] || occupied[displayKey]:
			details = append(details, "Name already in use")
			status = entrySkipped
		case !op.installSelected[index]:
			details = append(details, "Not selected")
			status = entrySkipped
		default:
			occupied[key] = true
			occupied[displayKey] = true
			op.Installs = append(op.Installs, bundle)
			op.installAssignments = append(op.installAssignments, installAssignment{Bundle: bundle, Folder: relative})
		}
		if bundle.HeroName != "" {
			details = append(details, bundle.HeroName)
			if bundle.SkinName != "" {
				details = append(details, bundle.SkinName)
			}
		}
		if bundle.Category != "" && bundle.Category != "Unknown" && bundle.Category != "Uncategorized" {
			details = append(details, bundle.Category)
		}
		entry := note(display, strings.Join(details, " · "), status)
		entry.selectable = selectable
		entry.Item = Mod{ID: index, Folder: destination, Name: display, Portrait: bundle.Portrait, Hero: bundle.Hero, Category: bundle.Category}
		op.Plan.Entries = append(op.Plan.Entries, entry)
	}
	op.Phase = phaseReview
}

func (op *operation) folderIDForRelative(relative string) Folder {
	// Compare through relative(), not option.Path: option paths join
	// with "/" for display, while destinations arrive from relative()
	// with OS separators, so nested folders would never match.
	for _, option := range op.Folders.options() {
		if path, ok := op.Folders.relative(option.ID); ok && path == relative {
			return option.ID
		}
	}
	return Root
}

func (a *app) startWorkspaceOperation(op *operation) {
	if detectGameRunning() {
		op.Phase, op.Failure = phaseFinished, "Close Marvel Rivals before changing mods."
		return
	}
	if !a.canEdit() {
		op.Phase, op.Failure = phaseFinished, "The library is unavailable or locked."
		return
	}
	if op.Installs != nil {
		if len(op.installAssignments) > 0 {
			var groups []installGroup
			positions := map[string]int{}
			for _, assignment := range op.installAssignments {
				position, exists := positions[assignment.Folder]
				if !exists {
					position = len(groups)
					positions[assignment.Folder] = position
					groups = append(groups, installGroup{destination: assignment.Folder})
				}
				groups[position].bundles = append(groups[position].bundles, assignment.Bundle)
			}
			a.workTask = &workspaceTask{installGroups: groups, library: a.taskLibrary()}
		} else {
			a.workTask = &workspaceTask{installs: op.Installs, destination: op.InstallDestination, library: a.taskLibrary()}
		}
		return
	}
	var changes []workspace.Change
	for _, entry := range op.Plan.Entries {
		if entry.Status != entryReady || entry.Change == changeNone {
			continue
		}
		item := entry.Item
		before, exists := a.entries[item.ID]
		folder, hasFolder := op.Folders.relative(item.Folder)
		if !exists || !hasFolder || !slices.Equal(op.Original, a.mods) {
			op.Phase, op.Failure = phaseFinished, "The library changed since review. Rescan and try again."
			return
		}
		changes = append(changes, workspace.Change{Before: before, Folder: folder, Name: item.Name, Priority: item.Priority, Enabled: item.Enabled, Tags: item.Tags, Delete: entry.Change == changeDelete})
	}
	if len(changes) == 0 {
		op.Phase, op.Failure = phaseFinished, "No changes to apply."
		return
	}
	a.workTask = &workspaceTask{changes: changes, library: a.taskLibrary()}
}

func (a *app) workspaceWork(c ui.C) {
	task := a.workTask
	if task == nil {
		return
	}
	ui.Effect(c, a.work, task)
	bundles, err, done := a.work.Take()
	if !done {
		return
	}
	a.workTask = nil
	if task.folder != nil {
		if err != nil {
			a.showError("Could not change the folder", err)
		}
		a.rescan()
		return
	}
	op := a.op
	if op == nil {
		panic("workspace task without an operation dialog")
	}
	if task.sources != nil && err == nil {
		a.installReview(op, bundles, task.destination)
		return
	}
	op.Phase = phaseFinished
	if err != nil {
		op.Failure = err.Error()
	}
	// A Nexus temp file is dead once its prepare failed or its install
	// attempt finished; the review path above keeps it alive meanwhile.
	if (task.sources != nil && err != nil) || task.installs != nil || task.installGroups != nil {
		op.cleanupNexus()
	}
	if task.sources == nil {
		a.rescan()
	}
}
