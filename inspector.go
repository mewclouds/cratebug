package main

import (
	"fmt"
	"slices"
	"strings"

	"cratebug-viva/icons"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func overlappingPaths(left, right []string) []string {
	var shared []string
	for len(left) > 0 && len(right) > 0 {
		switch strings.Compare(left[0], right[0]) {
		case -1:
			left = left[1:]
		case 1:
			right = right[1:]
		default:
			shared = append(shared, left[0])
			left, right = left[1:], right[1:]
		}
	}
	return shared
}

func (a *app) inspectorConflicts(c ui.C, id int) {
	expanded := a.conflictDetailsFor == id
	ui.Column(c.Key("conflict-details")).Gap(8).Children(func() {
		icon := icons.ChevronRight
		if expanded {
			icon = icons.ChevronDown
		}
		toggle := ui.Row(c.Key("toggle")).Height(30).Items(ui.Center).Gap(8).PadX(8).Radius(a.p.ControlRadius).
			HitWith(ui.ID(c), "Conflict details", gfx.HitOptions{Expandable: true, Expanded: expanded})
		a.interactive(toggle, a.p.SurfaceHover, a.p.SurfaceActive)
		if toggle.Children(func() {
			ui.Icon(c, icon).Size(chevronSize, chevronSize).Color(a.p.MutedForeground)
			a.sectionLabel(c, "Conflict details")
		}).Clicked() {
			a.conflictDetailsFor = id
			if expanded {
				a.conflictDetailsFor = 0
			}
			c.Canvas().RequestFrame()
		}
		if !expanded {
			return
		}
		for _, group := range a.conflictGroups {
			if !slices.Contains(group.mods, id) {
				continue
			}
			for _, otherID := range group.mods {
				if otherID == id {
					continue
				}
				other := a.findMod(otherID)
				paths := overlappingPaths(group.shared[id], group.shared[otherID])
				if other == nil || len(paths) == 0 {
					continue
				}
				a.well(c.KeyInt(otherID)).Gap(4).Pad(10).Children(func() {
					ui.Wrap(c, other.Name)
					a.muted(c, fmt.Sprintf("%s · priority %d", a.folders.displayPath(other.Folder), other.Priority)).Ellipsis()
					for _, path := range paths {
						ui.Wrap(c, path).FontSize(smallSize).Color(a.p.MutedForeground)
					}
				})
			}
		}
	})
}

func (a *app) fact(c ui.C, label string, value func()) {
	ui.Row(c.Key(label)).Justify(ui.Between).Items(ui.Center).Gap(16).MinHeight(24).Children(func() {
		ui.Text(c, label).Shrink(0).FontSize(secondarySize).Color(a.p.MutedForeground)
		ui.Row(c).Shrink(1).Items(ui.Center).Gap(4).Children(value)
	})
}

func (a *app) factText(c ui.C, label, value string) {
	a.fact(c, label, func() {
		ui.Text(c, value).Shrink(1).FontSize(secondarySize).TextEnd().Ellipsis().EllipsisTooltip(true)
	})
}

func (a *app) inspectorScroll(c ui.C, item *Mod) {
	ui.Scroll(c.KeyInt(item.ID)).Grow(1).Shrink(1).Pad(18).Children(func() { a.inspectorBody(c, item) })
}

func (a *app) inspectorBody(c ui.C, item *Mod) {
	p := &a.p
	id := item.ID
	warnings := a.modWarnings(item)
	ui.Column(c).Gap(18).Children(func() {
		ui.Row(c).Items(ui.Start).Gap(12).Children(func() {
			a.portrait(c, item, 60)
			ui.Column(c).Grow(1).Shrink(1).Gap(3).PadTop(4).Children(func() {
				ui.Text(c, item.Name).FontSize(titleSize).Weight(gfx.WeightMedium).Ellipsis().EllipsisTooltip(true)
				ui.Text(c, item.Subtitle).FontSize(secondarySize).Color(p.MutedForeground).Ellipsis().EllipsisTooltip(true)
			})
			if a.iconButton(c, icons.X, "Close details").Clicked() {
				a.inspected, a.drawer = 0, false
				a.list.Select(-1)
			}
		})
		ui.Row(c).Items(ui.Center).Justify(ui.Between).Gap(8).Children(func() {
			color := p.MutedForeground
			if item.Enabled {
				color = p.Success
			}
			ui.Row(c).Items(ui.Center).Gap(8).Children(func() {
				ui.Row(c).Size(7, 7).Radius(4).Background(color)
				ui.Text(c, item.stateLabel()).FontSize(secondarySize).Color(color)
			})
			ui.Row(c).Items(ui.Center).Gap(4).Children(func() {
				if a.chromeEditable() && !item.Orphaned {
					label := "Edit…"
					if item.Incomplete || item.Ambiguous {
						label = "Edit tags…"
					}
					if a.button(c, label).Icon(icons.Pencil).Small().Clicked() {
						a.openOperation(operationRequest{Kind: requestEdit, IDs: []int{id}})
					}
				}
				more := a.iconButton(c, icons.Ellipsis, "Mod actions")
				if more.Clicked() {
					a.menu.inspector = true
				}
				ui.Menu(c, more, &a.menu.inspector, func(menu *ui.MenuItems) { a.rowMenu(c, menu, item) })
			})
		})
		if len(warnings) > 0 {
			a.callout(c, warningIcon(item), p.Warning, func() {
				ui.Column(c).Gap(8).Children(func() {
					for _, text := range warnings {
						ui.Wrap(c, text).FontSize(secondarySize)
					}
				})
			})
		}
		ui.Column(c).Gap(4).Children(func() {
			a.sectionLabel(c, "Details").PadBottom(2)
			if a.chromeEditable() {
				a.fact(c, "Load priority", func() {
					ui.Text(c, fmt.Sprint(item.Priority)).FontSize(secondarySize)
					change := a.namedLink(c, "Change…", "Change load priority")
					if item.Incomplete || item.Ambiguous {
						change.Opacity(0.5)
					} else if change.Clicked() {
						a.openOperation(operationRequest{Kind: requestBatch, Batch: batchPriority, IDs: []int{id}})
					}
				})
			}
			a.factText(c, "Format", item.bundleType())
			a.factText(c, "Category", item.Category)
			a.factText(c, "Folder", a.folders.displayPath(item.Folder))
			a.factText(c, "Size", item.Size)
			if item.Encrypted {
				a.factText(c, "Encryption", "Encrypted")
			}
		})
		if item.Conflict {
			a.inspectorConflicts(c, id)
		}
		if a.chromeEditable() && !item.Orphaned {
			ui.Column(c).Gap(6).Children(func() {
				ui.Row(c).Items(ui.Center).Justify(ui.Between).Gap(8).Children(func() {
					a.sectionLabel(c, "Tags")
					if a.namedLink(c, "Edit…", "Edit tags").Clicked() {
						a.openOperation(operationRequest{Kind: requestBatch, Batch: batchTags, IDs: []int{id}})
					}
				})
				tags := item.tagList()
				ui.Flow(c).Gap(6).Children(func() {
					if len(tags) == 0 {
						a.muted(c, "No tags")
					}
					for _, tag := range tags {
						ui.Text(c, tag).FontSize(smallSize).Background(p.SurfaceHover).PadX(10).PadY(3).Radius(gfx.RadiusFull)
					}
				})
			})
		}
		if item.Description != "" {
			ui.Wrap(c, item.Description).FontSize(secondarySize).Color(p.MutedForeground)
		}
		a.modFiles(c, item)
	})
}

func (a *app) modFiles(c ui.C, item *Mod) {
	p := &a.p
	files := a.fileRows(item)
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Items(ui.Center).Justify(ui.Between).Gap(8).Children(func() {
			a.sectionLabel(c, fmt.Sprintf("Files · %d", len(files)))
			if a.linkButton(c, "Copy names").Clicked() {
				var names []string
				for _, file := range files {
					if file.Present {
						names = append(names, file.Name)
					}
				}
				if err := ui.SetClipboardText(strings.Join(names, "\n")); err != nil {
					a.toaster.Show("Could not copy filenames", err.Error(), ui.ToastError)
				} else {
					a.toaster.Show("Filenames copied", "", ui.ToastSuccess)
				}
			}
		})
		ui.Column(c).Children(func() {
			for index, file := range files {
				ui.Row(c.KeyInt(index)).Height(26).Items(ui.Center).Gap(8).Children(func() {
					icon, color := icons.File, p.Subtle
					if !file.Present {
						icon, color = icons.TriangleAlert, p.Warning
					}
					ui.Icon(c, icon).Size(14, 14).Shrink(0).Color(color)
					ui.Text(c, file.Name).Grow(1).Shrink(1).FontSize(secondarySize).Color(p.MutedForeground).Ellipsis().EllipsisTooltip(true)
					if !file.Present {
						ui.Text(c, "Missing").Shrink(0).FontSize(smallSize).Color(p.Warning)
					}
				})
			}
		})
	})
}

// inspectorDrawer shows the details over the page when the window is too narrow to dock them.
func (a *app) inspectorDrawer(c ui.C) {
	if !a.drawer {
		return
	}
	item := a.findMod(a.inspected)
	if item == nil || a.docked() {
		a.drawer = false
		return
	}
	ui.Drawer(c, &a.drawer, "", ui.DrawerSpec{Side: ui.DrawerRight, Size: 370}, func() {
		surface := ui.Column(c).Fill().Background(a.p.Surface)
		if a.winterFrost() {
			surface.Draw(func(d *ui.DrawContext) {
				a.drawFrostCorners(d.Canvas, d.Rect, frostCard)
			})
		}
		surface.Children(func() { a.inspectorScroll(c, item) })
	}, nil)
	if !a.drawer {
		a.inspected = 0
		a.list.Select(-1)
	}
}

func (a *app) showFiles(id int) {
	a.filesFor, a.filesOpen = id, true
}

func (a *app) filesDialog(c ui.C) {
	item := a.findMod(a.filesFor)
	if item == nil {
		a.filesOpen = false
		return
	}
	a.modal(c, &a.filesOpen, "Mod files", ui.ModalSpec{Width: 460}, func() {
		p := &a.p
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, a.folders.displayPath(item.Folder)).Color(p.MutedForeground)
			for _, file := range a.fileRows(item) {
				mark, color := "✓", p.MutedForeground
				if !file.Present {
					mark, color = "!", p.Warning
				}
				ui.Text(c, mark+"  "+file.Name).Mono().FontSize(12).Color(color).Ellipsis()
			}
		})
	}, nil)
}
