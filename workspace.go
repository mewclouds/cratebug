package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"cratebug-viva/icons"
	"cratebug-viva/internal/library"
	"cratebug-viva/internal/workspace"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type workspaceTask struct {
	sources       []string
	installGroups []workspace.InstallGroup
	changes       []workspace.Change
	batchRows     []int
	folder        *workspace.FolderChange
	toggle        *toggleWrite
	destination   string
	library       string
}

type workspaceResult struct {
	bundles     []workspace.Bundle
	failures    []error
	snapshot    library.Snapshot
	fingerprint string
}

type toggleWrite struct {
	snapshot library.Snapshot
	index    int
}

func runWorkspaceTask(ctx context.Context, task *workspaceTask) (result workspaceResult, err error) {
	if task.sources != nil {
		bundles, err := workspace.PrepareInstall(ctx, task.sources)
		if err == nil {
			if settings, settingsErr := settingsPath(); settingsErr == nil {
				// Missing portrait data must not block installation.
				_ = workspace.InspectBundles(ctx, bundles, filepath.Join(filepath.Dir(settings), "character-ids.json"))
			}
		}
		return workspaceResult{bundles: bundles}, err
	}
	settings, err := settingsPath()
	if err != nil {
		return result, err
	}
	config := filepath.Dir(settings)
	folder, err := workspace.OpenLibrary(task.library, config)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, folder.Close()) }()
	switch {
	case task.folder != nil:
		err = folder.ChangeFolder(ctx, *task.folder)
	case task.installGroups != nil:
		err = folder.InstallBatch(ctx, task.installGroups)
	case task.batchRows != nil:
		result.failures, err = folder.ApplyEach(ctx, task.changes)
	default:
		err = folder.Apply(ctx, task.changes)
	}
	if err == nil && task.toggle != nil {
		result.snapshot = task.toggle.snapshot.WithEnabled(task.toggle.index, task.changes[0].Enabled)
		result.fingerprint = snapshotFingerprint(result.snapshot)
	}
	return result, err
}

func (a *app) canEdit() bool {
	return a.location.ready() && a.workTask == nil
}

func (a *app) refreshing() bool {
	return a.location.loading() && len(a.mods) > 0
}

// Keep controls visible during a refresh. Actions still check canEdit.
func (a *app) chromeEditable() bool {
	return a.canEdit() || a.refreshing() || a.togglingMod()
}

func (a *app) togglingMod() bool {
	return a.workTask != nil && a.workTask.toggle != nil
}

func (a *app) taskLibrary() string {
	return a.location.Path
}

func (a *app) showError(title string, err error) { a.toaster.Show(title, err.Error(), ui.ToastError) }

func (a *app) showInExplorer(c ui.C, path string) {
	a.revealRequest = &path
	c.Canvas().RequestFrame()
}

func (a *app) revealingPath(c ui.C) {
	if a.revealRequest == nil {
		return
	}
	ui.Effect(c, a.revealEffect, a.revealRequest)
	if _, err, done := a.revealEffect.Take(); done {
		a.revealRequest = nil
		if err != nil {
			a.showError("Could not show path in File Explorer", err)
		}
	}
}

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
	if !a.canEdit() {
		return
	}
	paths, err := openModFiles(vapp.OpenFileOptions{Title: "Choose mods to install", AllowMultiple: true,
		Filters: []vapp.FileFilter{{Name: "Mod files", Pattern: "*.zip;*.rar;*.7z;*.tar;*.tar.gz;*.tgz;*.tar.bz2;*.tbz2;*.tar.xz;*.txz;*.tar.zst;*.tzst;*.pak;*.utoc;*.ucas"}}})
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

func (a *app) installDrop(c ui.C) {
	ready := a.canEdit() && a.op == nil && a.folderEdit == nil && a.nexusDlg == nil
	files, paths := a.drop.Dropped()
	if len(files) > 0 || len(paths) > 0 {
		switch {
		case ready && len(paths) > 0:
			a.prepareInstall(paths)
		case a.location.Path == "":
			a.showError("Could not install dropped files", errors.New("Choose a mod folder first."))
		default:
			a.showError("Could not install dropped files", errors.New("Wait until the library and any open review are ready."))
		}
	}
	if a.drop.Over() && ready {
		ui.Row(c).Absolute().Left(0).Right(0).Bottom(24).Center().Children(func() {
			ui.Row(c).PadX(16).PadY(10).Items(ui.Center).Gap(8).Radius(a.p.ControlRadius).
				Background(a.p.SurfaceActive).Border(1, a.p.Border).Children(func() {
				ui.Icon(c, icons.Download).Size(iconSize, iconSize).Color(a.p.Primary)
				ui.Text(c, "Drop to review")
			})
		})
	}
}

func (a *app) toggleMod(item *Mod, enabled bool) {
	before, exists := a.entries[item.ID]
	if !exists || !a.canEdit() || a.op != nil || item.Ambiguous || item.Orphaned {
		return
	}
	index := slices.IndexFunc(a.mods, func(mod Mod) bool { return mod.ID == item.ID })
	if index < 0 || index >= len(a.librarySnapshot.Entries) {
		return
	}
	a.workTask = &workspaceTask{
		library: a.taskLibrary(),
		toggle:  &toggleWrite{snapshot: a.librarySnapshot, index: index},
		changes: []workspace.Change{{
			Before: before, Name: item.Name, Folder: before.Folder, Enabled: enabled, Priority: item.Priority, Tags: item.Tags,
		}},
	}
}

func (a *app) finishToggle(index int, result workspaceResult) {
	a.librarySnapshot = result.snapshot
	a.watchBaseline = result.fingerprint
	item := &a.mods[index]
	item.Enabled = result.snapshot.Entries[index].Enabled
	a.files[item.ID][0].Name = result.snapshot.Entries[index].Pak
	for index, entry := range result.snapshot.Entries {
		mod := &a.mods[index]
		mod.Conflict = entry.ConflictCount > 0
		a.entries[mod.ID] = entry
	}
	a.conflictGroups = libraryConflicts(result.snapshot, a.mods)
	a.conflictUnavailable = result.snapshot.ConflictUnavailable
	a.location.Unchecked = result.snapshot.ConflictUnavailable
	a.touch()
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
	if len(op.installNames) != len(bundles) {
		op.installNames = make([]string, len(bundles))
		op.installReplace = make([]bool, len(bundles))
		for index, bundle := range bundles {
			op.installNames[index], _ = workspace.NamePriority(bundle.Name)
		}
	}
	op.Installs = nil
	op.installAssignments = nil
	op.Plan.Entries = nil
	op.InstallDestination = folder
	occupied := map[string][]library.Entry{}
	for _, existing := range a.entries {
		key := workspace.InstallKey(existing.Folder, existing.Name)
		occupied[key] = append(occupied[key], existing)
	}
	planned := map[string]bool{}
	for index, bundle := range bundles {
		destination := op.installFolders[index]
		relative, ok := op.Folders.relative(destination)
		if !ok {
			relative = folder
			destination = Root
		}
		display := strings.TrimSpace(op.installNames[index])
		renamed, nameErr := bundle.Renamed(display)
		key := workspace.InstallKey(relative, renamed.Name)
		collisions := occupied[key]
		var details []string
		status := entryReady
		replaceable := !bundle.Incomplete && nameErr == nil && !planned[key] && len(collisions) == 1 &&
			!collisions[0].Ambiguous && !collisions[0].Orphaned && collisions[0].Pak != ""
		replacing := replaceable && op.installReplace[index]
		selectable := !bundle.Incomplete && nameErr == nil && !planned[key] && (len(collisions) == 0 || replacing)
		switch {
		case bundle.Incomplete:
			details = append(details, "Missing files")
			status = entrySkipped
		case nameErr != nil:
			details = append(details, nameErr.Error())
			status = entrySkipped
		case planned[key] || (len(collisions) != 0 && !replacing):
			details = append(details, "Name already in use")
			status = entrySkipped
		case !op.installSelected[index]:
			details = append(details, "Not selected")
			status = entrySkipped
		default:
			planned[key] = true
			if replacing {
				renamed = renamed.Replacing(collisions[0])
			}
			op.Installs = append(op.Installs, renamed)
			op.installAssignments = append(op.installAssignments, installAssignment{Bundle: renamed, Folder: relative})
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
		entry.replaceable = replaceable
		entry.Item = Mod{ID: index, Folder: destination, Name: display, Portrait: bundle.Portrait, Hero: bundle.Hero, Category: bundle.Category}
		op.Plan.Entries = append(op.Plan.Entries, entry)
	}
	op.planVersion++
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
	if !a.canEdit() {
		op.Phase, op.Failure = phaseFinished, "The library is unavailable or locked."
		return
	}
	if op.Installs != nil {
		if len(op.installAssignments) > 0 {
			var groups []workspace.InstallGroup
			positions := map[string]int{}
			for _, assignment := range op.installAssignments {
				position, exists := positions[assignment.Folder]
				if !exists {
					position = len(groups)
					positions[assignment.Folder] = position
					groups = append(groups, workspace.InstallGroup{Folder: assignment.Folder})
				}
				groups[position].Bundles = append(groups[position].Bundles, assignment.Bundle)
			}
			a.workTask = &workspaceTask{installGroups: groups, library: a.taskLibrary()}
		} else {
			a.workTask = &workspaceTask{
				installGroups: []workspace.InstallGroup{{Folder: op.InstallDestination, Bundles: op.Installs}},
				library:       a.taskLibrary(),
			}
		}
		return
	}
	var changes []workspace.Change
	var batchRows []int
	if !slices.Equal(op.Original, a.mods) {
		op.Phase, op.Failure = phaseFinished, "The library changed since review. Rescan and try again."
		return
	}
	for index, entry := range op.Plan.Entries {
		if entry.Status != entryReady || entry.Change == changeNone {
			continue
		}
		item := entry.Item
		before, exists := a.entries[item.ID]
		folder, hasFolder := op.Folders.relative(item.Folder)
		if !exists || !hasFolder {
			op.Phase, op.Failure = phaseFinished, "The library changed since review. Rescan and try again."
			return
		}
		changes = append(changes, workspace.Change{Before: before, Folder: folder, Name: item.Name, Priority: item.Priority, Enabled: item.Enabled, Tags: item.Tags, Delete: entry.Change == changeDelete})
		if op.partialBatch() {
			batchRows = append(batchRows, index)
		}
	}
	if len(changes) == 0 {
		op.Phase, op.Failure = phaseFinished, "No changes to apply."
		return
	}
	a.workTask = &workspaceTask{changes: changes, batchRows: batchRows, library: a.taskLibrary()}
}

func (a *app) workspaceWork(c ui.C) {
	task := a.workTask
	if task == nil {
		return
	}
	ui.Effect(c, a.work, task)
	result, err, done := a.work.Take()
	if !done {
		return
	}
	a.workTask = nil
	if task.toggle != nil {
		if err != nil {
			a.showError("Could not change mod status", err)
		} else {
			a.finishToggle(task.toggle.index, result)
		}
		return
	}
	if task.folder != nil {
		if err != nil {
			a.showError("Could not change the folder", err)
		}
		a.rescan()
		return
	}
	op := a.op
	if op == nil {
		if err != nil {
			a.showError("Could not change mod status", err)
		}
		a.rescan()
		return
	}
	if task.sources != nil && err == nil {
		a.installReview(op, result.bundles, task.destination)
		return
	}
	op.Phase = phaseFinished
	if err != nil {
		op.Failure = err.Error()
	}
	for index, failure := range result.failures {
		if failure != nil {
			entry := &op.Plan.Entries[task.batchRows[index]]
			entry.Status = entryFailed
			entry.Detail = failure.Error()
		}
	}
	// A Nexus temp file is dead once its prepare failed or its install
	// attempt finished; the review path above keeps it alive meanwhile.
	if (task.sources != nil && err != nil) || task.installGroups != nil {
		op.cleanupNexus()
	}
	if task.sources == nil {
		a.rescan()
	}
}
