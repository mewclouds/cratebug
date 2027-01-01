package main

import (
	"context"
	_ "embed"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"cratebug-viva/icons"
	"cratebug-viva/internal/gamedetect"
	"cratebug-viva/internal/library"
	"cratebug-viva/internal/nexus"
	"cratebug-viva/internal/secret"
	"cratebug-viva/internal/urlscheme"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/iconpng"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	sidebarDefault    = 236
	sidebarRail       = 58
	sidebarMin        = 190
	sidebarMax        = 320
	sidebarPadding    = 10
	inspectorDefault  = 340
	inspectorMin      = 310
	inspectorMax      = 440
	dockPageMin       = 600
	sidebarTransition = 160 * time.Millisecond
	panelDivider      = 6
	panelMargin       = 8
	titlebarHeight    = 30
)

// Tests replace these system calls when they need to drive a window event.
var (
	nativeAppearance   = vapp.SetNativeAppearance
	systemReduceMotion = vapp.ReduceMotion
	openModFiles       = vapp.OpenFiles
	openModDirectory   = vapp.OpenDirectory
)

type libraryStatus int

const (
	statusNone libraryStatus = iota
	statusLoading
	statusReady
	statusFailed
)

type libraryLocation struct {
	Path           string
	Status         libraryStatus
	Failure        string
	Rejected       int
	SaveError      string
	InspectionNote string
	Unchecked      int
}

func (l *libraryLocation) loading() bool { return l.Status == statusLoading }
func (l *libraryLocation) ready() bool   { return l.Status == statusReady }

func (l *libraryLocation) notices() []string {
	var notices []string
	if l.SaveError != "" {
		notices = append(notices, l.SaveError)
	}
	if l.Status == statusReady {
		if l.Rejected > 0 {
			notices = append(notices, "Skipped "+plural(l.Rejected, "file", "files")+".")
		}
		if l.InspectionNote != "" {
			notices = append(notices, l.InspectionNote)
		}
	}
	return notices
}

const focusSearch = "search"

type app struct {
	prefs  Preferences
	p      palette
	ground gfx.Color

	page        Page
	scope       Scope
	stateFilter StateFilter
	category    int
	order       Order
	query       string
	tag         string
	tags        []string

	mods                  []Mod
	conflictGroups        []conflictGroup
	watch                 *ui.EffectState[bool, watchKey]
	watchGeneration       int
	watchBaseline         string
	scanFrameSerial       int
	conflictUnavailable   int
	folders               Folders
	folderCounts          map[Folder]int
	folderNames           map[Folder]string
	folderPaths           map[Folder]string
	folderHasChildren     map[Folder]bool
	folderEntries         []folderEntry
	folderEntriesAt       int
	folderEntriesExpanded map[Folder]bool
	expanded              map[Folder]bool
	location              libraryLocation

	selected         map[int]bool
	inspected        int
	rangeAnchor      int
	version          int
	applied          view
	appliedAt        int
	visible          []int
	visibleRow       map[int]int
	modIndex         map[int]int
	conflictCount    int
	scopeCounts      [3]int
	scopeCountsScope Scope
	scopeCountsAt    int
	duplicates       map[int]bool
	list             ui.ListState

	collapsed      bool
	sidebarWidth   float32
	inspectorWidth float32
	sidebarDrag    ui.DragState
	inspectorDrag  ui.DragState
	drawer         bool
	wasDocked      bool
	focus          string
	systemMotion   bool
	systemDark     bool
	windowActive   bool
	particleTime   time.Duration

	acceptModDropFn    func(source, target gfx.ID) bool
	dropModFn          func(source, target gfx.ID)
	acceptFolderDropFn func(source, target gfx.ID) bool
	dropFolderFn       func(source, target gfx.ID)
	searchKeyFn        func(event gfx.KeyEvent) gfx.EventResult

	settingsTab               int
	libraryLauncher           gamedetect.Launcher
	libraryLookup             *libraryLookup
	findLibrary               *ui.EffectState[librarySuggestion, *libraryLookup]
	librarySuggestion         librarySuggestion
	op                        *operation
	folderEdit                *folderEditor
	folderFileCount           *ui.EffectState[int, *string]
	filesFor                  int
	filesOpen                 bool
	revealRequest             *string
	revealEffect              *ui.EffectState[struct{}, *string]
	conflictDetailsFor        int
	modDrag                   ui.DragState
	folderDrag                ui.DragState
	folderIDs                 map[gfx.ID]Folder
	menu                      menus
	files                     map[int][]bundleFile
	entries                   map[int]library.Entry
	librarySnapshot           library.Snapshot
	work                      *ui.EffectState[workspaceResult, *workspaceTask]
	workTask                  *workspaceTask
	drop                      ui.FileDropState
	toaster                   ui.Toaster
	load                      *ui.EffectState[scanResult, scanRequest]
	loadKey                   scanRequest
	characterData             *ui.EffectState[time.Time, struct{}]
	characterRefresh          time.Time
	libraryCharacterFetchedAt time.Time
	update                    updater
	width                     float32

	invalidator vapp.Invalidator
	window      atomic.Pointer[vapp.Window]

	nexusMu            sync.Mutex
	nexusPending       *nexus.DownloadRequest
	nexusSecrets       map[string]nexus.DownloadSecrets
	nexusClient        *nexus.Client
	nexusBaseURL       string
	nexusHTTPClient    *http.Client
	nexusSecret        secret.Store
	nexusProtocol      *urlscheme.Registrar
	nexusAllowAuto     bool
	nexusDisplaced     urlscheme.Snapshot
	nexusOptOut        bool
	nexusProto         nexusProtocolState
	nexusDlg           *nexusDialogState
	nexusTask          *nexusTask
	nexusEffect        *ui.EffectState[nexusResult, *nexusTask]
	nexusAccountTask   *nexusAccountTask
	nexusAccountEffect *ui.EffectState[nexusAccountState, *nexusAccountTask]
	nexusAccount       nexusAccountState
	nexusAccountLoaded bool
	nexusAccountError  string
	nexusKeyDraft      string
	nexusTakeover      bool
	nexusSerial        int
}

func newApp() *app {
	a := &app{
		libraryLauncher: gamedetect.Steam,
		sidebarWidth:    sidebarDefault,
		inspectorWidth:  inspectorDefault,
		systemMotion:    systemReduceMotion(),
		systemDark:      vapp.SystemAppearance() != vapp.AppearanceLight,
		expanded:        map[Folder]bool{},
		selected:        map[int]bool{},
		folderIDs:       map[gfx.ID]Folder{},
		windowActive:    true,
	}
	a.acceptModDropFn = a.acceptModDrop
	a.dropModFn = a.dropMod
	a.acceptFolderDropFn = a.acceptFolderDrop
	a.dropFolderFn = a.dropFolder
	a.searchKeyFn = a.searchKey
	a.prefs = newPreferences(a.systemMotion)
	a.toaster.Position = ui.ToastBottomCenter
	a.list.Key = func(i int) int { return a.mods[a.visible[i]].ID }
	a.list.Label = func(i int) string { return a.mods[a.visible[i]].Name }
	a.load = newScan()
	a.characterData = newCharacterFetch()
	a.folderFileCount = ui.NewEffectKeyed(countFolderFiles)
	a.revealEffect = ui.NewEffectKeyed(func(_ context.Context, path *string) (struct{}, error) {
		return struct{}{}, vapp.RevealPath(*path)
	})
	a.findLibrary = ui.NewEffectKeyed(findModFolder)
	a.watch = ui.NewEffectKeyed(runWatch)
	a.work = ui.NewEffectKeyed(runWorkspaceTask)
	a.update.effect = newUpdate(&a.update.received)
	a.update.key = updateRequest{Kind: updateChecking, Serial: 1}
	a.nexusSecret = newNexusSecretStore()
	a.nexusProtocol = newProtocolRegistrar()
	a.nexusSecrets = map[string]nexus.DownloadSecrets{}
	a.nexusEffect = ui.NewEffectKeyed(a.runNexusTask)
	a.nexusAccountEffect = ui.NewEffectKeyed(a.runNexusAccountTask)
	a.nexusAllowAuto = nexusAutoRegisterAllowed()
	a.applyPreferences()
	a.startup()
	a.startupNexus()
	return a
}

func (a *app) effectiveDark() bool {
	switch a.prefs.Appearance {
	case appearanceLight:
		return false
	case appearanceSystem:
		return a.systemDark
	}
	return true
}

func (a *app) applyPreferences() {
	if a.prefs.Appearance == appearanceSystem {
		a.systemDark = vapp.SystemAppearance() != vapp.AppearanceLight
	}
	dark := a.effectiveDark()
	a.p = newPalette(dark, a.prefs.Accent, a.prefs.effectiveStyleAt(nowFunc()), a.prefs.ReduceMotion)
	a.ground = a.p.Sidebar
	if a.prefs.Appearance == appearanceSystem {
		nativeAppearance(vapp.AppearanceUnknown)
	} else if dark {
		nativeAppearance(vapp.AppearanceDark)
	} else {
		nativeAppearance(vapp.AppearanceLight)
	}
}

func (a *app) watchAppearance() func() {
	refresh := func() {
		a.invalidator.Post(func() {
			a.systemDark = vapp.SystemAppearance() != vapp.AppearanceLight
			if a.prefs.Appearance == appearanceSystem && a.p.Dark != a.systemDark {
				a.applyPreferences()
			}
		})
	}
	stop := vapp.WatchSystemAppearance(refresh)
	refresh()
	return stop
}

func (a *app) touch() { a.version++ }

func (a *app) available() bool {
	return a.location.ready() || (a.location.loading() && len(a.mods) > 0)
}

func (a *app) findMod(id int) *Mod {
	if a.modIndex != nil {
		if index, ok := a.modIndex[id]; ok && index < len(a.mods) && a.mods[index].ID == id {
			return &a.mods[index]
		}
		if a.appliedAt == a.version && len(a.modIndex) == len(a.mods) {
			return nil
		}
	}
	for i := range a.mods {
		if a.mods[i].ID == id {
			return &a.mods[i]
		}
	}
	return nil
}

func (a *app) folderDisplayName(id Folder) string {
	if a.folderNames != nil && a.appliedAt == a.version {
		if name, ok := a.folderNames[id]; ok {
			return name
		}
	}
	return a.folders.displayName(id)
}

func (a *app) folderDisplayPath(id Folder) string {
	if a.folderPaths != nil && a.appliedAt == a.version {
		if path, ok := a.folderPaths[id]; ok {
			return path
		}
	}
	return a.folders.displayPath(id)
}

func (a *app) folderExpandable(id Folder) bool {
	if id == Root {
		return false
	}
	if a.folderHasChildren != nil && a.appliedAt == a.version {
		return a.folderHasChildren[id]
	}
	return a.folders.hasChildren(id)
}

func (a *app) visibleFolders() []folderEntry {
	if a.folderEntries != nil && a.folderEntriesAt == a.version && maps.Equal(a.expanded, a.folderEntriesExpanded) {
		return a.folderEntries
	}
	a.folderEntries = a.folders.visible(a.expanded)
	a.folderEntriesAt = a.version
	a.folderEntriesExpanded = maps.Clone(a.expanded)
	return a.folderEntries
}

func (a *app) toolbarCounts() [3]int {
	if a.scopeCountsAt == a.version && a.scopeCountsScope == a.scope {
		return a.scopeCounts
	}
	counts := [3]int{}
	for i := range a.mods {
		if a.scope.includes(&a.mods[i], &a.folders) {
			counts[0]++
			if a.mods[i].Enabled {
				counts[1]++
			} else {
				counts[2]++
			}
		}
	}
	a.scopeCounts = counts
	a.scopeCountsScope = a.scope
	a.scopeCountsAt = a.version
	return counts
}

func (a *app) currentView() view {
	return view{Scope: a.scope, State: a.stateFilter, Category: a.category, Order: a.order, Query: a.query, Tag: a.tag}
}

// refresh recomputes the visible rows when the view or the library changed.
func (a *app) refresh() {
	current := a.currentView()
	if a.visible != nil && current == a.applied && a.appliedAt == a.version {
		return
	}
	if a.folderCounts == nil || a.appliedAt != a.version {
		a.folderCounts = countFolderMods(a.folders, a.mods)
		a.duplicates = duplicateIDs(a.mods)
		a.tags = libraryTags(a.mods)
		a.modIndex = make(map[int]int, len(a.mods))
		a.conflictCount = 0
		for i := range a.mods {
			a.modIndex[a.mods[i].ID] = i
			if a.mods[i].Conflict {
				a.conflictCount++
			}
		}
		a.folderNames = make(map[Folder]string, len(a.folders.nodes)+1)
		a.folderPaths = make(map[Folder]string, len(a.folders.nodes)+1)
		a.folderHasChildren = make(map[Folder]bool, len(a.folders.nodes))
		a.folderNames[Root] = Root.label()
		a.folderPaths[Root] = Root.label()
		for _, node := range a.folders.nodes {
			a.folderNames[node.ID] = folderLabel(node.Name)
			a.folderHasChildren[node.Parent] = true
		}
		for _, node := range a.folders.nodes {
			a.folderPaths[node.ID] = a.folders.pathWith(node.ID, func(id Folder) string {
				if name, ok := a.folderNames[id]; ok {
					return name
				}
				return a.folders.displayName(id)
			})
		}
		a.folderEntries = nil
		a.scopeCountsAt = -1
	}
	a.visible = visibleMods(a.mods, &a.folders, a.duplicates, current)
	if a.visible == nil {
		a.visible = []int{}
	}
	a.applied, a.appliedAt = current, a.version
	a.visibleRow = make(map[int]int, len(a.visible))
	for row, index := range a.visible {
		a.visibleRow[a.mods[index].ID] = row
	}
	for id := range a.selected {
		if _, ok := a.visibleRow[id]; !ok {
			delete(a.selected, id)
		}
	}
	if _, ok := a.visibleRow[a.inspected]; !ok {
		a.inspected = 0
	}
	if _, ok := a.visibleRow[a.rangeAnchor]; !ok {
		a.rangeAnchor = 0
	}
	a.list.Select(a.rowOf(a.inspected))
}

func (a *app) rowOf(id int) int {
	if a.visibleRow != nil && a.appliedAt == a.version {
		if row, ok := a.visibleRow[id]; ok {
			return row
		}
		return -1
	}
	for row, index := range a.visible {
		if a.mods[index].ID == id {
			return row
		}
	}
	return -1
}

func (a *app) visibleIDs() []int {
	ids := make([]int, len(a.visible))
	for row, index := range a.visible {
		ids[row] = a.mods[index].ID
	}
	return ids
}

func (a *app) resetSelection() {
	clear(a.selected)
	a.inspected, a.rangeAnchor = 0, 0
	a.drawer = false
	a.list.ScrollTo(0, ui.ListStart)
	a.touch()
}

func (a *app) clearSelection() {
	clear(a.selected)
	a.rangeAnchor = 0
}

func (a *app) clearFilters() {
	a.stateFilter, a.category, a.tag = stateAll, 0, ""
}

func (a *app) openScope(scope Scope) {
	if a.scope != scope {
		a.scope = scope
		a.clearFilters()
		a.resetSelection()
	}
	a.page = PageLibrary
}

func (a *app) sidebarTarget() float32 {
	if a.collapsed {
		return sidebarRail
	}
	return a.sidebarWidth
}

func (a *app) docked() bool {
	return a.width-(a.sidebarTarget()+a.inspectorWidth) >= dockPageMin
}

func (a *app) controlHeight() float32 {
	if a.prefs.Compact {
		return compactControlHeight
	}
	return controlHeight
}

func (a *app) selectRange(id int, keep bool) {
	ids := a.visibleIDs()
	anchor := a.rangeAnchor
	if anchor == 0 {
		anchor = a.inspected
	}
	if anchor == 0 {
		anchor = id
	}
	a.rangeAnchor = anchor
	start, end := a.rowOf(anchor), a.rowOf(id)
	if start < 0 || end < 0 {
		return
	}
	if start > end {
		start, end = end, start
	}
	if !keep {
		clear(a.selected)
	}
	for _, each := range ids[start : end+1] {
		a.selected[each] = true
	}
	a.inspected = id
}

func (a *app) toggleSelection(id int) {
	if a.selected[id] {
		delete(a.selected, id)
	} else {
		a.selected[id] = true
	}
	a.rangeAnchor = id
}

func (a *app) selectMod(id int, modifiers gfx.Modifiers) {
	switch {
	case modifiers&gfx.ModifierShift != 0:
		a.selectRange(id, modifiers&(gfx.ModifierControl|gfx.ModifierMeta) != 0)
	case modifiers&(gfx.ModifierControl|gfx.ModifierMeta) != 0:
		a.toggleSelection(id)
	default:
		a.inspected, a.rangeAnchor = id, id
		if !a.docked() {
			a.drawer = true
		}
	}
}

// requestSearchFocus asks for the search field's focus. FocusBind is
// edge-triggered and the bound value is never cleared when focus moves to
// an unbound control, so reset it first and set it again after the paint:
// every request is then a fresh edge.
func (a *app) requestSearchFocus(c ui.C) {
	a.page = PageLibrary
	a.focus = ""
	c.After(func() { a.focus = focusSearch })
	c.Canvas().RequestFrame()
}

func (a *app) shortcuts(c ui.C) {
	if a.op != nil || a.folderEdit != nil || a.filesOpen || a.drawer {
		return
	}
	if ui.Shortcut(c, ui.Primary, "k") {
		a.requestSearchFocus(c)
	}
	if ui.Shortcut(c, ui.Primary, "b") {
		a.collapsed = !a.collapsed
	}
	if a.page == PageLibrary && ui.Shortcut(c, 0, "escape") {
		switch {
		case a.query != "":
			a.query = ""
		case len(a.selected) > 0:
			a.clearSelection()
		default:
			a.inspected = 0
			a.list.Select(-1)
		}
	}
	docked := a.docked()
	if a.wasDocked && !docked && a.page == PageLibrary && a.inspected != 0 {
		a.drawer = true
	}
	a.wasDocked = docked
}

func (a *app) view(c ui.C) {
	now := nowFunc()
	if wiped, expired := a.prefs.resetExpiredSeasonalStyle(now); expired {
		// Save now, once: After only runs on event-delivered paints, so a
		// callback queued here may never land. Memory first, so a failed
		// save does not retry on every frame; startup retries from disk.
		a.prefs = wiped
		a.storePreferences(wiped)
	}
	if style := a.prefs.effectiveStyleAt(now); style != a.p.Style {
		a.applyPreferences()
	}
	a.width = c.Bounds().Width
	a.loading(c)
	a.fetchCharacters(c)
	a.findingLibrary(c)
	a.revealingPath(c)
	a.workspaceWork(c)
	a.updating(c)
	a.nexusWork(c)
	a.nexusAccountWork(c)
	if a.location.ready() && a.workTask == nil && a.op == nil && a.folderEdit == nil && a.location.Path != "" {
		ui.Effect(c, a.watch, watchKey{Path: a.location.Path, Generation: a.watchGeneration, Baseline: a.watchBaseline})
		if changed, err, done := a.watch.Take(); done && err == nil && changed {
			a.watchGeneration++
			a.rescan()
		}
	}
	if a.location.loading() && a.scanFrameSerial != a.loadKey.Serial {
		// A scan started after loading ran needs one more frame to declare its effect.
		a.scanFrameSerial = a.loadKey.Serial
		c.Canvas().RequestFrame()
	}
	a.shortcuts(c)
	a.refresh()
	top := float32(panelMargin)
	if runtime.GOOS == "darwin" {
		top = titlebarHeight
	}
	shell := ui.Row(c).Fill().PadTop(top).DropFiles(&a.drop)
	if len(a.p.Backdrop) > 0 {
		shell = shell.GradientStops(ui.ToBottomRight, gfx.Stop(0, a.p.Backdrop[0]), gfx.Stop(0.55, a.p.Backdrop[1]), gfx.Stop(1, a.p.Backdrop[2]))
	}
	shell.Children(func() {
		a.sidebar(c)
		if !a.collapsed {
			if width, ok := a.resizeHandle(c, &a.sidebarDrag, "Resize sidebar"); ok {
				if next := min(max(width, sidebarMin), sidebarMax); next != a.sidebarWidth {
					a.sidebarWidth = next
					c.Canvas().RequestFrame()
				}
			}
		}
		panelWrap := ui.Row(c).Grow(1).Shrink(1).MarginRight(panelMargin).MarginBottom(panelMargin)
		if a.hasSeasonalDecor() {
			panelWrap.DrawOver(func(d *ui.DrawContext) {
				a.drawPanelTopDecor(d.Canvas, d.Rect)
			})
		}
		dockedInspector := a.hasDockedInspector()
		panelWrap.Children(func() {
			panel := ui.Row(c).Fill().Radius(a.p.CardRadius).Background(a.p.Background).Clip()
			if a.hasSeasonalDecor() {
				panel.Border(1, a.p.Border)
				panel.Draw(func(d *ui.DrawContext) {
					a.drawPanelInnerDecor(d.Canvas, d.Rect, dockedInspector)
				})
			}
			panel.Children(func() {
				switch a.page {
				case PageSettings:
					a.settingsView(c)
				default:
					a.libraryView(c)
				}
			})
		})
	})
	a.installDrop(c)
	if runtime.GOOS == "darwin" {
		ui.Row(c).Absolute().Top(0).Left(0).Right(0).Height(titlebarHeight).MovesWindow()
	}
	a.particles(c)
	a.dragGhost(c)
	a.inspectorDrawer(c)
	a.operationDialog(c)
	a.nexusDialog(c)
	a.folderDialog(c)
	a.filesDialog(c)
	ui.Toasts(c, &a.toaster)
}

// resizeHandle is the grip between two panels. It reports the pointer's x while it is dragged.
func (a *app) resizeHandle(c ui.C, drag *ui.DragState, label string) (float32, bool) {
	grip := a.p.MutedForeground.WithAlpha(0.4)
	handle := ui.Row(c).Width(panelDivider).Shrink(0).Center().
		HitWith(ui.ID(c), label, gfx.HitOptions{Cursor: gfx.PointerCursorResizeHorizontal}).DragSource(drag)
	handle.Children(func() {
		ui.Row(c).Size(3, 40).Radius(2).StateFrom(handle).Hover(ui.Look{}.Background(grip)).Pressed(ui.Look{}.Background(grip))
	})
	if drag.Dragging() {
		return drag.At().X, true
	}
	return 0, false
}

func clamp01(value float32) float32 { return min(max(value, 0), 1) }

func (a *app) sidebar(c ui.C) {
	p := &a.p
	target := a.sidebarTarget()
	width := target
	if !a.prefs.ReduceMotion && !a.sidebarDrag.Dragging() {
		width = c.Canvas().Animate(ui.ID(c), 0, target, gfx.Motion{Duration: sidebarTransition, Easing: gfx.EaseInOut})
	}
	fraction := (width - sidebarRail) / (a.sidebarWidth - sidebarRail)
	labels := clamp01((fraction - 0.38) / 0.44)
	folderOpacity := clamp01((fraction - 0.25) / 0.60)
	height := a.controlHeight()

	ui.Column(c).Width(width).Shrink(0).Clip().PadX(sidebarPadding).PadBottom(sidebarPadding).Gap(2).Children(func() {
		ui.Row(c).Height(48).MarginBottom(6).Gap(10).Items(ui.Center).Children(func() {
			if a.collapsed {
				expand := ui.Row(c).Size(sidebarRail-2*sidebarPadding, sidebarRail-2*sidebarPadding).Center().Radius(p.ButtonRadius).
					Hit(ui.ID(c), "Expand sidebar").Tooltip("Expand sidebar (Ctrl+B)")
				a.interactive(expand, p.SurfaceHover, p.SurfaceActive)
				if expand.Children(func() { a.mark(c, 26) }).Clicked() {
					a.collapsed = false
				}
				return
			}
			ui.Row(c).PadLeft(6).Shrink(0).Children(func() { a.mark(c, 26) })
			ui.Column(c).Grow(1).Shrink(1).Opacity(labels).Children(func() {
				ui.Text(c, "cratebug").FontSize(15).Weight(gfx.WeightMedium).Ellipsis()
				ui.Text(c, "Marvel Rivals").FontSize(11.5).Color(p.Subtle).Ellipsis()
			})
			if a.iconButton(c, icons.PanelLeft, "Collapse sidebar (Ctrl+B)").Clicked() {
				a.collapsed = true
			}
		})
		if a.navButton(c, "Search mods", icons.Search, -1, false, labels, nil).Height(height).Tooltip("Search mods (Ctrl+K)").Clicked() {
			a.requestSearchFocus(c)
		}
		library := a.page == PageLibrary
		if a.navButton(c, "Library", icons.LayoutGrid, len(a.mods), library && a.scope.Kind == scopeAll, labels, nil).Height(height).Clicked() {
			a.openScope(Scope{})
		}
		if a.available() {
			if a.navButton(c, "Conflicts", icons.TriangleAlert, a.conflictCount, library && a.scope.Kind == scopeConflicts, labels, nil).Height(height).Clicked() {
				a.openScope(Scope{Kind: scopeConflicts})
			}
		}
		if a.collapsed && folderOpacity <= 0 {
			if a.navButton(c, "Folders", icons.Folder, -1, library && a.scope.Kind == scopeFolder, 0, nil).Height(height).Clicked() {
				a.collapsed = false
			}
		}
		ui.Column(c).Grow(1).Shrink(1).Clip().Children(func() {
			if folderOpacity > 0 {
				ui.Column(c).Width(a.sidebarWidth - 2*sidebarPadding).FillHeight().Opacity(folderOpacity).Children(func() {
					a.folderRows(c)
				})
			}
		})
		ui.Column(c).Gap(2).PadTop(8).Children(func() {
			if a.collapsed && a.update.phase != updateIdle {
				ui.Row(c).Center().Children(func() { a.updateControl(c) })
			}
			ui.Row(c).Gap(2).Items(ui.Center).Children(func() {
				if a.navButton(c, "Settings", icons.Settings, -1, a.page == PageSettings, labels, nil).Grow(1).Height(height).Clicked() {
					a.page = PageSettings
				}
				if !a.collapsed {
					a.updateControl(c)
				}
			})
		})
	})
}

// navButton is a sidebar row. count below zero hides the count; accessory declares a trailing control.
func (a *app) navButton(c ui.C, label string, icon gfx.Icon, count int, active bool, labels float32, accessory func()) ui.Box {
	row := ui.Row(c.Key(label))
	return a.navFill(c, row, ui.ID(c), label, icon, count, active, labels, accessory)
}

// navFill dresses row as a sidebar row whose identity is id.
func (a *app) navFill(c ui.C, row ui.Box, id gfx.ID, label string, icon gfx.Icon, count int, active bool, labels float32, accessory func()) ui.Box {
	p := &a.p
	row.Height(controlHeight).PadX(sidebarPadding).Items(ui.Center).Radius(p.ButtonRadius).
		HitWith(id, label, gfx.HitOptions{Selected: active})
	iconColor, textColor, weight := p.MutedForeground, p.MutedForeground, gfx.WeightRegular
	if active {
		row.Background(p.NavActive)
		iconColor, textColor, weight = p.Primary, p.Foreground, gfx.WeightMedium
		if a.winterFrost() && labels > 0.5 {
			row.DrawOver(func(d *ui.DrawContext) {
				a.drawSnowCapRect(d.Canvas, d.Rect, p.ButtonRadius, 3.0, 8.2)
			})
		}
	}
	if labels <= 0 {
		row.Tooltip(label)
	}
	a.interactive(row, p.Surface, p.SurfaceHover)
	return row.Children(func() {
		ui.Row(c).Width(18).Shrink(0).Center().Children(func() {
			ui.Icon(c, icon).Size(iconSize, iconSize).Color(iconColor)
		})
		if labels <= 0 {
			return
		}
		ui.Text(c, label).Grow(1).Shrink(1).PadLeft(10).PadRight(8).FontSize(secondarySize).Weight(weight).Color(textColor).Ellipsis().Opacity(labels)
		if accessory != nil {
			ui.Row(c).Shrink(0).MarginRight(4).Children(accessory)
		}
		if count >= 0 {
			ui.Text(c, fmt.Sprint(count)).Shrink(0).FontSize(smallSize).Color(p.Subtle).Opacity(labels)
		}
	})
}

//go:embed assets/cratebug-icon.png
var iconPNG []byte

//go:embed assets/cratebug-icon-christmas.png
var christmasIconPNG []byte

func config(a *app) vapp.Config {
	mode := vapp.WindowTitled
	if runtime.GOOS == "darwin" {
		mode = vapp.WindowCustomTitlebar
	}
	png := iconPNG
	if savedEffectiveStyle() == styleChristmas {
		png = christmasIconPNG
	}
	icon, err := iconpng.Decode(png)
	if err != nil {
		log.Printf("window icon: %v", err)
	}
	cfg := vapp.Config{Title: "Cratebug", Icon: icon, Width: 1280, Height: 840, MinWidth: 920, MinHeight: 620, WindowMode: mode}
	if a != nil {
		cfg.Invalidator = &a.invalidator
		cfg.OnActivate = func() {
			a.windowActive = true
			a.invalidator.Invalidate()
		}
		cfg.OnDeactivate = func() gfx.EventResult {
			a.windowActive = false
			return gfx.EventResult{}
		}
	}
	return cfg
}

// The window's event loop must own the process main thread.
func init() { runtime.LockOSThread() }

func (a *app) pageConfig() ui.PageConfig {
	return ui.PageConfig{View: a.view, Theme: &a.p.Theme, Background: &a.ground}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == uninstallCleanupFlag {
		if err := runUninstallCleanup(); err != nil {
			log.Fatal(err)
		}
		return
	}
	staging, relaunch := relaunched()

	var launchMu sync.Mutex
	var primaryApp *app
	var earlyLink string
	onLaunch := func(args []string) {
		if len(args) > 0 && args[0] == relaunchFlag {
			return
		}
		raw := nexus.FirstDownloadURL(args)
		launchMu.Lock()
		defer launchMu.Unlock()
		if primaryApp != nil {
			primaryApp.receiveLaunch(raw)
		} else if raw != "" {
			earlyLink = raw
		}
	}
	claim, forwarded, err := claimInstance(relaunch, onLaunch)
	if forwarded {
		return
	}
	if err != nil {
		// No handoff channel; the file lock below still keeps one copy.
		log.Printf("single-instance handoff unavailable: %v", err)
	} else if claim != nil {
		defer claim.Close()
	}
	if err := acquireLock(relaunch); err != nil {
		log.Fatal(err)
	}
	removeOldFiles()
	if relaunch {
		os.RemoveAll(staging)
	}

	a := newApp()
	launchMu.Lock()
	if raw := nexus.FirstDownloadURL(os.Args[1:]); raw != "" {
		a.receiveNexusURL(raw)
	}
	if earlyLink != "" {
		a.receiveNexusURL(earlyLink)
	}
	primaryApp = a
	launchMu.Unlock()
	if err := runMainWindow(a); err != nil {
		log.Fatal(err)
	}
}

func (a *app) receiveLaunch(raw string) {
	if raw == "" {
		a.invalidator.Post(a.raiseWindow)
		return
	}
	a.receiveNexusURL(raw)
}

// A later launch uses this window instead of opening another one.
func runMainWindow(a *app) error {
	return vapp.RunApplication(func(application *vapp.Application) error {
		application.OnOpenURL(a.receiveNexusURL)
		cfg := config(a)
		var stopAppearance func()
		cfg.OnClosed = func() {
			if stopAppearance != nil {
				stopAppearance()
			}
		}
		window, err := ui.OpenWindow(application, cfg, a.pageConfig())
		if err == nil {
			a.window.Store(window)
			stopAppearance = a.watchAppearance()
		}
		return err
	})
}
