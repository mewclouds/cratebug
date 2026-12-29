package main

import (
	"os"
	"time"
)

// nowFunc is the clock seasonal resolution reads; tests replace it.
var nowFunc = func() time.Time {
	if seasonalDateOverride != nil {
		return *seasonalDateOverride
	}
	return time.Now()
}

// CRATEBUG_SEASONAL_DATE=2026-10-31 pins the seasonal clock, for screenshots.
var seasonalDateOverride = func() *time.Time {
	value := os.Getenv("CRATEBUG_SEASONAL_DATE")
	if value == "" {
		return nil
	}
	parsed, err := time.ParseInLocation("2006-01-02", value, time.Local)
	if err != nil {
		return nil
	}
	return &parsed
}()

type monthDay struct{ month, day int }

func (d monthDay) value() int { return d.month*100 + d.day }

func inWindow(start, end monthDay) func(time.Time) bool {
	return func(t time.Time) bool {
		value := monthDay{int(t.Month()), t.Day()}.value()
		if start.value() <= end.value() {
			return value >= start.value() && value <= end.value()
		}
		return value >= start.value() || value <= end.value()
	}
}

type seasonalTheme struct {
	ID       string
	Name     string
	Style    ThemeStyle
	Priority int
	EndLabel string
	Contains func(time.Time) bool
}

var seasonalThemes = []seasonalTheme{
	{ID: "christmas", Name: "Christmas", Style: styleChristmas, Priority: 20, EndLabel: "Dec 26",
		Contains: inWindow(monthDay{12, 1}, monthDay{12, 26})},
	{ID: "halloween", Name: "Halloween", Style: styleHalloween, Priority: 20, EndLabel: "Oct 31",
		Contains: inWindow(monthDay{10, 1}, monthDay{10, 31})},
	{ID: "valentines-day", Name: "Valentine's Day", Style: styleValentinesDay, Priority: 20, EndLabel: "Feb 14",
		Contains: inWindow(monthDay{2, 10}, monthDay{2, 14})},
	{ID: "new-years-eve", Name: "New Year's Eve", Style: styleNewYearsEve, Priority: 20, EndLabel: "Jan 2",
		Contains: inWindow(monthDay{12, 31}, monthDay{1, 2})},
	{ID: "winter-wonderland", Name: "Winter Wonderland", Style: styleWinterWonderland, Priority: 10, EndLabel: "Feb 29",
		Contains: inWindow(monthDay{12, 1}, monthDay{2, 29})},
	{ID: "sakura-spring", Name: "Sakura Spring", Style: styleSakuraSpring, Priority: 10, EndLabel: "May 31",
		Contains: inWindow(monthDay{3, 1}, monthDay{5, 31})},
	{ID: "summer-solstice", Name: "Summer Solstice", Style: styleSummerSolstice, Priority: 10, EndLabel: "Aug 31",
		Contains: inWindow(monthDay{6, 1}, monthDay{8, 31})},
	{ID: "autumn-harvest", Name: "Autumn Harvest", Style: styleAutumnHarvest, Priority: 10, EndLabel: "Nov 30",
		Contains: inWindow(monthDay{9, 1}, monthDay{11, 30})},
}

func seasonalByStyle(style ThemeStyle) (seasonalTheme, bool) {
	for _, theme := range seasonalThemes {
		if theme.Style == style {
			return theme, true
		}
	}
	return seasonalTheme{}, false
}

func seasonalFor(t time.Time) (seasonalTheme, bool) {
	var best seasonalTheme
	found := false
	for _, theme := range seasonalThemes {
		if theme.Contains(t) && (!found || theme.Priority > best.Priority) {
			best, found = theme, true
		}
	}
	return best, found
}

func (p *Preferences) seasonalNow(now time.Time) (seasonalTheme, bool) {
	if !p.SeasonalSurprises || p.StylePinned {
		return seasonalTheme{}, false
	}
	return seasonalFor(now)
}

// effectiveStyleAt is the style to paint with at now. A pinned everyday
// style always wins; a pinned seasonal style wins only inside its own
// window and then expires, so seasonal surprises always disappear.
func (p *Preferences) effectiveStyleAt(now time.Time) ThemeStyle {
	if !p.SeasonalSurprises {
		if _, seasonal := seasonalByStyle(p.Style); seasonal {
			return styleMaterialAccentYou
		}
		return p.Style
	}
	if p.StylePinned {
		if theme, seasonal := seasonalByStyle(p.Style); seasonal {
			if theme.Contains(now) {
				return p.Style
			}
		} else {
			return p.Style
		}
	}
	if p.SeasonalSurprises {
		if theme, ok := seasonalFor(now); ok {
			return theme.Style
		}
	}
	if _, seasonal := seasonalByStyle(p.Style); seasonal {
		return styleMaterialAccentYou
	}
	return p.Style
}

// resetExpiredSeasonalStyle wipes a saved seasonal style once its window
// has passed. Seasonal styles are limited edition: the pin does not carry
// to next year. Everyday styles are never touched.
func (p Preferences) resetExpiredSeasonalStyle(now time.Time) (Preferences, bool) {
	theme, seasonal := seasonalByStyle(p.Style)
	if !seasonal || theme.Contains(now) {
		return p, false
	}
	p.Style = styleMaterialAccentYou
	p.StylePinned = false
	return p, true
}

// savedEffectiveStyle resolves the style from the settings file without an
// app, for choosing the window icon at startup.
func savedEffectiveStyle() ThemeStyle {
	prefs := newPreferences(false)
	if settings, err := loadSettings(); err == nil && settings.Preferences != nil {
		saved := settings.Preferences
		if saved.Style >= styleMaterialAccentYou && saved.Style <= styleNewYearsEve {
			prefs.Style = saved.Style
		}
		if saved.StylePinned != nil {
			prefs.StylePinned = *saved.StylePinned
		}
		if saved.SeasonalSurprises != nil {
			prefs.SeasonalSurprises = *saved.SeasonalSurprises
		}
	}
	return prefs.effectiveStyleAt(nowFunc())
}
