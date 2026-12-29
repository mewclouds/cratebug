package main

import (
	"fmt"
	"strings"

	"cratebug-viva/icons"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	checkWidth    = 20
	categoryWidth = 96
	sizeWidth     = 72
	stateWidth    = 78
	listGutter    = 8
	rowPadding    = 6
	rowGap        = 8
)

func rowMetrics(compact bool) (height, portrait float32) {
	if compact {
		return 46, 32
	}
	return 60, 44
}

type menus struct {
	row       bool
	rowFor    int
	inspector bool
	actions   bool
	filter    bool
	sort      bool
}

func (a *app) modWarnings(item *Mod) []string {
	var warnings []string
	if item.Incomplete && item.InspectionIssue == "" {
		warnings = append(warnings, "This mod is missing files.")
	}
	if item.Conflict {
		entry := a.entries[item.ID]
		warnings = append(warnings, "This mod shares "+plural(entry.ConflictCount, "game file", "game files")+" with other enabled mods.")
	}
	if a.duplicates[item.ID] {
		warnings = append(warnings, "Another mod has the same name. Check the folder.")
	}
	if item.InspectionIssue != "" {
		warnings = append(warnings, item.InspectionIssue)
	}
	return warnings
}

func warningIcon(item *Mod) gfx.Icon {
	if item.Incomplete || item.Conflict || item.InspectionIssue != "" {
		return icons.TriangleAlert
	}
	return icons.Copy
}

var tileTints = [2][5]uint32{
	{0xe3b168, 0xa9c691, 0x9cc3cf, 0xe2a18d, 0xd8c6a5},
	{0x8a5a12, 0x46703d, 0x2f6577, 0xa8503a, 0x6f5f3f},
}

func (a *app) portrait(c ui.C, item *Mod, size float32) ui.Box {
	radius := float32(8)
	if size >= 44 {
		radius = 10
	}
	if key := item.resolvedPortrait(); key != "" {
		bitmap := a.portraits[key]
		return ui.Slot(c).Size(size, size).Shrink(0).Draw(func(d *ui.DrawContext) {
			source := gfx.Rect{Width: float32(bitmap.Width), Height: float32(bitmap.Height)}
			d.Canvas.DrawBitmapShaded(bitmap, source, d.Rect, radius, 0)
		})
	}
	seed := 0
	for _, value := range []byte(item.Name) {
		seed += int(value)
	}
	palette := tileTints[1]
	if a.p.Dark {
		palette = tileTints[0]
	}
	tint := gfx.RGB24(palette[seed%len(palette)])
	glyph := icons.Box
	switch item.Category {
	case "Audio":
		glyph = icons.Music
	case "Interface", "UI":
		glyph = icons.Monitor
	}
	glyphSize := float32(int(size*0.44 + 0.5))
	return ui.Row(c).Size(size, size).Shrink(0).Center().Radius(radius).Background(tint.WithAlpha(0.13)).Children(func() {
		ui.Icon(c, glyph).Size(glyphSize, glyphSize).Color(tint)
	})
}

func (a *app) rowPortrait(c ui.C, item *Mod, size float32) {
	if !item.Encrypted {
		a.portrait(c, item, size)
		return
	}
	p := &a.p
	ui.Stack(c).Size(size, size).Shrink(0).Children(func() {
		a.portrait(c, item, size)
		ui.Row(c).Absolute().Right(0).Bottom(0).Size(portraitBadgeSize, portraitBadgeSize).
			Center().Radius(portraitBadgeSize/2).Background(p.SurfaceActive).Border(1, p.Background).Children(func() {
			ui.Icon(c, icons.Lock).Size(portraitBadgeIcon, portraitBadgeIcon).Color(p.Foreground)
		})
	})
}

func (a *app) hasExtraStateFilter() bool {
	return a.stateFilter == stateNeedsAttention || (a.scope.Kind == scopeConflicts && a.stateFilter != stateAll)
}

func (a *app) activeFilterCount() int {
	count := 0
	if a.hasExtraStateFilter() {
		count++
	}
	if a.category != 0 {
		count++
	}
	if a.tag != "" {
		count++
	}
	return count
}

func (a *app) hasFilters() bool { return a.stateFilter != stateAll || a.activeFilterCount() > 0 }

func (a *app) setOrder(order Order) {
	if a.order != order {
		a.order = order
		a.list.ScrollTo(0, ui.ListStart)
	}
}

func (a *app) installFolder() Folder {
	if a.scope.Kind == scopeFolder {
		return a.scope.Folder
	}
	return Root
}

func (a *app) inspectFlagged(id int) {
	a.openScope(Scope{Kind: scopeConflicts})
	a.clearFilters()
	a.query = ""
	a.refresh()
	a.selectMod(id, 0)
	if row := a.rowOf(id); row >= 0 {
		a.list.ScrollIntoView(row)
	}
}

func (a *app) libraryView(c ui.C) {
	p := &a.p
	available := a.available()
	conflicts := a.scope.Kind == scopeConflicts
	docked := a.docked()
	if a.drawer && (docked || a.inspected == 0) {
		a.drawer = false
	}
	var inspected *Mod
	if docked && a.inspected != 0 {
		inspected = a.findMod(a.inspected)
	}
	pageWidth := a.width - a.sidebarTarget() - panelMargin
	if !a.collapsed {
		pageWidth -= panelDivider
	}
	listWidth := pageWidth - 2*listGutter
	if inspected != nil {
		listWidth -= a.inspectorWidth + panelDivider
	}
	categoryMin := float32(700)
	if conflicts {
		categoryMin = 600
	}
	showCategory, showSize := listWidth >= categoryMin, listWidth >= 500

	column := ui.Column(c).Grow(1).Shrink(1)
	if inspected != nil && a.hasSeasonalDecor() && !a.winterFrost() {
		column.Draw(func(d *ui.DrawContext) {
			a.drawLibraryInnerDecor(d.Canvas, d.Rect)
		})
	}
	column.Children(func() {
		ui.Column(c).PadX(pageInset).PadTop(26).PadBottom(12).Gap(16).Children(func() {
			ui.Row(c).Justify(ui.Between).Items(ui.Center).Gap(16).Children(func() {
				a.libraryHeading(c)
				a.headerActions(c, conflicts, docked)
			})
			if conflicts && available {
				a.conflictSummary(c)
			}
			for index, notice := range a.location.notices() {
				a.callout(c.KeyInt(index), icons.TriangleAlert, p.Warning, func() {
					ui.Wrap(c, notice).FontSize(secondarySize)
				})
			}
			a.toolbar(c, conflicts, available)
			if filters := a.activeFilterLabel(); filters != "" {
				ui.Row(c).Items(ui.Center).Gap(8).Children(func() {
					a.muted(c, filters).Shrink(1).Ellipsis()
					if a.iconButton(c.Key("clear-filters"), icons.X, "Clear filters").Size(24, 24).Clicked() {
						a.clearFilters()
					}
				})
			}
		})
		a.refresh()
		count := len(a.visible)
		ui.Column(c).Grow(1).Shrink(1).PadX(listGutter).PadBottom(listGutter).Children(func() {
			if count == 0 {
				ui.Column(c).Grow(1).Center().Children(func() { a.emptyLibrary(c) })
				return
			}
			a.tableHeader(c, conflicts, showCategory, showSize)
			list := ui.List(c, &a.list, count, func(row ui.ListRow) {
				a.row(row, &a.mods[a.visible[row.Index]], conflicts, showCategory, showSize)
			}).Grow(1).Shrink(1).Label("Mods").Scrollbars()
			if a.list.Changed() {
				if selected := a.list.Selected(); selected >= 0 && selected < count {
					a.inspected = a.mods[a.visible[selected]].ID
				}
			}
			if _, ok := a.list.Submitted(); ok && a.inspected != 0 && !a.docked() {
				a.drawer = true
			}
			if a.list.HasFocus() {
				if list.Shortcut(0, " ") && a.inspected != 0 {
					a.toggleSelection(a.inspected)
				}
				if list.Shortcut(ui.Primary, "a") {
					for _, id := range a.visibleIDs() {
						a.selected[id] = true
					}
				}
			}
		})
	})
	if inspected != nil {
		if x, ok := a.resizeHandle(c, &a.inspectorDrag, "Resize details"); ok {
			limit := min(max(a.width-a.sidebarTarget()-dockPageMin, inspectorMin), inspectorMax)
			a.inspectorWidth = min(max(a.width-x-panelMargin, inspectorMin), limit)
		}
		ui.Column(c).Width(a.inspectorWidth).Shrink(0).PadY(10).PadRight(10).Children(func() {
			wrap := ui.Column(c).Grow(1)
			if a.winterFrost() {
				wrap.DrawOver(func(d *ui.DrawContext) {
					a.drawSnowCapRect(d.Canvas, d.Rect, a.p.CardRadius, 4.8, 3.1)
				})
			}
			wrap.Children(func() {
				a.cardSurface(c).Grow(1).Clip().Children(func() { a.inspectorScroll(c, inspected) })
			})
		})
	}
}

func (a *app) libraryHeading(c ui.C) {
	ui.Column(c).Grow(1).Shrink(1).Gap(3).Children(func() {
		a.pageHeading(c, a.scope.title(&a.folders))
		if a.scope.Kind == scopeAll && a.location.Path != "" {
			a.muted(c, a.location.Path).Ellipsis().EllipsisTooltip(true)
		}
	})
}

func (a *app) headerActions(c ui.C, conflicts, docked bool) {
	ui.Row(c).Shrink(0).Items(ui.Center).Gap(8).Children(func() {
		if !docked && a.inspected != 0 {
			if a.button(c, "Mod details").Icon(icons.PanelRight).Clicked() {
				a.drawer = true
			}
		}
		if a.location.Path != "" {
			if a.button(c, "Rescan").Icon(icons.RefreshCw).Disabled(a.location.loading() || a.workTask != nil).Clicked() {
				a.rescan()
			}
		}
		if !conflicts && a.available() && (len(a.visible) > 0 || a.hasFilters() || strings.TrimSpace(a.query) != "") {
			if ui.Button(c, "Install mods…").Radius(a.p.ButtonRadius).Icon(icons.Plus).Disabled(!a.chromeEditable()).Clicked() {
				c.After(a.chooseInstall)
				c.Canvas().RequestFrame()
			}
		}
	})
}

func (a *app) conflictSummary(c ui.C) {
	flagged := 0
	for i := range a.mods {
		if a.mods[i].Conflict {
			flagged++
		}
	}
	if flagged == 0 && a.location.Unchecked == 0 {
		return
	}
	a.callout(c, icons.TriangleAlert, a.p.Warning, func() {
		ui.Column(c).Gap(2).Children(func() {
			if flagged > 0 {
				title := modCount(flagged) + " in " + plural(len(a.conflictGroups), "conflict group", "conflict groups")
				ui.Text(c, title).Weight(gfx.WeightMedium)
				same := 0
				for _, group := range a.conflictGroups {
					if group.relationship == "same_priority" {
						same++
					}
				}
				detail := "These mods change the same game files."
				if same == 1 && len(a.conflictGroups) == 1 {
					detail = "These mods have the same priority. Set different priorities to choose the load order."
				} else if same > 0 {
					detail = "Set different priorities for mods in " + plural(same, "group", "groups") + " with tied priorities."
				}
				ui.Wrap(c, detail).FontSize(secondarySize).Color(a.p.MutedForeground)
			}
			if a.location.Unchecked > 0 {
				ui.Wrap(c, "Cratebug couldn't fully check "+plural(a.location.Unchecked, "enabled mod", "enabled mods")+".").FontSize(secondarySize).Color(a.p.MutedForeground)
			}
		})
	})
}

func (a *app) activeFilterLabel() string {
	var parts []string
	if a.hasExtraStateFilter() {
		parts = append(parts, a.stateFilter.label())
	}
	if a.category != 0 {
		parts = append(parts, categoryFilters[a.category])
	}
	if a.tag != "" {
		parts = append(parts, a.tag)
	}
	return strings.Join(parts, " · ")
}

func (a *app) toolbar(c ui.C, conflicts, available bool) {
	p := &a.p
	controls := a.controlHeight()
	searching := a.query != ""
	ui.Row(c).PadRight(toolbarTrailingInset).Items(ui.Center).Gap(8).Children(func() {
		if !conflicts {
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
			a.segmented(c, func() {
				for index, state := range []StateFilter{stateAll, stateEnabled, stateDisabled} {
					active := a.stateFilter == state || (a.stateFilter == stateNeedsAttention && state == stateAll)
					if a.segment(c, [...]string{"All", "Enabled", "Disabled"}[index], counts[index], active) && available {
						a.stateFilter = state
					}
				}
			})
		}
		ui.Spacer(c).MinWidth(8)
		if searching || a.activeFilterLabel() != "" {
			a.sectionLabel(c, plural(len(a.visible), "result", "results")).Shrink(0).PadRight(4)
		}
		searchWrap := ui.Row(c).Grow(1).Shrink(1).MinWidth(150).MaxWidth(280)
		switch a.p.Style {
		case styleWinterWonderland:
			searchWrap.DrawOver(func(d *ui.DrawContext) {
				a.drawFrostCorners(d.Canvas, d.Rect, frostSearch)
				a.drawSnowCapRect(d.Canvas, d.Rect, p.InputRadius, 3.6, 5.9)
			})
		case styleChristmas:
			searchWrap.DrawOver(func(d *ui.DrawContext) {
				a.drawWarmSnowCapRect(d.Canvas, d.Rect, p.InputRadius, 3.2, 4.8)
			})
		}
		searchWrap.Children(func() {
			search := ui.TextField(c, &a.query, "Search mods", "Search mods…").Icon(icons.Search).
				Grow(1).Shrink(1).Height(controls).Radius(p.InputRadius).
				Background(p.Field).Border(1, p.FieldBorder).Disabled(!available)
			if searching && available {
				search.Action(icons.X, "Clear search")
				if search.ActionClicked() {
					a.query = ""
					a.requestSearchFocus(c)
				}
			}
			search.OnKey(a.searchKey)
			ui.FocusBind(search, &a.focus, focusSearch)
		})
		if a.query != a.applied.Query {
			c.Canvas().RequestFrame()
		}

		filterCount := 0
		if a.stateFilter != stateAll {
			filterCount++
		}
		if a.category != 0 {
			filterCount++
		}
		if a.tag != "" {
			filterCount++
		}
		label := "Filter mods"
		if filterCount > 0 {
			label = fmt.Sprintf("Filter mods, %d active", filterCount)
		}
		filter := a.tableUtility(c, icons.Filter, label, filterCount > 0, available)
		if filter.Clicked() {
			a.menu.filter = true
		}
		ui.Menu(c, filter, &a.menu.filter, func(menu *ui.MenuItems) {
			menu.Beside()
			if len(a.tags) != 0 {
				menu.Sub("Tags", func(tags *ui.MenuItems) {
					if tags.Item("Any tag").Checked(a.tag == "").Clicked() {
						a.tag = ""
					}
					for _, tag := range a.tags {
						if tags.Item(tag).Checked(strings.EqualFold(a.tag, tag)).Clicked() {
							a.tag = tag
						}
					}
				})
				menu.Separator()
			}
			menu.Label("Status")
			for _, value := range stateFilters {
				if menu.Item(value.label()).Checked(value == a.stateFilter).Clicked() {
					a.stateFilter = value
				}
			}
			menu.Separator()
			menu.Sub("Category", func(categories *ui.MenuItems) {
				for index, name := range categoryFilters {
					if categories.Item(name).Checked(index == a.category).Clicked() {
						a.category = index
					}
				}
			})
			if filterCount > 0 {
				menu.Separator()
				if menu.Item("Clear filters").Clicked() {
					a.clearFilters()
				}
			}
		})

		sort := a.tableUtility(c, icons.Sort, "Sort mods, "+a.order.label(), a.order != orderLibrary, available)
		if sort.Clicked() {
			a.menu.sort = true
		}
		ui.Menu(c, sort, &a.menu.sort, func(menu *ui.MenuItems) {
			menu.Beside()
			for _, order := range orders {
				if menu.Item(order.label()).Checked(order == a.order).Clicked() {
					a.setOrder(order)
				}
			}
		})
	})
}

// searchKey lets Escape clear the query while the field has the keyboard.
func (a *app) searchKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Key != gfx.KeyEscape || a.query == "" {
		return gfx.EventResult{}
	}
	a.query = ""
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (a *app) tableUtility(c ui.C, icon gfx.Icon, label string, active, available bool) ui.Box {
	p := &a.p
	size := a.controlHeight()
	button := ui.Row(c).Size(size, size).Shrink(0).Center().Radius(p.ControlRadius).
		HitWith(ui.ID(c), label, gfx.HitOptions{Disabled: !available}).Tooltip(label)
	color := p.MutedForeground
	if active {
		button.Background(p.ListActive)
		color = p.Primary
	}
	if !available {
		button.Opacity(0.5)
	} else {
		a.interactive(button, p.SurfaceHover, p.SurfaceActive)
	}
	return button.Children(func() { ui.Icon(c, icon).Size(iconSize, iconSize).Color(color) })
}

func (a *app) sortHeading(c ui.C, label string, forward, reverse Order) {
	p := &a.p
	next := forward
	if a.order == forward {
		next = reverse
	}
	tip := "Sort by " + next.label()
	button := ui.Row(c.Key(label)).Height(24).PadX(6).MarginX(-6).Gap(4).Items(ui.Center).Radius(p.ControlRadius).
		Hit(ui.ID(c), tip).Tooltip(tip)
	a.interactive(button, p.SurfaceHover, p.SurfaceActive)
	clicked := button.Children(func() {
		a.sectionLabel(c, label)
		if a.order == forward || a.order == reverse {
			arrow := icons.ArrowDown
			switch a.order {
			case orderName, orderCategory, orderDisabled, orderPriorityReversed, orderSizeReversed:
				arrow = icons.ArrowUp
			}
			ui.Icon(c, arrow).Size(12, 12).Color(p.Primary)
		}
	}).Clicked()
	if clicked {
		a.setOrder(next)
	}
}

func (a *app) tableHeader(c ui.C, conflicts, showCategory, showSize bool) {
	p := &a.p
	selecting := len(a.selected) > 0
	all := len(a.visible) > 0
	for _, index := range a.visible {
		if !a.selected[a.mods[index].ID] {
			all = false
			break
		}
	}
	_, portrait := rowMetrics(a.prefs.Compact)
	header := ui.Row(c).Height(34).Shrink(0).MarginBottom(2).PadLeft(rowPadding).PadRight(rowTrailingInset).Gap(rowGap).Items(ui.Center).Radius(p.ControlRadius)
	if selecting {
		header.Background(p.Surface)
	}
	header.Children(func() {
		ui.Row(c).Width(checkWidth).Shrink(0).Center().Children(func() {
			value := all
			if a.check(c, &value, selecting && !all, false, "Select all visible mods").Changed() {
				if value {
					for _, id := range a.visibleIDs() {
						a.selected[id] = true
					}
				} else {
					a.clearSelection()
				}
			}
		})
		if selecting {
			ui.Text(c, fmt.Sprintf("%d selected", len(a.selected))).Grow(1).PadLeft(4).FontSize(secondarySize)
			if a.chromeEditable() {
				a.bulkActions(c)
			}
			clear := ui.Row(c).Size(26, 26).Shrink(0).Center().Radius(p.ControlRadius).Hit(ui.ID(c), "Clear selection").Tooltip("Clear selection")
			a.interactive(clear, p.SurfaceHover, p.SurfaceActive)
			if clear.Children(func() { ui.Icon(c, icons.X).Size(iconSize, iconSize).Color(p.MutedForeground) }).Clicked() {
				a.clearSelection()
			}
			return
		}
		ui.Row(c).Grow(1).Shrink(1).PadLeft(portrait + rowGap + 4).Children(func() {
			a.sortHeading(c, "Name", orderName, orderNameReversed)
		})
		if showCategory {
			ui.Row(c).Width(categoryWidth).Shrink(0).Children(func() {
				if conflicts {
					a.muted(c, "Shared files")
				} else {
					a.sortHeading(c, "Category", orderCategory, orderCategoryReversed)
				}
			})
		}
		if showSize {
			ui.Row(c).Width(sizeWidth).Shrink(0).Justify(ui.End).Children(func() {
				a.sortHeading(c, "Size", orderSize, orderSizeReversed)
			})
		}
		ui.Row(c).Width(stateWidth).Shrink(0).Justify(ui.Center).Children(func() {
			a.sortHeading(c, "Status", orderEnabled, orderDisabled)
		})
		ui.Row(c).Width(iconButtonSize).Shrink(0)
	})
}

func (a *app) selectedIDs() []int {
	var ids []int
	for _, id := range a.visibleIDs() {
		if a.selected[id] {
			ids = append(ids, id)
		}
	}
	return ids
}

func (a *app) bulkActions(c ui.C) {
	p := &a.p
	trigger := ui.Row(c).Height(iconButtonSize).PadX(10).Gap(6).Shrink(0).Items(ui.Center).Radius(p.ButtonRadius).
		Background(p.Button).Hit(ui.ID(c), "Actions")
	a.interactive(trigger, p.ButtonHover, p.ButtonActive)
	clicked := trigger.Children(func() {
		ui.Icon(c, icons.Ellipsis).Size(iconSize, iconSize)
		ui.Text(c, "Actions").FontSize(secondarySize).Weight(gfx.WeightMedium)
		ui.Icon(c, icons.ChevronDown).Size(chevronSize, chevronSize).Color(p.MutedForeground)
	}).Clicked()
	if clicked {
		a.menu.actions = true
	}
	ui.Menu(c, trigger, &a.menu.actions, func(menu *ui.MenuItems) {
		ids := a.selectedIDs()
		for _, action := range batchOptions {
			if menu.Item(action.label()).Clicked() {
				a.openOperation(operationRequest{Kind: requestBatch, Batch: action, IDs: ids})
			}
		}
		menu.Separator()
		if menu.Item("Delete mods…").Destructive().Clicked() {
			a.openOperation(operationRequest{Kind: requestBatch, Batch: batchDelete, IDs: ids})
		}
	})
}

func (a *app) rowMenu(c ui.C, menu *ui.MenuItems, item *Mod) {
	id := item.ID
	viewFiles := func() {
		if menu.Item("View files").Clicked() {
			a.showFiles(id)
		}
		if files := a.entries[id].Files; len(files) != 0 && menu.Item("Show in File Explorer").Icon(icons.FolderOpen).Clicked() {
			a.showInExplorer(c, files[0])
		}
	}
	if !a.canEdit() || item.Orphaned {
		viewFiles()
		return
	}
	batch := func(action batchAction) {
		a.openOperation(operationRequest{Kind: requestBatch, Batch: action, IDs: []int{id}})
	}
	edit := func() { a.openOperation(operationRequest{Kind: requestEdit, IDs: []int{id}}) }
	organizeDisabled := item.Incomplete || item.Ambiguous
	label, action := "Enable mod…", batchEnable
	if item.Enabled {
		label, action = "Disable mod…", batchDisable
	}
	if menu.Item(label).Disabled(item.Ambiguous).Clicked() {
		batch(action)
	}
	menu.Separator()
	if menu.Item("Rename…").Disabled(organizeDisabled).Clicked() {
		edit()
	}
	if menu.Item("Move to folder…").Disabled(organizeDisabled).Clicked() {
		edit()
	}
	if menu.Item("Set priority…").Disabled(organizeDisabled).Clicked() {
		edit()
	}
	if menu.Item("Edit tags…").Clicked() {
		edit()
	}
	menu.Separator()
	viewFiles()
	menu.Separator()
	if menu.Item("Delete mod…").Destructive().Disabled(item.Ambiguous).Clicked() {
		batch(batchDelete)
	}
}

func (a *app) row(row ui.ListRow, item *Mod, conflicts, showCategory, showSize bool) {
	p, c := &a.p, row.C
	id, name := item.ID, item.Name
	checked, inspected := a.selected[id], a.inspected == id
	active, selecting := checked || inspected, len(a.selected) > 0
	height, portrait := rowMetrics(a.prefs.Compact)
	subtitle := item.Subtitle
	if a.duplicates[id] || item.Folder != Root {
		subtitle += "  ·  " + a.folders.displayPath(item.Folder)
	}

	element := row.Element.Height(height).PadLeft(rowPadding).PadRight(rowTrailingInset).Gap(rowGap).Items(ui.Center).Radius(p.ControlRadius)
	if item.Encrypted {
		element.Tooltip("Encrypted mod")
	}
	switch {
	case checked:
		element.Background(p.ListActive)
	case inspected:
		element.Background(p.Surface)
	default:
		element.Transition().Hover(ui.Look{}.Background(p.Surface.WithAlpha(0.6)))
	}
	if a.canEdit() {
		element.DragSource(&a.modDrag)
	}
	element.Children(func() {
		box := ui.Row(c).Width(checkWidth).Shrink(0).Center()
		if !checked && !selecting {
			box.Opacity(0).StateFrom(element).Hover(ui.Look{}.Opacity(1)).Focus(ui.Look{}.Opacity(1))
		}
		box.Children(func() {
			value := checked
			if a.check(c, &value, false, false, "Select "+name).Changed() {
				a.toggleSelection(id)
			}
		})
		a.rowPortrait(c, item, portrait)
		ui.Column(c).Grow(1).Shrink(1).MarginLeft(4).Gap(1).Children(func() {
			ui.Row(c).Items(ui.Center).Gap(4).Children(func() {
				title := ui.Text(c, name).Shrink(1).FontSize(bodySize).Weight(gfx.WeightMedium).Ellipsis().EllipsisTooltip(true)
				if !item.Enabled {
					title.Color(p.MutedForeground)
				}
				if warnings := a.modWarnings(item); len(warnings) > 0 {
					text := strings.Join(warnings, " ")
					warning := ui.Row(c).Size(24, 20).Shrink(0).Center().Radius(6).
						Hit(ui.ID(c), "Review warnings for "+name+". "+text).Tooltip(text)
					a.interactive(warning, p.SurfaceHover, p.SurfaceActive)
					if warning.Children(func() { ui.Icon(c, warningIcon(item)).Size(14, 14).Color(p.Warning) }).Clicked() {
						a.selectMod(id, 0)
					}
				}
			})
			size := float32(secondarySize)
			if a.prefs.Compact {
				size = smallSize
			}
			detail := ui.Text(c, subtitle).FontSize(size).Color(p.MutedForeground).Ellipsis()
			if !item.Enabled {
				detail.Color(p.Subtle)
			}
		})
		if showCategory {
			value := item.Category
			if conflicts {
				value = fmt.Sprint(a.entries[id].ConflictCount)
			}
			ui.Text(c, value).Width(categoryWidth).Shrink(0).FontSize(secondarySize).Color(p.Subtle).Ellipsis()
		}
		if showSize {
			ui.Text(c, item.Size).Width(sizeWidth).Shrink(0).TextEnd().FontSize(secondarySize).Color(p.Subtle)
		}
		ui.Row(c).Width(stateWidth).Shrink(0).Justify(ui.Center).Children(func() {
			label := "Enable " + name
			if item.Enabled {
				label = "Disable " + name
			}
			enabled := item.Enabled
			_, onDisk := a.entries[id]
			disabled := !onDisk || item.Ambiguous || item.Orphaned || a.op != nil
			dimmed := disabled || !a.canEdit()
			if a.togglingMod() && a.mods[a.workTask.toggle.index].ID != id {
				dimmed = disabled
			}
			if a.toggle(c.Key("enabled"), &enabled, dimmed, label, label).Disabled(disabled || !a.canEdit()).Changed() {
				a.toggleMod(item, enabled)
				c.Canvas().RequestFrame()
			}
		})
		more := a.iconButton(c, icons.Ellipsis, "Actions for "+name)
		if !active && !(a.menu.row && a.menu.rowFor == id) {
			more.Opacity(0).StateFrom(element).Hover(ui.Look{}.Opacity(1)).Focus(ui.Look{}.Opacity(1))
		}
		if more.Clicked() {
			a.menu.row, a.menu.rowFor = true, id
		}
		if a.menu.rowFor == id {
			ui.Menu(c, more, &a.menu.row, func(menu *ui.MenuItems) {
				menu.Beside()
				a.rowMenu(c, menu, item)
			})
		}
	})
	if element.Clicked() {
		a.selectMod(id, element.ClickModifiers())
	}
	ui.ContextMenu(c, element, func(menu *ui.MenuItems) { a.rowMenu(c, menu, item) })
}

func (a *app) emptyLibrary(c ui.C) {
	p := &a.p
	searched, filtered := strings.TrimSpace(a.query) != "", a.hasFilters()
	inFolder := a.scope.Kind == scopeFolder
	state, heading, message := resting, "", ""
	var action func()
	settings := func() {
		if a.button(c, "Library settings").Clicked() {
			a.settingsTab, a.page = settingsLibrary, PageSettings
		}
	}
	install := func() {
		if ui.Button(c, "Install mods…").Radius(a.p.ButtonRadius).Icon(icons.Plus).Disabled(!a.chromeEditable()).Clicked() {
			c.After(a.chooseInstall)
			c.Canvas().RequestFrame()
		}
	}
	switch {
	case a.location.loading():
		state, heading = busy, "Scanning mods…"
	case a.location.Status == statusFailed:
		state, heading, message, action = worried, "Couldn't open the library", a.location.Failure, settings
	case a.location.Status == statusNone && !searched && !filtered:
		heading, action = "Choose your Marvel Rivals mod folder", settings
	case a.scope.Kind == scopeConflicts && !searched && !filtered:
		heading = "No conflicts found"
	case !searched && !filtered:
		heading, action = "Your library is empty", install
		if inFolder {
			heading = "This folder is empty"
		}
	default:
		heading = "No matching mods"
		label := "Clear filters"
		if searched && filtered {
			label = "Clear search and filters"
		} else if searched {
			label = "Clear search"
		}
		action = func() {
			if a.button(c, label).Clicked() {
				a.clearFilters()
				a.query = ""
				a.requestSearchFocus(c)
				a.resetSelection()
			}
		}
	}
	ui.Column(c).MaxWidth(400).Items(ui.Center).Gap(8).Pad(20).Children(func() {
		a.scene(c, state)
		ui.Text(c, heading).PadTop(8).FontSize(titleSize).Weight(gfx.WeightMedium).TextCenter()
		if message != "" {
			ui.Text(c, message).MaxWidth(360).Ellipsis().EllipsisTooltip(true).FontSize(secondarySize).Color(p.MutedForeground).TextCenter()
		}
		if action != nil {
			ui.Row(c).MarginTop(10).Children(action)
		}
	})
}
