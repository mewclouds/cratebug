package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"cratebug-viva/icons"
	"cratebug-viva/internal/workspace"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	reviewPageSize    = 10
	confirmationDelay = 3 * time.Second
)

type requestKind int

const (
	requestInstall requestKind = iota
	requestEdit
	requestBatch
)

type batchAction int

const (
	batchEnable batchAction = iota
	batchDisable
	batchMove
	batchMoveTo
	batchPriority
	batchTags
	batchDelete
)

var batchOptions = []batchAction{batchEnable, batchDisable, batchMove, batchPriority, batchTags}

func (b batchAction) label() string {
	return [...]string{"Enable mods…", "Disable mods…", "Move to folder…", "Move to folder…", "Change priority…", "Replace tags…", "Delete mods…"}[b]
}

func (b batchAction) title() string {
	return [...]string{"Enable mods", "Disable mods", "Move mods", "Move mods", "Change priority", "Replace tags", "Delete mods"}[b]
}

func (b batchAction) needsOptions() bool {
	return b == batchMove || b == batchPriority || b == batchTags
}

type operationRequest struct {
	Kind   requestKind
	Folder Folder
	IDs    []int
	Batch  batchAction
}

type draftKind int

const (
	draftNone draftKind = iota
	draftEdit
	draftBatch
)

type draft struct {
	Kind       draftKind
	Folder     Folder
	Subtitle   string
	Incomplete bool
	Name       string
	Priority   string
	Tags       string
	Action     batchAction
	Value      string
}

type entryStatus int

const (
	entryReady entryStatus = iota
	entrySkipped
	entryBlocked
	entryFailed
)

type changeKind int

const (
	changeNone changeKind = iota
	changeAdd
	changeUpdate
	changeDelete
)

type entry struct {
	Name   string
	Detail string
	Status entryStatus
	Change changeKind
	Item   Mod
	// selectable marks install entries the user may toggle. It is false
	// for incomplete bundles and name collisions.
	selectable  bool
	replaceable bool
}

func note(name, detail string, status entryStatus) entry {
	return entry{Name: name, Detail: detail, Status: status}
}

func change(name, detail string, kind changeKind, item Mod) entry {
	return entry{Name: name, Detail: detail, Change: kind, Item: item}
}

type plan struct {
	Entries     []entry
	Destructive bool
}

func (p *plan) ready() int {
	count := 0
	for _, each := range p.Entries {
		if each.Status == entryReady {
			count++
		}
	}
	return count
}

func (p *plan) blocked() bool {
	for _, each := range p.Entries {
		if each.Status == entryBlocked {
			return true
		}
	}
	return false
}

func (p *plan) hasChanges() bool {
	for _, each := range p.Entries {
		if each.Change != changeNone {
			return true
		}
	}
	return false
}

type phase int

const (
	phaseConfigure phase = iota
	phaseReview
	phaseRunning
	phaseFinished
)

// installAssignment is one ready bundle and its chosen destination
// folder (relative to the library root, "" for root).
type installAssignment struct {
	Bundle workspace.Bundle
	Folder string
}

type operation struct {
	Request            operationRequest
	Installs           []workspace.Bundle
	InstallDestination string
	installBundles     []workspace.Bundle
	// installFolders holds the chosen destination folder per bundle,
	// parallel to installBundles (and to Plan.Entries during review).
	installFolders []Folder
	// installSelected holds the chosen inclusion per bundle, parallel to
	// installBundles. Deselected ready bundles show as skipped.
	installSelected  []bool
	installNames     []string
	installReplace   []bool
	installNaming    int
	installNameDraft string
	// installAssignments is the ready-to-apply subset with destinations.
	installAssignments []installAssignment
	Title              string
	Original           []Mod
	Folders            Folders
	Delay              bool
	Draft              draft
	Phase              phase
	Failure            string
	Plan               plan
	Acknowledged       bool
	since              time.Duration
	Filter             string
	lastFilter         string
	Page               int
	open               bool
	folderOptionIDs    []Folder
	folderLabels       map[Folder]string
	folderLabelFn      func(Folder) string
	filteredIdx        []int
	filteredQuery      string
	filteredPlanLen    int
	filteredVersion    int
	planVersion        int

	// nexusCleanup removes the temp file a Nexus download staged for this
	// install. Called once the install attempt ends, however it ends.
	nexusCleanup func()
}

func (o *operation) cleanupNexus() {
	if o.nexusCleanup != nil {
		o.nexusCleanup()
		o.nexusCleanup = nil
	}
}

func (o *operation) ensureFolderOptions() ([]Folder, func(Folder) string) {
	if o.folderOptionIDs == nil {
		options := o.Folders.options()
		o.folderOptionIDs = make([]Folder, len(options))
		o.folderLabels = make(map[Folder]string, len(options))
		for index, option := range options {
			o.folderOptionIDs[index] = option.ID
			o.folderLabels[option.ID] = o.Folders.displayPath(option.ID)
		}
		o.folderLabelFn = func(id Folder) string {
			if label, ok := o.folderLabels[id]; ok {
				return label
			}
			return o.Folders.displayPath(id)
		}
	}
	return o.folderOptionIDs, o.folderLabelFn
}

func (o *operation) matchedIndices() []int {
	query := strings.ToLower(strings.TrimSpace(o.Filter))
	if o.filteredIdx != nil && o.filteredQuery == query && o.filteredPlanLen == len(o.Plan.Entries) && o.filteredVersion == o.planVersion {
		return o.filteredIdx
	}
	matches := make([]int, 0, len(o.Plan.Entries))
	for index := range o.Plan.Entries {
		each := &o.Plan.Entries[index]
		if query == "" || strings.Contains(strings.ToLower(each.Name), query) || strings.Contains(strings.ToLower(each.Detail), query) {
			matches = append(matches, index)
		}
	}
	o.filteredIdx = matches
	o.filteredQuery = query
	o.filteredPlanLen = len(o.Plan.Entries)
	o.filteredVersion = o.planVersion
	return matches
}

func validName(name, original string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if name != original && len([]rune(name)) > 120 {
		return false
	}
	for _, character := range name {
		if unicode.IsControl(character) || strings.ContainsRune(`/\:*?"<>|`, character) {
			return false
		}
	}
	return true
}

func destinationMatches(item *Mod, folder Folder, name string) bool {
	return item.Folder == folder && strings.EqualFold(item.Name, name)
}

func (a *app) openOperation(request operationRequest) {
	if !a.canEdit() {
		return
	}
	a.drawer = false
	op := &operation{
		Request:  request,
		Original: slices.Clone(a.mods),
		Folders:  Folders{nodes: slices.Clone(a.folders.nodes), next: a.folders.next},
		Delay:    a.prefs.ConfirmationDelay,
		open:     true,
	}
	find := func(id int) *Mod {
		for i := range op.Original {
			if op.Original[i].ID == id {
				return &op.Original[i]
			}
		}
		return nil
	}
	switch request.Kind {
	case requestEdit:
		op.Title = "Edit mod"
		if len(request.IDs) == 1 {
			if item := find(request.IDs[0]); item != nil {
				op.Draft = draft{Kind: draftEdit, Subtitle: item.Subtitle, Incomplete: item.Incomplete, Folder: item.Folder,
					Name: item.Name, Priority: strconv.Itoa(item.Priority), Tags: item.Tags}
			}
		}
	case requestBatch:
		op.Title = request.Batch.title()
		if len(request.IDs) == 1 && strings.HasSuffix(op.Title, " mods") {
			op.Title = strings.TrimSuffix(op.Title, "s")
		}
		if request.Batch.needsOptions() {
			var existing *Mod
			if len(request.IDs) == 1 {
				existing = find(request.IDs[0])
			}
			value := ""
			switch request.Batch {
			case batchPriority:
				value = "1"
				if existing != nil {
					value = strconv.Itoa(existing.Priority)
				}
			case batchTags:
				if existing != nil {
					value = existing.Tags
				}
			}
			folder := Root
			if existing != nil {
				folder = existing.Folder
			}
			op.Draft = draft{Kind: draftBatch, Action: request.Batch, Folder: folder, Value: value}
		}
	}
	if op.Draft.Kind == draftNone {
		op.Phase = phaseReview
		op.Plan = op.buildPlan()
	}
	a.op = op
}

func (o *operation) find(id int) *Mod {
	for i := range o.Original {
		if o.Original[i].ID == id {
			return &o.Original[i]
		}
	}
	return nil
}

func missingPlan() plan {
	return plan{Entries: []entry{note("Mod not found", "Rescan your library and try again.", entryBlocked)}}
}

func (o *operation) buildPlan() plan {
	switch o.Request.Kind {
	case requestEdit:
		return o.editPlan()
	case requestBatch:
		return o.batchPlan()
	}
	return missingPlan()
}

func parsePriority(value string) (int, bool) {
	priority, err := strconv.ParseUint(strings.TrimSpace(value), 10, 16)
	return int(priority), err == nil
}

func (o *operation) changeDetail(before, after *Mod) string {
	var changes []string
	if before.Name != after.Name {
		changes = append(changes, "Rename to "+after.Name)
	}
	if before.Folder != after.Folder {
		changes = append(changes, "Move from "+o.Folders.path(before.Folder)+" to "+o.Folders.path(after.Folder))
	}
	if before.Priority != after.Priority {
		changes = append(changes, fmt.Sprintf("Priority %d to %d", before.Priority, after.Priority))
	}
	if before.Tags != after.Tags {
		if after.Tags == "" {
			changes = append(changes, "Clear tags")
		} else {
			changes = append(changes, "Tags: "+after.Tags)
		}
	}
	if before.Enabled != after.Enabled {
		changes = append(changes, o.Folders.path(before.Folder))
	}
	return strings.Join(changes, " · ")
}

func (o *operation) editPlan() plan {
	if len(o.Request.IDs) != 1 || o.Draft.Kind != draftEdit {
		return missingPlan()
	}
	existing := o.find(o.Request.IDs[0])
	if existing == nil {
		return missingPlan()
	}
	name, tags, folder := strings.TrimSpace(o.Draft.Name), strings.TrimSpace(o.Draft.Tags), o.Draft.Folder
	priority, parsed := parsePriority(o.Draft.Priority)
	limit := workspace.MaxPriority(existing.Name, 12)
	taken := false
	for i := range o.Original {
		if o.Original[i].ID != existing.ID && destinationMatches(&o.Original[i], folder, name) {
			taken = true
		}
	}
	moved := name != existing.Name || folder != existing.Folder
	var result plan
	switch {
	case !validName(name, existing.Name):
		result.Entries = append(result.Entries, note(existing.Name, "Enter a valid mod name.", entryBlocked))
	case !parsed || priority > limit:
		result.Entries = append(result.Entries, note(existing.Name, fmt.Sprintf("Enter a whole number from 0 to %d for priority.", limit), entryBlocked))
	case existing.Ambiguous && (moved || priority != existing.Priority):
		result.Entries = append(result.Entries, note(existing.Name, "Several files match this mod. You can only edit tags.", entryBlocked))
	case existing.Incomplete && (moved || priority != existing.Priority):
		result.Entries = append(result.Entries, note(existing.Name, "Files are missing. You can only edit tags.", entryBlocked))
	case taken && moved:
		result.Entries = append(result.Entries, note(existing.Name, "A mod with this name already exists in that folder.", entryBlocked))
	default:
		next := *existing
		next.Name, next.Folder, next.Priority, next.Tags = name, folder, priority, tags
		if next == *existing {
			result.Entries = append(result.Entries, note(existing.Name, "No changes", entrySkipped))
		} else {
			result.Entries = append(result.Entries, change(existing.Name, o.changeDetail(existing, &next), changeUpdate, next))
		}
	}
	return result
}

func (o *operation) batchPlan() plan {
	action := o.Request.Batch
	result := plan{Destructive: action == batchDelete}
	folder, value := o.Draft.Folder, o.Draft.Value
	if action == batchMoveTo {
		folder = o.Request.Folder
	}
	destinations := map[string]bool{}
	for _, id := range o.Request.IDs {
		existing := o.find(id)
		if existing == nil {
			continue
		}
		if existing.Orphaned {
			result.Entries = append(result.Entries, note(existing.Name, "Missing PAK file", entrySkipped))
			continue
		}
		if existing.Ambiguous && action != batchTags {
			result.Entries = append(result.Entries, note(existing.Name, "Several files match this mod", entrySkipped))
			continue
		}
		// Enable/disable and delete work on incomplete bundles (they only
		// rename or remove present files); organize actions do not.
		if existing.Incomplete && slices.Contains([]batchAction{batchMove, batchMoveTo, batchPriority}, action) {
			result.Entries = append(result.Entries, note(existing.Name, "Missing files", entrySkipped))
			continue
		}
		if action == batchDelete {
			result.Entries = append(result.Entries, change(existing.Name, o.Folders.path(existing.Folder), changeDelete, *existing))
			continue
		}
		next := *existing
		switch action {
		case batchEnable:
			next.Enabled = true
		case batchDisable:
			next.Enabled = false
		case batchMove, batchMoveTo:
			next.Folder = folder
			if folder != existing.Folder {
				taken := false
				for i := range o.Original {
					if o.Original[i].ID != existing.ID && destinationMatches(&o.Original[i], folder, existing.Name) {
						taken = true
					}
				}
				key := strings.ToLower(existing.Name)
				if taken {
					result.Entries = append(result.Entries, note(existing.Name, "A mod with this name already exists in that folder.", entryBlocked))
					continue
				}
				if destinations[key] {
					result.Entries = append(result.Entries, note(existing.Name, "Two selected mods have the same name.", entryBlocked))
					continue
				}
				destinations[key] = true
			}
		case batchPriority:
			priority, parsed := parsePriority(value)
			limit := workspace.MaxPriority(existing.Name, 12)
			if !parsed || priority > limit {
				result.Entries = append(result.Entries, note(existing.Name, fmt.Sprintf("Enter a whole number from 0 to %d for priority.", limit), entryBlocked))
				continue
			}
			next.Priority = priority
		case batchTags:
			next.Tags = strings.TrimSpace(value)
		}
		if next == *existing {
			result.Entries = append(result.Entries, note(existing.Name, "No changes", entrySkipped))
		} else {
			result.Entries = append(result.Entries, change(existing.Name, o.changeDetail(existing, &next), changeUpdate, next))
		}
	}
	return result
}

func (o *operation) waitSeconds(now time.Duration) int {
	if !o.Delay || !o.Plan.Destructive {
		return 0
	}
	if !o.Acknowledged {
		return 3
	}
	return confirmationSeconds(now, o.since)
}

func confirmationSeconds(now, since time.Duration) int {
	left := confirmationDelay - (now - since)
	if left <= 0 {
		return 0
	}
	return int((left + time.Second - 1) / time.Second)
}

func (o *operation) canStart(now time.Duration) bool {
	return o.installNaming == 0 && o.Plan.ready() > 0 && (!o.Plan.blocked() || o.partialBatch()) &&
		(!o.Plan.Destructive || (o.Acknowledged && o.waitSeconds(now) == 0))
}

func (o *operation) partialBatch() bool {
	return o.Request.Kind == requestBatch && len(o.Request.IDs) > 1
}

func (o *operation) batchOutcome() (mood, string) {
	completed := o.Plan.ready()
	failed, skipped := 0, 0
	for _, entry := range o.Plan.Entries {
		switch entry.Status {
		case entryFailed:
			failed++
		case entrySkipped, entryBlocked:
			skipped++
		}
	}
	if failed == 0 && skipped == 0 {
		return pleased, "Changes applied"
	}
	state := pleased
	if failed > 0 {
		state = worried
	}
	return state, fmt.Sprintf("%d completed · %d failed · %d skipped", completed, failed, skipped)
}

func (a *app) enterReview(op *operation) {
	op.Plan = op.buildPlan()
	op.planVersion++
	op.Filter, op.Page, op.Acknowledged = "", 0, false
	op.Phase = phaseReview
}

func (a *app) operationDialog(c ui.C) {
	op := a.op
	if op == nil {
		return
	}
	canvas := c.Canvas()
	now := canvas.Now()
	if op.Phase == phaseReview && op.Acknowledged && op.waitSeconds(now) > 0 {
		canvas.RequestFrameIn(100 * time.Millisecond)
	}
	a.modal(c, &op.open, op.Title, ui.ModalSpec{Width: 600}, func() {
		limit := max(c.Bounds().Height-200, 235)
		ui.Scroll(c).MaxHeight(limit).PadRight(4).Children(func() {
			switch op.Phase {
			case phaseConfigure:
				a.operationConfigure(c, op)
			case phaseReview:
				a.operationReview(c, op)
			case phaseRunning:
				label := "Applying changes…"
				if a.workTask != nil && a.workTask.sources != nil {
					label = "Checking mods…"
				}
				a.outcome(c, busy, label, nil)
			default:
				if op.Failure == "" {
					ui.Column(c).Gap(12).Children(func() {
						state, heading := pleased, "Changes applied"
						if op.partialBatch() {
							state, heading = op.batchOutcome()
						}
						a.outcome(c, state, heading, nil)
						a.operationEntries(c, op, true)
					})
				} else {
					heading := "Could not apply changes"
					if op.Request.Kind == requestInstall {
						heading = "Install failed"
					}
					a.outcome(c, worried, heading, func() {
						ui.Wrap(c, op.Failure).MaxWidth(380).FontSize(secondarySize).Color(a.p.MutedForeground).TextCenter()
					})
				}
			}
		})
	}, func() { a.operationFooter(c, op, now) })
	if !op.open {
		if op.Phase == phaseRunning {
			op.open = true
			return
		}
		op.cleanupNexus()
		a.op = nil
	}
}

func (a *app) outcome(c ui.C, state mood, heading string, extra func()) {
	ui.Column(c).Items(ui.Center).Gap(8).PadY(14).Children(func() {
		a.scene(c, state)
		ui.Text(c, heading).PadTop(4).FontSize(titleSize).Weight(gfx.WeightMedium)
		if extra != nil {
			extra()
		}
	})
}

func (a *app) field(c ui.C, label string, control func()) {
	ui.Column(c.Key(label)).Gap(6).Children(func() {
		a.muted(c, label)
		control()
	})
}

func (a *app) folderChoice(c ui.C, op *operation) bool {
	changed := false
	a.field(c, "Destination folder", func() {
		ids, labelFn := op.ensureFolderOptions()
		changed = choice(a, c, &op.Draft.Folder, ids, labelFn, "Destination folder").Changed()
	})
	return changed
}

func (a *app) operationConfigure(c ui.C, op *operation) {
	p := &a.p
	d := &op.Draft
	switch d.Kind {
	case draftEdit:
		ui.Column(c).Gap(12).Children(func() {
			a.muted(c, d.Subtitle)
			if d.Incomplete {
				a.callout(c, icons.TriangleAlert, p.Warning, func() {
					ui.Text(c, "Files are missing. You can only edit tags.")
				})
			}
			a.field(c, "Name", func() { a.input(c, &d.Name, "Mod name").Disabled(d.Incomplete) })
			if !d.Incomplete {
				a.folderChoice(c, op)
			}
			a.field(c, "Priority", func() { a.input(c, &d.Priority, "Priority").Disabled(d.Incomplete) })
			a.field(c, "Tags", func() { a.input(c, &d.Tags, "Tags") })
		})
	case draftBatch:
		switch d.Action {
		case batchMove:
			a.folderChoice(c, op)
		case batchPriority:
			a.field(c, "Priority", func() { a.input(c, &d.Value, "Priority") })
		case batchTags:
			a.field(c, "Replacement tags", func() { a.input(c, &d.Value, "Replacement tags") })
		}
	}
}

func (a *app) input(c ui.C, value *string, label string) ui.Box {
	return ui.TextField(c, value, label, "").FillWidth().Height(controlHeight).Radius(a.p.InputRadius).Background(a.p.Field).Border(1, a.p.FieldBorder)
}

func (a *app) operationReview(c ui.C, op *operation) {
	p := &a.p
	ui.Column(c).Gap(12).Children(func() {
		ready, skipped, blocked := 0, 0, 0
		for _, entry := range op.Plan.Entries {
			switch entry.Status {
			case entryReady:
				ready++
			case entrySkipped:
				skipped++
			case entryBlocked:
				blocked++
			}
		}
		summary := fmt.Sprintf("%d ready", ready)
		if skipped > 0 {
			summary += fmt.Sprintf(" · %d skipped", skipped)
		}
		if blocked > 0 {
			summary += fmt.Sprintf(" · %d blocked", blocked)
		}
		ui.Row(c).Items(ui.Center).Gap(8).Children(func() {
			if op.Plan.Destructive {
				ui.Icon(c, icons.TriangleAlert).Size(iconSize, iconSize).Color(p.Warning)
			}
			ui.Text(c, summary).Weight(gfx.WeightMedium)
		})
		if op.Plan.Destructive && ready > 0 {
			if workspace.RecycleBin != nil {
				a.muted(c, "Files go to the Recycle Bin.")
			} else {
				a.muted(c, "Cratebug saves a recovery copy before deleting these files.")
			}
		}
		a.operationEntries(c, op, false)
		if op.Plan.Destructive && ready > 0 {
			ui.Row(c).PadX(4).Children(func() {
				label := fmt.Sprintf("I reviewed all %d mods for deletion.", ready)
				if ready == 1 {
					label = "I reviewed this mod for deletion."
				}
				if ui.Checkbox(c, &op.Acknowledged, label).Changed() {
					op.since = c.Canvas().Now()
				}
			})
		}
		if blocked > 0 && (!op.partialBatch() || ready == 0) {
			a.callout(c, icons.TriangleAlert, p.Warning, func() { ui.Wrap(c, "Fix the blocked changes to continue.") })
		}
	})
}

func (a *app) installName(c ui.C, op *operation, each *entry, index int) bool {
	if op.installNaming != index+1 {
		label := "Rename " + each.Name + " for install"
		title := ui.Row(c.Key("install-name")).Items(ui.Center).Gap(6).Shrink(1).Radius(a.p.ControlRadius).
			Hit(ui.ID(c), label).Tooltip(label)
		a.interactive(title, a.p.SurfaceHover, a.p.SurfaceActive)
		title.Children(func() {
			ui.Text(c, each.Name).Weight(gfx.WeightMedium).Shrink(1).Ellipsis()
			ui.Icon(c, icons.Pencil).Size(12, 12).Shrink(0).Color(a.p.MutedForeground)
		})
		if title.Clicked() {
			op.installNaming, op.installNameDraft = index+1, op.installNames[index]
			c.Canvas().RequestFrame()
		}
		return false
	}
	accepted := false
	var nameErr error
	ui.Row(c.Key("editing-name")).Items(ui.Center).Gap(4).Children(func() {
		field := ui.TextField(c.Key("draft"), &op.installNameDraft, "Install name", "").AutoFocus().
			Grow(1).Shrink(1).Height(controlHeight).Radius(a.p.InputRadius).Background(a.p.Field).Border(1, a.p.FieldBorder)
		field.OnKey(func(event gfx.KeyEvent) gfx.EventResult {
			if event.Key == gfx.KeyEscape {
				op.installNaming = 0
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			return gfx.EventResult{}
		})
		_, nameErr = op.installBundles[index].Renamed(op.installNameDraft)
		save := a.iconButton(c.Key("apply-name"), icons.Check, "Apply name").Disabled(nameErr != nil).Clicked()
		if a.iconButton(c.Key("cancel-name"), icons.X, "Cancel rename").Clicked() {
			op.installNaming = 0
			c.Canvas().RequestFrame()
		}
		if nameErr == nil && (save || field.Submitted()) {
			op.installNaming = 0
			name := strings.TrimSpace(op.installNameDraft)
			if name != op.installNames[index] {
				op.installNames[index] = name
				op.installReplace[index] = false
				accepted = true
			}
			c.Canvas().RequestFrame()
		}
	})
	if nameErr != nil {
		ui.Wrap(c, nameErr.Error()).FontSize(smallSize).Color(a.p.Warning)
	}
	return accepted
}

func (a *app) operationEntries(c ui.C, op *operation, completed bool) {
	p := &a.p
	paginated := len(op.Plan.Entries) > 20
	ui.Column(c).Gap(8).Children(func() {
		pageSize := max(len(op.Plan.Entries), 1)
		if paginated {
			pageSize = reviewPageSize
			ui.TextField(c, &op.Filter, "Search this list", "Search this list…").FillWidth().Height(controlHeight).Radius(a.p.InputRadius).Background(a.p.Field).Border(1, a.p.FieldBorder)
		}
		if op.Filter != op.lastFilter {
			op.lastFilter, op.Page = op.Filter, 0
			op.installNaming = 0
		}
		matches := op.matchedIndices()
		pages := max((len(matches)+pageSize-1)/pageSize, 1)
		page := min(op.Page, pages-1)
		if paginated {
			ui.Row(c).Items(ui.Center).Justify(ui.End).Gap(8).Children(func() {
				if ui.Button(c, "Previous").Ghost().Radius(a.p.ButtonRadius).Disabled(page == 0).Clicked() {
					op.Page = max(page-1, 0)
					op.installNaming = 0
				}
				ui.Text(c, fmt.Sprintf("%d / %d", page+1, pages))
				if ui.Button(c, "Next").Ghost().Radius(a.p.ButtonRadius).Disabled(page+1 >= pages).Clicked() {
					op.Page = page + 1
					op.installNaming = 0
				}
			})
		}
		if len(matches) == 0 {
			a.muted(c, "No matching mods")
		}
		var installFolderIDs []Folder
		var installFolderLabel func(Folder) string
		if op.Request.Kind == requestInstall && !completed {
			installFolderIDs, installFolderLabel = op.ensureFolderOptions()
		}
		rebuild := false
		for index := page * pageSize; index < len(matches) && index < (page+1)*pageSize; index++ {
			each := &op.Plan.Entries[matches[index]]
			bundleIndex := each.Item.ID
			installing := op.Request.Kind == requestInstall && !completed && bundleIndex >= 0 && bundleIndex < len(op.installFolders)
			status, color := "Ready", p.MutedForeground
			switch {
			case each.Status == entryReady && completed:
				status, color = "Completed", p.Success
				if op.Request.Kind == requestInstall && each.replaceable && op.installReplace[bundleIndex] {
					status = "Replaced"
				}
			case each.Status == entrySkipped:
				status, color = "Skipped", p.Subtle
			case each.Status == entryBlocked:
				status, color = "Blocked", p.Warning
				if completed {
					status, color = "Skipped", p.Subtle
				}
			case each.Status == entryFailed:
				status, color = "Failed", p.Warning
			}
			a.well(c.KeyInt(index)).Gap(2).PadX(14).PadY(10).Children(func() {
				ui.Row(c).Justify(ui.Between).Items(ui.Center).Gap(12).Children(func() {
					ui.Row(c).Items(ui.Center).Gap(10).Grow(1).Shrink(1).Children(func() {
						if installing {
							if a.check(c, &op.installSelected[bundleIndex], false, !each.selectable, "Install "+each.Name).Changed() {
								rebuild = true
							}
						}
						if each.Item.Name != "" {
							a.portrait(c, &each.Item, 36)
						}
						ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
							if installing && !op.installBundles[bundleIndex].Incomplete {
								if a.installName(c, op, each, bundleIndex) {
									rebuild = true
								}
							} else {
								ui.Text(c, each.Name).Weight(gfx.WeightMedium).Ellipsis().EllipsisTooltip(true)
							}
							if each.Detail != "" {
								ui.Wrap(c, each.Detail).FontSize(smallSize).Color(p.MutedForeground)
							}
						})
					})
					ui.Text(c, status).Shrink(0).FontSize(smallSize).Color(color)
				})
				if installing {
					ui.Row(c.Key("destination")).Items(ui.Center).PadTop(4).Gap(8).Children(func() {
						ui.Icon(c, icons.Folder).Size(iconSize, iconSize).Color(p.MutedForeground).Shrink(0)
						if choice(a, c, &op.installFolders[bundleIndex], installFolderIDs, installFolderLabel, "Destination folder").Shrink(1).Changed() {
							op.installReplace[bundleIndex] = false
							rebuild = true
						}
					})
					if each.replaceable {
						if ui.Checkbox(c, &op.installReplace[bundleIndex], "Replace installed mod").Changed() {
							rebuild = true
						}
					}
				}
				if each.Change == changeDelete && !completed {
					ui.Column(c).Gap(4).PadTop(4).Children(func() {
						for _, file := range a.fileRows(&each.Item) {
							if file.Present {
								ui.Text(c, file.Name).Mono().FontSize(11).Color(p.Subtle).Ellipsis().EllipsisTooltip(true)
							}
						}
					})
				}
			})
		}
		// Rebuild after the loop: installReview replaces Plan.Entries,
		// which the loop above is still rendering from this paint.
		if rebuild {
			a.installReview(op, op.installBundles, "")
			c.Canvas().RequestFrame()
		}
	})
}

func (a *app) operationFooter(c ui.C, op *operation, now time.Duration) {
	switch op.Phase {
	case phaseConfigure:
		if ui.Button(c, "Cancel").Ghost().Radius(a.p.ButtonRadius).Clicked() {
			op.open = false
		}
		if ui.Button(c, "Review changes").Radius(a.p.ButtonRadius).Clicked() {
			a.enterReview(op)
		}
	case phaseReview:
		if op.Draft.Kind != draftNone {
			if ui.Button(c, "Back").Ghost().Radius(a.p.ButtonRadius).Clicked() {
				op.Phase = phaseConfigure
			}
			ui.Spacer(c)
		}
		if ui.Button(c, "Cancel").Ghost().Radius(a.p.ButtonRadius).Clicked() {
			op.open = false
		}
		label := "Apply changes"
		if op.Request.Kind == requestInstall {
			label = "Install"
		}
		if op.Plan.Destructive {
			label = "Delete"
		}
		if op.partialBatch() && op.Plan.ready() > 0 && op.Plan.ready() < len(op.Plan.Entries) {
			if op.Plan.Destructive {
				label = "Delete " + modCount(op.Plan.ready())
			} else {
				label = "Apply to " + modCount(op.Plan.ready())
			}
		}
		if wait := op.waitSeconds(now); wait > 0 && op.Acknowledged {
			label = fmt.Sprintf("%s (%ds)", label, wait)
		}
		start := ui.Button(c, label).Radius(a.p.ButtonRadius).Disabled(!op.canStart(now))
		if op.Plan.Destructive {
			start.Destructive().Icon(icons.Trash)
		}
		if start.Clicked() {
			op.Phase = phaseRunning
			a.startWorkspaceOperation(op)
		}
	case phaseRunning:
		return
	default:
		if ui.Button(c, "Done").Radius(a.p.ButtonRadius).Clicked() {
			op.open = false
		}
	}
}
