package main

import (
	"errors"
	"fmt"
	"sync"

	"cratebug-viva/icons"
	"cratebug-viva/internal/gamedetect"
	"cratebug-viva/internal/workspace"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	settingsAppearance = iota
	settingsLibrary
	settingsNexus
	settingsSafety
	settingsAbout
)

var settingsTabs = []string{"Appearance", "Library", "Nexus", "Safety", "About"}

func (a *app) settingsCard(c ui.C) ui.Box {
	return a.card(c).PadX(18).PadY(6)
}

func (a *app) settingRow(c ui.C, title, summary string, control func()) {
	ui.Row(c.Key(title)).Items(ui.Center).Justify(ui.Between).Gap(12).PadY(12).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(170).Gap(2).Children(func() {
			ui.Text(c, title).Weight(gfx.WeightMedium)
			if summary != "" {
				ui.Wrap(c, summary).FontSize(secondarySize).Color(a.p.MutedForeground)
			}
		})
		ui.Row(c).Shrink(0).Items(ui.Center).Gap(8).Children(control)
	})
}

func (a *app) preferenceSwitch(c ui.C, value *bool, label string) bool {
	return a.toggle(c, value, false, label, label).Changed()
}

func (a *app) changePreferences(c ui.C, prefs Preferences) {
	c.After(func() { a.storePreferences(prefs) })
	c.Canvas().RequestFrame()
}

func (a *app) fixedValue(c ui.C, text string) {
	ui.Text(c, text).FontSize(secondarySize).Color(a.p.Subtle)
}

func (a *app) settingsView(c ui.C) {
	ui.Scroll(c).Grow(1).Shrink(1).PadX(pageInset).PadTop(26).PadBottom(pageInset).Gap(18).Children(func() {
		a.pageHeading(c, "Settings")
		ui.Row(c).Children(func() {
			a.segmented(c, func() {
				for index, title := range settingsTabs {
					if a.segment(c, title, -1, a.settingsTab == index) {
						a.settingsTab = index
					}
				}
			})
		})
		ui.Column(c).MaxWidth(contentWidth).Children(func() {
			switch a.settingsTab {
			case settingsLibrary:
				a.librarySettings(c)
			case settingsNexus:
				a.nexusSettings(c)
			case settingsSafety:
				a.safetySettings(c)
			case settingsAbout:
				a.aboutSettings(c)
			default:
				a.appearanceSettings(c)
			}
		})
	})
}

func (a *app) safetySettings(c ui.C) {
	a.settingsCard(c).Children(func() {
		summary := "Cratebug saves a recovery copy before deleting files."
		if workspace.RecycleBin != nil {
			summary = "Deleted files go to the Recycle Bin."
		}
		a.settingRow(c, "Confirm deletions", summary, func() {
			a.fixedValue(c, "Always on")
		})
		a.settingRow(c, "Confirmation delay", "Wait 3 seconds before enabling Delete.", func() {
			prefs := a.prefs
			if a.preferenceSwitch(c, &prefs.ConfirmationDelay, "Confirmation delay") {
				a.changePreferences(c, prefs)
			}
		})
	})
}

func (a *app) aboutSettings(c ui.C) {
	ui.Column(c).Gap(14).Children(func() {
		a.settingsCard(c).Children(func() {
			ui.Row(c).Items(ui.Center).Gap(14).PadY(12).Children(func() {
				a.mark(c, 40)
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, "Cratebug").Weight(gfx.WeightMedium)
					a.muted(c, "Marvel Rivals mod manager")
					a.muted(c, "Version "+appVersion)
				})
			})
		})
		ui.Row(c).Gap(8).Children(func() {
			if a.button(c, "Reset preferences").Clicked() {
				a.changePreferences(c, newPreferences(a.systemMotion))
			}
		})
	})
}

func (a *app) chooseLibraryFolder() {
	path, err := openModDirectory(vapp.OpenDirectoryOptions{Title: "Choose mod folder"})
	switch {
	case errors.Is(err, vapp.ErrCanceled):
	case err != nil:
		a.prefs.LocationMessage = fmt.Sprintf("Could not choose a folder: %v", err)
	case path != "":
		a.prefs.LocationMessage = ""
		a.scan(path, true)
	}
}

func (a *app) librarySettings(c ui.C) {
	p := &a.p
	loading := a.location.loading() || a.workTask != nil || a.libraryLookup != nil
	ui.Column(c).Gap(14).Children(func() {
		a.settingsCard(c).Children(func() {
			summary := a.location.Path
			if summary == "" {
				summary = "No folder selected"
			}
			a.settingRow(c, "Mod folder", summary, func() {
				if a.button(c, "Browse…").Disabled(loading).Clicked() {
					c.After(a.chooseLibraryFolder)
					c.Canvas().RequestFrame()
				}
				if a.location.Path != "" {
					if a.button(c, "Rescan").Disabled(loading).Clicked() {
						a.rescan()
					}
				}
			})
		})
		a.settingsCard(c.Key("detect-library")).Children(func() {
			summary := ""
			if a.librarySuggestion.inUse {
				summary = "Folder already in use"
			}
			a.settingRow(c, "Game launcher", summary, func() {
				launcher := a.libraryLauncher
				if choice(a, c, &launcher, []gamedetect.Launcher{gamedetect.Steam, gamedetect.Epic}, func(launcher gamedetect.Launcher) string {
					return string(launcher)
				}, "Game launcher").Icons([]gfx.Icon{icons.BrandSteam, icons.BrandEpicgames}).Disabled(loading).Changed() {
					c.After(func() { a.saveLibraryLauncher(launcher) })
					c.Canvas().RequestFrame()
				}
				if a.button(c, "Find folder").Icon(icons.Search).Disabled(loading).Clicked() {
					a.librarySuggestion, a.prefs.LocationMessage = librarySuggestion{}, ""
					a.libraryLookup = &libraryLookup{launcher: a.libraryLauncher, current: a.location.Path}
					c.Canvas().RequestFrame()
				}
			})
			if suggestion := a.librarySuggestion; suggestion.path != "" && !suggestion.inUse {
				a.settingRow(c, "Found mod folder", suggestion.path, func() {
					if ui.Button(c, "Use folder").Radius(p.ButtonRadius).Disabled(loading).Clicked() {
						c.After(func() { a.scan(suggestion.path, true) })
						c.Canvas().RequestFrame()
					}
				})
			}
		})
		if a.location.Status == statusFailed {
			a.callout(c, icons.TriangleAlert, p.Warning, func() { ui.Text(c, a.location.Failure).Shrink(1).Ellipsis().EllipsisTooltip(true) })
		}
		for index, notice := range a.location.notices() {
			a.callout(c.KeyInt(index), icons.TriangleAlert, p.Warning, func() { ui.Wrap(c, notice) })
		}
		if a.prefs.LocationMessage != "" {
			a.callout(c, icons.Info, p.Info, func() { ui.Wrap(c, a.prefs.LocationMessage) })
		}
	})
}

type previewPaletteKey struct {
	dark   bool
	accent Accent
	style  ThemeStyle
}

var (
	previewPaletteMu    sync.Mutex
	previewPaletteCache = map[previewPaletteKey]palette{}
)

func cachedPreviewPalette(dark bool, accent Accent, style ThemeStyle) palette {
	key := previewPaletteKey{dark: dark, accent: accent, style: style}
	previewPaletteMu.Lock()
	if cached, ok := previewPaletteCache[key]; ok {
		previewPaletteMu.Unlock()
		return cached
	}
	previewPaletteMu.Unlock()
	built := newPalette(dark, accent, style, false)
	previewPaletteMu.Lock()
	previewPaletteCache[key] = built
	previewPaletteMu.Unlock()
	return built
}

func (a *app) appearanceSettings(c ui.C) {
	p := &a.p
	now := nowFunc()
	effectiveStyle := a.prefs.effectiveStyleAt(now)
	effectiveDark := a.effectiveDark()
	group := func(title string, body func()) {
		a.settingsCard(c.Key(title)).PadY(16).Gap(12).Children(func() {
			a.sectionHeading(c, title)
			body()
		})
	}
	ui.Column(c).Gap(14).Children(func() {
		group("Style", func() {
			ui.Flow(c).Gap(12).Children(func() {
				for _, style := range themeStyles {
					// Seasonal tiles only appear inside their window, and never
					// when seasonal surprises are off: off means gone. An expired
					// saved seasonal style has already been reset, so no exception.
					if theme, seasonal := seasonalByStyle(style); seasonal && (!a.prefs.SeasonalSurprises || (style != a.prefs.Style && !theme.Contains(now))) {
						continue
					}
					if a.previewChoice(c, style.label(), 252, effectiveStyle == style, func() { a.stylePreview(c, style, effectiveDark) }) {
						prefs := a.prefs
						prefs.Style = style
						prefs.StylePinned = true
						a.changePreferences(c, prefs)
					}
				}
			})
			if a.prefs.StylePinned && a.prefs.SeasonalSurprises {
				ui.Row(c).Items(ui.Center).Gap(8).Children(func() {
					pinned := "Pinned year-round."
					if _, seasonal := seasonalByStyle(a.prefs.Style); seasonal {
						pinned = "Pinned for its season."
					}
					a.muted(c, pinned)
					if a.linkButton(c, "Follow seasons").Clicked() {
						prefs := a.prefs
						prefs.StylePinned = false
						a.changePreferences(c, prefs)
					}
				})
			} else if seasonal, active := a.prefs.seasonalNow(now); active {
				a.muted(c, seasonal.Name+" · automatic until "+seasonal.EndLabel)
			}
		})
		group("Appearance", func() {
			ui.Flow(c).Gap(12).Children(func() {
				for _, option := range []struct {
					value Appearance
					label string
				}{{appearanceSystem, "System"}, {appearanceLight, "Light"}, {appearanceDark, "Dark"}} {
					dark := option.value == appearanceDark || (option.value == appearanceSystem && a.systemDark)
					if a.previewChoice(c, option.label, 168, a.prefs.Appearance == option.value, func() { a.themePreview(c, dark, effectiveStyle) }) {
						prefs := a.prefs
						prefs.Appearance = option.value
						a.changePreferences(c, prefs)
					}
				}
			})
		})
		group("Accent", func() {
			ui.Flow(c).Gap(8).Children(func() {
				for _, accent := range accents {
					selected := accent == a.prefs.Accent
					label := accent.label()
					swatch := ui.Row(c.Key(label)).Height(controlHeight).PadX(12).Gap(8).Items(ui.Center).Radius(p.ControlRadius).
						HitWith(ui.ID(c), label, gfx.HitOptions{Selected: selected})
					if selected {
						swatch.Background(p.SurfaceActive)
					}
					a.interactive(swatch, p.SurfaceHover, p.SurfaceActive)
					clicked := swatch.Children(func() {
						ui.Row(c).Size(16, 16).Radius(8).Background(accent.color(p.Dark))
						ui.Text(c, label).Weight(gfx.WeightMedium)
					}).Clicked()
					if clicked {
						prefs := a.prefs
						prefs.Accent = accent
						a.changePreferences(c, prefs)
					}
				}
			})
		})
		group("Library density", func() {
			ui.Flow(c).Gap(12).Children(func() {
				for _, compact := range []bool{false, true} {
					label := "Comfortable"
					if compact {
						label = "Compact"
					}
					if a.previewChoice(c, label, 252, a.prefs.Compact == compact, func() { a.densityPreview(c, compact) }) {
						prefs := a.prefs
						prefs.Compact = compact
						a.changePreferences(c, prefs)
					}
				}
			})
		})
		a.settingsCard(c).Children(func() {
			a.settingRow(c, "Reduce motion", "", func() {
				prefs := a.prefs
				if a.preferenceSwitch(c, &prefs.ReduceMotion, "Reduce motion") {
					a.changePreferences(c, prefs)
				}
			})
			a.settingRow(c, "Seasonal surprises", "Surprise themes during holidays and seasons.", func() {
				prefs := a.prefs
				if a.preferenceSwitch(c, &prefs.SeasonalSurprises, "Seasonal surprises") {
					if !prefs.SeasonalSurprises {
						prefs.StylePinned = false
					}
					a.changePreferences(c, prefs)
				}
			})
		})
	})
}

func (a *app) previewChoice(c ui.C, label string, width float32, selected bool, preview func()) bool {
	p := &a.p
	border := p.Border
	if selected {
		border = p.Primary
	}
	tile := ui.Column(c.Key(label)).Width(width).Height(108).Pad(7).Gap(7).Radius(p.CardRadius-2).Border(1, border).
		HitWith(ui.ID(c), label, gfx.HitOptions{Selected: selected})
	a.interactive(tile, p.SurfaceHover, p.SurfaceActive)
	return tile.Children(func() {
		preview()
		ui.Row(c).Items(ui.Center).Justify(ui.Between).PadX(4).Children(func() {
			ui.Text(c, label).FontSize(secondarySize).Weight(gfx.WeightMedium)
			if selected {
				ui.Icon(c, icons.Check).Size(chevronSize, chevronSize).Color(p.Primary)
			}
		})
	}).Clicked()
}

func (a *app) stylePreview(c ui.C, style ThemeStyle, dark bool) {
	candidate := cachedPreviewPalette(dark, a.prefs.Accent, style)
	ui.Row(c).Height(62).Radius(8).Clip().Background(candidate.Sidebar).Children(func() {
		ui.Column(c).Width(38).Shrink(0).Gap(5).PadTop(10).PadLeft(8).Items(ui.Start).Children(func() {
			ui.Row(c).Size(20, 4).Radius(2).Background(candidate.Primary)
			ui.Row(c).Size(16, 4).Radius(2).Background(candidate.Foreground.WithAlpha(0.35))
			ui.Row(c).Size(18, 4).Radius(2).Background(candidate.Foreground.WithAlpha(0.35))
		})
		panel := ui.Column(c).Grow(1).MarginSides(5, 5, 5, 0).Pad(8).Gap(5).Radius(6).Background(candidate.Background).Items(ui.Start)
		if _, seasonal := seasonalByStyle(style); seasonal {
			panel.Border(1, candidate.Border)
			panel.DrawOver(func(d *ui.DrawContext) {
				drawStylePreviewAccent(d.Canvas, d.Rect, style, candidate.Dark)
			})
		}
		panel.Children(func() {
			ui.Row(c).Size(34, 9).Radius(candidate.ButtonRadius).Background(candidate.Primary)
			ui.Row(c).FillWidth().Height(12).Radius(candidate.ControlRadius).Background(candidate.Surface)
			ui.Row(c).FillWidth().Height(12).Radius(candidate.ControlRadius).Background(candidate.Surface)
		})
	})
}

func (a *app) themePreview(c ui.C, dark bool, effectiveStyle ThemeStyle) {
	candidate := cachedPreviewPalette(dark, a.prefs.Accent, effectiveStyle)
	canvas, sidebar, surface, text := candidate.Background, candidate.Sidebar, candidate.Surface, candidate.Foreground
	bar := func(width float32, tint gfx.Color) {
		ui.Row(c).Size(width, 4).Radius(2).Background(tint)
	}
	ui.Row(c).Height(62).Radius(8).Clip().Background(sidebar).Children(func() {
		ui.Column(c).Width(38).Shrink(0).Gap(5).PadTop(10).PadLeft(8).Items(ui.Start).Children(func() {
			bar(20, a.prefs.Accent.color(dark))
			bar(16, text.WithAlpha(0.35))
			bar(18, text.WithAlpha(0.35))
		})
		ui.Column(c).Grow(1).MarginSides(5, 5, 5, 0).Pad(8).Gap(5).Radius(6).Background(canvas).Items(ui.Start).Children(func() {
			bar(34, text.WithAlpha(0.9))
			ui.Row(c).FillWidth().Height(9).Radius(3).Background(surface)
			ui.Row(c).FillWidth().Height(9).Radius(3).Background(surface)
		})
	})
}

func (a *app) densityPreview(c ui.C, compact bool) {
	p := &a.p
	height, portrait := rowMetrics(compact)
	title, detail := float32(12), float32(11)
	if compact {
		title, detail = 11, 10
	}
	tile := Mod{Portrait: "psylocke-fleeting-butterfly"}
	ui.Row(c).Height(62).Items(ui.Center).PadX(8).Radius(8).Background(p.Background).Children(func() {
		ui.Row(c).Grow(1).Height(height * 0.8).Items(ui.Center).Gap(8).PadX(8).Radius(7).Background(p.Surface).Children(func() {
			a.portrait(c, &tile, portrait*0.8)
			ui.Column(c).Grow(1).Shrink(1).Children(func() {
				ui.Text(c, "Moonlit butterfly").FontSize(title).Weight(gfx.WeightMedium).Ellipsis()
				ui.Text(c, "Psylocke · Fleeting Butterfly").FontSize(detail).Color(p.MutedForeground).Ellipsis()
			})
		})
	})
}
