package main

import (
	"archive/zip"
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cratebug-viva/internal/gamerun"
	"cratebug-viva/internal/library"
	"cratebug-viva/internal/modtype"
	"cratebug-viva/internal/workspace"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestMain(m *testing.M) {
	nativeAppearance = func(vapp.Appearance) {}
	systemReduceMotion = func() bool { return false }
	nowFunc = func() time.Time { return time.Date(2026, 7, 1, 12, 0, 0, 0, time.Local) }
	gamerun.Running = func() (bool, error) { return false, nil }
	workspace.RecycleBin = nil
	resetUpdateStubs()
	os.Exit(m.Run())
}

// resetUpdateStubs keeps every test off the network and away from the running program.
func resetUpdateStubs() {
	fetchRelease = func(context.Context) (updateResult, error) { return updateResult{}, nil }
	downloadUpdate = func(context.Context, string, *atomic.Int64) (string, error) { return "", nil }
	applyUpdate = func(string) error { return nil }
	exitApp = func(int) {}
	fetchCharacterData = func(context.Context, string) (modtype.CharacterTable, error) { return modtype.CharacterTable{}, nil }
}

func TestBlockedPlanCannotStart(t *testing.T) {
	op := &operation{Plan: plan{Entries: []entry{
		change("Example", "Delete", changeDelete, Mod{ID: 1}),
		note("Unavailable", "Blocked entry", entryBlocked),
	}}}
	if !op.Plan.blocked() || op.Plan.ready() != 1 {
		t.Fatalf("plan ready=%d blocked=%v, want 1 ready and blocked", op.Plan.ready(), op.Plan.blocked())
	}
	if op.canStart(0) {
		t.Fatal("a blocked plan can start")
	}
}

func TestBundleFilesFollowTheBundleState(t *testing.T) {
	bundle := Mod{Name: "Moonlit butterfly", Priority: 999}
	bundle.Classic, bundle.Incomplete, bundle.Enabled = false, true, false
	files := bundle.bundleFileRows()
	if !strings.HasSuffix(files[0].Name, ".pak_crateoff") || !files[1].Present || files[2].Present {
		t.Fatalf("incomplete disabled bundle lists %v", files)
	}
	bundle.Incomplete, bundle.Enabled = false, true
	files = bundle.bundleFileRows()
	if !strings.HasSuffix(files[0].Name, ".pak") || !strings.HasSuffix(files[2].Name, ".ucas") || !files[2].Present {
		t.Fatalf("complete enabled bundle lists %v", files)
	}
}

func isolateSettings(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LOCALAPPDATA", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	return home
}

func TestSettingsSaveAndReloadTheModFolder(t *testing.T) {
	home := isolateSettings(t)
	if settings, err := loadSettings(); err != nil || settings.LibraryPath != nil {
		t.Fatalf("fresh settings: %v %v", settings.LibraryPath, err)
	}
	for _, name := range []string{"First Mods", "New Mods – 雪"} {
		library := filepath.Join(home, name)
		if err := saveLibraryPath(library); err != nil {
			t.Fatal(err)
		}
		if settings, err := loadSettings(); err != nil || settings.LibraryPath == nil || *settings.LibraryPath != library {
			t.Fatalf("reloaded %v, %v", settings.LibraryPath, err)
		}
	}
}

func TestPreferencesSurviveRestart(t *testing.T) {
	isolateSettings(t)
	first := newApp()
	first.prefs.Appearance, first.prefs.Accent = appearanceLight, accentSky
	first.prefs.Style = styleCratebug
	first.prefs.StylePinned = true
	first.prefs.SeasonalSurprises = false
	first.prefs.Compact, first.prefs.ReduceMotion = true, true
	first.prefs.ConfirmationDelay = false
	first.storePreferences(first.prefs)
	second := newApp()
	prefs := second.prefs
	if prefs.Appearance != appearanceLight || prefs.Accent != accentSky || prefs.Style != styleCratebug || !prefs.StylePinned || prefs.SeasonalSurprises || !prefs.Compact || !prefs.ReduceMotion || prefs.ConfirmationDelay {
		t.Fatalf("unexpected saved preferences: %+v", prefs)
	}
}

func TestFailedSettingsSaveKeepsPreviouslyAppliedValues(t *testing.T) {
	a, driver := open(t)
	a.scan(t.TempDir(), true)
	awaitWorkspace(t, driver, a.location.ready)
	path, err := settingsPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}

	click(t, driver, "Settings")
	click(t, driver, "Light")
	if !a.p.Dark || a.prefs.Appearance != appearanceDark || !shows(driver, "Could not save preferences") {
		t.Fatal("failed appearance save should leave Dark applied and show an error")
	}
	root := a.location.Path
	a.settingsTab = settingsLibrary
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.QueueOpenDirectory(t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "Browse…")
	if a.location.Path != root || !shows(driver, "Could not save the mod folder") {
		t.Fatal("failed folder save should leave the current library open and show an error")
	}
}

func TestSystemAppearanceFollowsChangesUntilPinned(t *testing.T) {
	a, driver := open(t)
	stop := a.watchAppearance()
	t.Cleanup(stop)
	click(t, driver, "Settings")
	click(t, driver, "System")
	driver.SetSystemAppearance(vapp.AppearanceLight)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if a.p.Dark {
		t.Fatal("the System preference did not follow the light appearance")
	}
	driver.SetSystemAppearance(vapp.AppearanceDark)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !a.p.Dark {
		t.Fatal("the System preference did not follow the dark appearance")
	}
	click(t, driver, "Light")
	driver.SetSystemAppearance(vapp.AppearanceLight)
	driver.SetSystemAppearance(vapp.AppearanceDark)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if a.p.Dark {
		t.Fatal("the system appearance replaced the explicit Light preference")
	}
}

func TestAccentsHaveLabelsAndColors(t *testing.T) {
	for _, accent := range accents {
		if accent.label() == "" {
			t.Fatalf("accent %d has no label", accent)
		}
		if accent.color(true) == accent.color(false) {
			t.Fatalf("accent %s has the same color in dark and light", accent.label())
		}
		_ = accent.onAccent(true)
		_ = accent.onAccent(false)
	}
}

func TestMaterialAccentYouFollowsTheAccent(t *testing.T) {
	if got := newPreferences(false).Style; got != styleMaterialAccentYou {
		t.Fatalf("default style is %v, want Material Accent You", got)
	}
	luminance := func(color gfx.Color) float64 {
		linear := func(channel float32) float64 {
			c := float64(channel)
			if c <= 0.04045 {
				return c / 12.92
			}
			return math.Pow((c+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(color.Red) + 0.7152*linear(color.Green) + 0.0722*linear(color.Blue)
	}
	contrast := func(a, b gfx.Color) float64 {
		lo, hi := luminance(a), luminance(b)
		if lo > hi {
			lo, hi = hi, lo
		}
		return (hi + 0.05) / (lo + 0.05)
	}
	for _, accent := range accents {
		for _, dark := range []bool{true, false} {
			p := newPalette(dark, accent, styleMaterialAccentYou, false)
			if p.Primary != accent.color(dark) {
				t.Fatalf("%s dark=%v: primary is not the accent seed", accent.label(), dark)
			}
			if p.ButtonRadius != gfx.RadiusFull || p.ControlRadius != 12 || p.InputRadius != 6 || p.CardRadius != 16 || p.DialogRadius != 24 {
				t.Fatalf("%s dark=%v: unexpected Material radii %v/%v/%v/%v/%v", accent.label(), dark, p.ButtonRadius, p.ControlRadius, p.InputRadius, p.CardRadius, p.DialogRadius)
			}
			pairs := [][2]gfx.Color{
				{p.Foreground, p.Background},
				{p.MutedForeground, p.Background},
				{p.Foreground, p.Surface},
				{p.PrimaryForeground, p.Primary},
				{p.SecondaryForeground, p.Secondary},
			}
			for _, pair := range pairs {
				if ratio := contrast(pair[0], pair[1]); ratio < 4.5 {
					t.Errorf("%s dark=%v: contrast %.2f below 4.5 for %v on %v", accent.label(), dark, ratio, pair[0], pair[1])
				}
			}
			_, _, sidebarLight := hslOf(p.Sidebar)
			_, _, canvasLight := hslOf(p.Background)
			_, _, surfaceLight := hslOf(p.Surface)
			if !(sidebarLight < canvasLight && canvasLight < surfaceLight) {
				t.Errorf("%s dark=%v: surface order sidebar/canvas/surface lightness is %v/%v/%v, want ascending like the Cratebug style", accent.label(), dark, sidebarLight, canvasLight, surfaceLight)
			}
		}
	}
	classic := newPalette(true, accentMoss, styleCratebug, false)
	if classic.ControlRadius != 10 || classic.CardRadius != 14 || classic.ButtonRadius != 10 || classic.Primary != accentMoss.color(true) {
		t.Fatalf("Cratebug style changed shape: %+v", classic)
	}
	if canvas, _, _, _ := tones(true); classic.Background != canvas {
		t.Fatal("Cratebug style changed its canvas tone")
	}
}

func TestStyleDefaultsToMaterialInOlderSettings(t *testing.T) {
	isolateSettings(t)
	path, err := settingsPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{"version":1,"preferences":{"appearance":1,"accent":2}}`)
	if err := os.WriteFile(path, legacy, 0o644); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	if a.prefs.Style != styleMaterialAccentYou || a.prefs.Accent != accentSky || a.prefs.Appearance != appearanceLight {
		t.Fatalf("legacy settings gave %+v", a.prefs)
	}
	unknown := []byte(`{"version":1,"preferences":{"appearance":1,"accent":2,"style":99}}`)
	if err := os.WriteFile(path, unknown, 0o644); err != nil {
		t.Fatal(err)
	}
	if a = newApp(); a.prefs.Style != styleMaterialAccentYou {
		t.Fatalf("unknown style gave %v, want the Material default", a.prefs.Style)
	}
}

func TestStyleChoiceApplies(t *testing.T) {
	a, driver := open(t)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "Settings")
	// July (the stubbed date): seasonal tiles have disappeared.
	if shows(driver, "Winter Wonderland") || shows(driver, "Christmas") {
		t.Fatal("seasonal style tiles are showing outside their windows")
	}
	old := nowFunc
	nowFunc = func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local) }
	defer func() { nowFunc = old }()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "Cratebug")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if a.prefs.Style != styleCratebug || a.p.CardRadius != 14 {
		t.Fatalf("Cratebug tile gave style %v card radius %v", a.prefs.Style, a.p.CardRadius)
	}
	click(t, driver, "Material Accent You")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if a.prefs.Style != styleMaterialAccentYou || a.p.ButtonRadius != gfx.RadiusFull {
		t.Fatalf("Material tile gave style %v button radius %v", a.prefs.Style, a.p.ButtonRadius)
	}
	click(t, driver, "Winter Wonderland")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if a.prefs.Style != styleWinterWonderland || len(a.p.Backdrop) != 3 {
		t.Fatalf("Winter tile gave style %v with %d backdrop stops", a.prefs.Style, len(a.p.Backdrop))
	}
	// The pin was only for the season: in July the style expires to the fallback.
	nowFunc = func() time.Time { return time.Date(2027, 7, 1, 12, 0, 0, 0, time.Local) }
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if a.p.Style != styleSummerSolstice {
		t.Fatalf("expired Winter pin in July: painted style %v, want Summer Solstice (automatic season)", a.p.Style)
	}
}

func TestWinterWonderlandPalette(t *testing.T) {
	luminance := func(color gfx.Color) float64 {
		linear := func(channel float32) float64 {
			c := float64(channel)
			if c <= 0.04045 {
				return c / 12.92
			}
			return math.Pow((c+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(color.Red) + 0.7152*linear(color.Green) + 0.0722*linear(color.Blue)
	}
	contrast := func(a, b gfx.Color) float64 {
		lo, hi := luminance(a), luminance(b)
		if lo > hi {
			lo, hi = hi, lo
		}
		return (hi + 0.05) / (lo + 0.05)
	}
	for _, dark := range []bool{true, false} {
		p := newPalette(dark, accentMoss, styleWinterWonderland, false)
		if other := newPalette(dark, accentLavender, styleWinterWonderland, false); other.Primary != p.Primary {
			t.Fatalf("dark=%v: Winter primary follows the accent, want the fixed frost scheme", dark)
		}
		if len(p.Backdrop) != 3 {
			t.Fatalf("dark=%v: backdrop has %d stops, want the frost/snow/lavender gradient", dark, len(p.Backdrop))
		}
		_, _, sidebarLight := hslOf(p.Sidebar)
		_, _, canvasLight := hslOf(p.Background)
		_, _, surfaceLight := hslOf(p.Surface)
		if !(sidebarLight < canvasLight && canvasLight < surfaceLight) {
			t.Errorf("dark=%v: surface order %v/%v/%v is not ascending", dark, sidebarLight, canvasLight, surfaceLight)
		}
		pairs := [][2]gfx.Color{
			{p.Foreground, p.Background},
			{p.MutedForeground, p.Background},
			{p.Foreground, p.Surface},
			{p.PrimaryForeground, p.Primary},
			{p.SecondaryForeground, p.Secondary},
		}
		for _, pair := range pairs {
			if ratio := contrast(pair[0], pair[1]); ratio < 4.5 {
				t.Errorf("dark=%v: contrast %.2f below 4.5 for %v on %v", dark, ratio, pair[0], pair[1])
			}
		}
		// The backdrop stays an obsidian night gradient in dark mode and glacier mist in light mode.
		if dark && p.Backdrop[1] != gfx.RGB24(0x090b10) {
			t.Errorf("dark backdrop centre is %v, want obsidian night #090b10", p.Backdrop[1])
		}
		if !dark && p.Backdrop[1] != gfx.RGB24(0xdfe8f4) {
			t.Errorf("light backdrop centre is %v, want glacier mist #dfe8f4", p.Backdrop[1])
		}
	}
}

func TestSeasonalResolution(t *testing.T) {
	date := func(month time.Month, day int) time.Time {
		return time.Date(2026, month, day, 12, 0, 0, 0, time.Local)
	}
	cases := []struct {
		month time.Month
		day   int
		want  ThemeStyle
	}{
		{time.November, 30, styleAutumnHarvest},
		{time.December, 1, styleChristmas},
		{time.December, 25, styleChristmas},
		{time.December, 26, styleChristmas},
		{time.December, 27, styleWinterWonderland},
		{time.January, 15, styleWinterWonderland},
		{time.February, 28, styleWinterWonderland},
		{time.March, 1, styleSakuraSpring},
		{time.April, 15, styleSakuraSpring},
		{time.June, 1, styleSummerSolstice},
		{time.July, 15, styleSummerSolstice},
		{time.September, 15, styleAutumnHarvest},
		{time.October, 15, styleHalloween},
		{time.October, 31, styleHalloween},
		{time.November, 15, styleAutumnHarvest},
		{time.November, 30, styleAutumnHarvest},
		{time.December, 31, styleNewYearsEve},
	}
	for _, c := range cases {
		prefs := newPreferences(false)
		if got := prefs.effectiveStyleAt(date(c.month, c.day)); got != c.want {
			t.Errorf("%v %d: effective style %v, want %v", c.month, c.day, got, c.want)
		}
	}
	leap := newPreferences(false)
	if got := leap.effectiveStyleAt(time.Date(2028, 2, 29, 12, 0, 0, 0, time.Local)); got != styleWinterWonderland {
		t.Errorf("leap day: effective style %v, want Winter Wonderland", got)
	}
	pinned := newPreferences(false)
	pinned.Style, pinned.StylePinned = styleCratebug, true
	if got := pinned.effectiveStyleAt(date(time.December, 25)); got != styleCratebug {
		t.Errorf("pinned: effective style %v, want the pinned Cratebug style", got)
	}
	off := newPreferences(false)
	off.SeasonalSurprises = false
	if got := off.effectiveStyleAt(date(time.December, 25)); got != styleMaterialAccentYou {
		t.Errorf("opted out: effective style %v, want the saved Material style", got)
	}
	offPinned := newPreferences(false)
	offPinned.Style, offPinned.StylePinned, offPinned.SeasonalSurprises = styleChristmas, true, false
	if got := offPinned.effectiveStyleAt(date(time.December, 25)); got != styleMaterialAccentYou {
		t.Errorf("opted out with pinned Christmas: effective style %v, want Material fallback", got)
	}
	// A pinned seasonal style wins only inside its window, then expires.
	seasonalPin := newPreferences(false)
	seasonalPin.Style, seasonalPin.StylePinned = styleChristmas, true
	if got := seasonalPin.effectiveStyleAt(date(time.December, 25)); got != styleChristmas {
		t.Errorf("pinned Christmas in season: effective style %v, want Christmas", got)
	}
	if got := seasonalPin.effectiveStyleAt(date(time.January, 15)); got != styleWinterWonderland {
		t.Errorf("expired Christmas pin in January: effective style %v, want Winter Wonderland", got)
	}
	if got := seasonalPin.effectiveStyleAt(date(time.July, 1)); got != styleSummerSolstice {
		t.Errorf("expired Christmas pin in July: effective style %v, want Summer Solstice", got)
	}
	if got := seasonalPin.effectiveStyleAt(date(time.February, 12)); got != styleValentinesDay {
		t.Errorf("expired Christmas pin on Feb 12: effective style %v, want Valentine's Day", got)
	}
	// Valentine's and New Year's are specific events inside Winter's window.
	fresh := newPreferences(false)
	if got := fresh.effectiveStyleAt(date(time.February, 12)); got != styleValentinesDay {
		t.Errorf("Feb 12: effective style %v, want Valentine's Day", got)
	}
	if got := fresh.effectiveStyleAt(date(time.January, 1)); got != styleNewYearsEve {
		t.Errorf("Jan 1: effective style %v, want New Year's Eve", got)
	}
	winterPin := newPreferences(false)
	winterPin.Style, winterPin.StylePinned = styleWinterWonderland, true
	if got := winterPin.effectiveStyleAt(date(time.December, 25)); got != styleWinterWonderland {
		t.Errorf("pinned Winter during Christmas: effective style %v, want Winter Wonderland", got)
	}
}

func TestChristmasPalette(t *testing.T) {
	luminance := func(color gfx.Color) float64 {
		linear := func(channel float32) float64 {
			c := float64(channel)
			if c <= 0.04045 {
				return c / 12.92
			}
			return math.Pow((c+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(color.Red) + 0.7152*linear(color.Green) + 0.0722*linear(color.Blue)
	}
	contrast := func(a, b gfx.Color) float64 {
		lo, hi := luminance(a), luminance(b)
		if lo > hi {
			lo, hi = hi, lo
		}
		return (hi + 0.05) / (lo + 0.05)
	}
	for _, dark := range []bool{true, false} {
		p := newPalette(dark, accentHoney, styleChristmas, false)
		if len(p.Backdrop) != 3 {
			t.Fatalf("dark=%v: backdrop has %d stops, want 3", dark, len(p.Backdrop))
		}
		if !dark && p.Backdrop[1] != gfx.RGB24(0xf5e8d0) {
			t.Errorf("light backdrop centre is %v, want warm cream #f5e8d0", p.Backdrop[1])
		}
		_, _, sidebarLight := hslOf(p.Sidebar)
		_, _, canvasLight := hslOf(p.Background)
		_, _, surfaceLight := hslOf(p.Surface)
		if !(sidebarLight < canvasLight && canvasLight < surfaceLight) {
			t.Errorf("dark=%v: surface order %v/%v/%v is not ascending", dark, sidebarLight, canvasLight, surfaceLight)
		}
		pairs := [][2]gfx.Color{
			{p.Foreground, p.Background},
			{p.MutedForeground, p.Background},
			{p.Foreground, p.Surface},
			{p.PrimaryForeground, p.Primary},
			{p.SecondaryForeground, p.Secondary},
		}
		for _, pair := range pairs {
			if ratio := contrast(pair[0], pair[1]); ratio < 4.5 {
				t.Errorf("dark=%v: contrast %.2f below 4.5 for %v on %v", dark, ratio, pair[0], pair[1])
			}
		}
	}
}

func TestSeasonalPalettes(t *testing.T) {
	luminance := func(color gfx.Color) float64 {
		linear := func(channel float32) float64 {
			c := float64(channel)
			if c <= 0.04045 {
				return c / 12.92
			}
			return math.Pow((c+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(color.Red) + 0.7152*linear(color.Green) + 0.0722*linear(color.Blue)
	}
	contrast := func(a, b gfx.Color) float64 {
		lo, hi := luminance(a), luminance(b)
		if lo > hi {
			lo, hi = hi, lo
		}
		return (hi + 0.05) / (lo + 0.05)
	}
	for _, theme := range seasonalThemes {
		for _, dark := range []bool{true, false} {
			p := newPalette(dark, accentMoss, theme.Style, false)
			if len(p.Backdrop) != 3 || len(p.Particles) == 0 || p.ParticleShape == particleNone {
				t.Fatalf("%s dark=%v: backdrop %d stops, particles %d shape %d", theme.ID, dark, len(p.Backdrop), len(p.Particles), p.ParticleShape)
			}
			_, _, sidebarLight := hslOf(p.Sidebar)
			_, _, canvasLight := hslOf(p.Background)
			_, _, surfaceLight := hslOf(p.Surface)
			if !(sidebarLight < canvasLight && canvasLight < surfaceLight) {
				t.Errorf("%s dark=%v: surface order %v/%v/%v is not ascending", theme.ID, dark, sidebarLight, canvasLight, surfaceLight)
			}
			pairs := [][2]gfx.Color{
				{p.Foreground, p.Background},
				{p.MutedForeground, p.Background},
				{p.Foreground, p.Surface},
				{p.PrimaryForeground, p.Primary},
				{p.SecondaryForeground, p.Secondary},
			}
			for _, pair := range pairs {
				if ratio := contrast(pair[0], pair[1]); ratio < 4.5 {
					t.Errorf("%s dark=%v: contrast %.2f below 4.5 for %v on %v", theme.ID, dark, ratio, pair[0], pair[1])
				}
			}
		}
	}
}

func TestSeasonalStyleAppliesUntilPinned(t *testing.T) {
	old := nowFunc
	nowFunc = func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.Local) }
	defer func() { nowFunc = old }()
	a, driver := open(t)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if a.p.Style != styleChristmas {
		t.Fatalf("unpinned on Dec 25: painted style %v, want Christmas", a.p.Style)
	}
	selected := func(name string) bool {
		for _, hit := range driver.Snapshot().Hits {
			if hit.Label == name && !hit.IsLabel {
				return hit.Selected
			}
		}
		t.Fatalf("no hit named %q", name)
		return false
	}
	click(t, driver, "Settings")
	if !selected("Christmas") || selected("Material Accent You") {
		t.Fatal("marker is not on the effective (automatic Christmas) style")
	}
	click(t, driver, "Settings")
	click(t, driver, "Material Accent You")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if a.p.Style != styleMaterialAccentYou || !a.prefs.StylePinned {
		t.Fatalf("after pinning Material: style %v pinned %v", a.p.Style, a.prefs.StylePinned)
	}
	click(t, driver, "Follow seasons")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if a.p.Style != styleChristmas || a.prefs.StylePinned {
		t.Fatalf("after Follow seasons: style %v pinned %v, want Christmas unpinned", a.p.Style, a.prefs.StylePinned)
	}
	if !selected("Christmas") || selected("Material Accent You") {
		t.Fatal("marker stayed on the saved style after Follow seasons")
	}
}

func TestSearchButtonRefocusesTheSearchField(t *testing.T) {
	a, driver := open(t)
	// A loaded (empty) library enables the search field.
	a.location.Status = statusReady
	a.touch()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	searchFocused := func() bool {
		focused := driver.Snapshot().Focused
		if focused.IsZero() {
			return false
		}
		for _, hit := range driver.Snapshot().Hits {
			if hit.Role == gfx.RoleTextField && hit.ID == focused {
				return true
			}
		}
		return false
	}
	click(t, driver, "Search mods")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !searchFocused() {
		t.Fatal("first Search mods click did not focus the search field")
	}
	click(t, driver, "Library")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if searchFocused() {
		t.Fatal("Library click should have moved focus away from search")
	}
	click(t, driver, "Search mods")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !searchFocused() {
		t.Fatal("second Search mods click did not refocus the search field")
	}
}

func TestSeasonalSurprisesOffHidesSeasonalThemes(t *testing.T) {
	old := nowFunc
	nowFunc = func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.Local) }
	defer func() { nowFunc = old }()
	a, driver := open(t)
	a.prefs.Style, a.prefs.StylePinned = styleChristmas, true
	a.applyPreferences()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "Settings")
	if !shows(driver, "Christmas") {
		t.Fatal("Christmas tile should be visible in season while surprises are on")
	}
	a.prefs.SeasonalSurprises = false
	a.applyPreferences()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if a.p.Style != styleMaterialAccentYou {
		t.Fatalf("opted out: painted style %v, want Material fallback", a.p.Style)
	}
	if shows(driver, "Christmas") || shows(driver, "Winter Wonderland") {
		t.Fatal("seasonal tiles are still showing with surprises off")
	}
	if shows(driver, "Follow seasons") || shows(driver, "Pinned year-round.") {
		t.Fatal("pin note is showing with surprises off")
	}
	// Pinning an everyday style while off also stays quiet until re-enabled.
	a.prefs.Style = styleMaterialAccentYou
	a.applyPreferences()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if shows(driver, "Follow seasons") || shows(driver, "Pinned year-round.") {
		t.Fatal("pin note is showing for a pinned everyday style with surprises off")
	}
	a.prefs.SeasonalSurprises = true
	a.applyPreferences()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "Follow seasons") {
		t.Fatal("pin note should return when surprises are re-enabled")
	}
}

func TestCorruptSettingsAreQuarantinedAndRecovered(t *testing.T) {
	isolateSettings(t)
	path, err := settingsPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	broken := []byte(`{"version":2,"library_path":null}`)
	if err := os.WriteFile(path, broken, 0o644); err != nil {
		t.Fatal(err)
	}
	// No backup yet: a fresh document comes back and the bad file is kept aside.
	if settings, err := loadSettings(); err != nil || settings.LibraryPath != nil {
		t.Fatalf("recovery load: %+v, %v", settings.LibraryPath, err)
	}
	if data, _ := os.ReadFile(path + ".corrupt"); string(data) != string(broken) {
		t.Fatalf("corrupt settings were not quarantined: %s", data)
	}
	// Saving works again on the recovered document.
	if err := saveLibraryPath("Mods"); err != nil {
		t.Fatal(err)
	}
	if settings, err := loadSettings(); err != nil || settings.LibraryPath == nil || *settings.LibraryPath != "Mods" {
		t.Fatalf("reloaded: %+v, %v", settings.LibraryPath, err)
	}
	// A later corruption falls back to the .bak of the last good save.
	if err := saveLibraryPath("Other Mods"); err != nil {
		t.Fatal(err)
	}
	broken = []byte("{broken")
	if err := os.WriteFile(path, broken, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSettings(); err == nil {
		t.Fatal("failed recovery write was reported as successful")
	}
	if data, err := os.ReadFile(path); err != nil || !slices.Equal(data, broken) {
		t.Fatalf("failed recovery must leave its primary available for retry: %v", err)
	}
	if err := os.Remove(path + ".tmp"); err != nil {
		t.Fatal(err)
	}
	if settings, err := loadSettings(); err != nil || settings.LibraryPath == nil || *settings.LibraryPath != "Mods" {
		t.Fatalf("backup recovery: %+v, %v", settings.LibraryPath, err)
	}
}

func TestStartupReportsSettingsRecovery(t *testing.T) {
	home := isolateSettings(t)
	path := filepath.Join(home, "Cratebug", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := reopenE2E(t)
	e.expect("text", "Cratebug recovered its settings")
	e.expect("text", "started with defaults")
}

func TestScanGroupsBundleFilesByFolder(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"Root_1_P.pak", "UI/Hud_9_P.pak", "UI/Hud_9_P.utoc", "UI/Hud_9_P.ucas", "UI/Off_2_P.pak_crateoff", "UI/Half_3_P.utoc", "notes.txt"} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := library.Discover(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	result := libraryViewModel(snapshot)
	found := map[string]Mod{}
	for _, item := range result.Mods {
		found[item.Name] = item
	}
	if len(found) != 4 {
		t.Fatalf("found %d bundles: %v", len(found), found)
	}
	if hud := found["Hud_9_P"]; hud.Classic || hud.Incomplete || !hud.Enabled || result.Folders.name(hud.Folder) != "UI" {
		t.Fatalf("complete IoStore bundle read as %+v", hud)
	}
	if found["Off_2_P"].Enabled || !found["Off_2_P"].Classic {
		t.Fatal("a .pak_crateoff bundle is not a disabled PAK")
	}
	if !found["Half_3_P"].Incomplete || found["Root_1_P"].Folder != Root {
		t.Fatal("the partial bundle or the root bundle was misread")
	}
}

func TestFolderLabelHidesNexusDownloadMetadata(t *testing.T) {
	cases := map[string]string{
		"Eevee Jubilee - Main Faile 14984 1 2026-12-04T03-15Z CNMGVq5QB": "Eevee Jubilee - Main Faile",
		"Project Galacta Mod 12806 1.7.0 2026-12-06T22-54Z alVwebL8R":    "Project Galacta Mod",
		"ZzLunaStarPajama 9999999 P 15113 1 2026-12-05T01-53Z 8nhyujmll": "ZzLunaStarPajama 9999999 P",
		"PawnCompanion 1377 1.34 9AOxMAVK5":                              "PawnCompanion",
		"Eevee Jubilee - Main Faile 14984 1 2026-12-04T03-15Z":           "Eevee Jubilee - Main Faile",
		"UI":                               "UI",
		"Eevee Jubilee - Vampy Jammies":    "Eevee Jubilee - Vampy Jammies",
		"My Mod 2 1.0":                     "My Mod 2 1.0",
		"My Mod 2 1.0 123456789":           "My Mod 2 1.0 123456789",
		"Eevee Jubilee - Main Faile 14984": "Eevee Jubilee - Main Faile 14984",
		"Hud_9_P":                          "Hud_9_P",
	}
	for name, want := range cases {
		if got := folderLabel(name); got != want {
			t.Errorf("folderLabel(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestNexusFolderLabelsAreDisplayOnly(t *testing.T) {
	a, driver := open(t)
	physical := "Eevee Jubilee - Main Faile 14984 1 2026-12-04T03-15Z CNMGVq5QB"
	result := libraryViewModel(library.Snapshot{
		Folders: []string{physical},
		Entries: []library.Entry{{Name: "AS_Jubileevee_VampyJammies", Folder: physical, Pak: "AS_Jubileevee_VampyJammies.pak", Enabled: true, Classic: true}},
	})
	if len(result.Mods) != 1 {
		t.Fatalf("got %d mods, want 1", len(result.Mods))
	}
	item := result.Mods[0]
	if got := result.Folders.displayName(item.Folder); got != "Eevee Jubilee - Main Faile" {
		t.Fatalf("displayName = %q", got)
	}
	if got := result.Folders.displayPath(item.Folder); got != "Eevee Jubilee - Main Faile" {
		t.Fatalf("displayPath = %q", got)
	}
	if got := result.Folders.name(item.Folder); got != physical {
		t.Fatalf("physical name = %q, want %q", got, physical)
	}
	if got, ok := result.Folders.relative(item.Folder); !ok || got != physical {
		t.Fatalf("relative = %q, %v; want the real folder", got, ok)
	}
	a.mods, a.folders, a.files = result.Mods, result.Folders, result.Files
	a.location.Status = statusReady
	a.touch()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "Eevee Jubilee - Main Faile") {
		t.Fatal("cleaned folder label was not drawn")
	}
	if shows(driver, "CNMGVq5QB") {
		t.Fatal("Nexus download suffix was drawn")
	}
}

func TestInspectedLibraryView(t *testing.T) {
	a, driver := open(t)
	result := libraryViewModel(library.Snapshot{Entries: []library.Entry{{Name: "Example", Pak: "Example.pak", Category: "Mesh", HeroID: "1054", HeroName: "Phoenix", SkinID: "1054301", SkinName: "Ice Phoenix", Enabled: true, Classic: true, Issue: "Inspection failed."}}})
	a.mods, a.folders, a.files = result.Mods, result.Folders, result.Files
	a.location.Status = statusReady
	a.touch()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "Phoenix · Ice Phoenix") || !shows(driver, "Mesh") {
		t.Fatal("hero, skin, or category was not shown")
	}
	item := &result.Mods[0]
	if item.resolvedPortrait() != "1054301" {
		t.Fatal("skin portrait was not selected")
	}
	item.Portrait = ""
	if item.resolvedPortrait() != "1054" {
		t.Fatal("hero portrait was not used as fallback")
	}
	click(t, driver, "Review warnings for Example. Inspection failed.")
	if !shows(driver, "Inspection failed.") {
		t.Fatal("inspection issue was not shown")
	}
}

func TestEncryptionIsAnnouncedWithoutCrowdingTheSubtitle(t *testing.T) {
	a, driver := open(t)
	a.mods = []Mod{
		{ID: 1, Name: "Locked bundle", Subtitle: "Phoenix", Enabled: true, Encrypted: true},
		{ID: 2, Name: "Ordinary bundle", Subtitle: "Storm", Enabled: true},
	}
	a.location.Status = statusReady
	a.touch()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if shows(driver, "Encrypted") {
		t.Fatal("encryption still appears in the row text")
	}
	hints := map[string]string{}
	for _, node := range driver.Accessibility() {
		if node.Role == gfx.RoleOption {
			hints[node.Label] = node.Hint
		}
	}
	if hints["Locked bundle"] != "Encrypted mod" || hints["Ordinary bundle"] != "" {
		t.Fatalf("unexpected row hints: %v", hints)
	}
	click(t, driver, "Locked bundle")
	if !shows(driver, "Encrypted") {
		t.Fatal("mod details did not show the encryption status")
	}
}

func TestCharacterTableFetchesAtStartup(t *testing.T) {
	called := make(chan struct{}, 4)
	fetchCharacterData = func(context.Context, string) (modtype.CharacterTable, error) {
		select {
		case called <- struct{}{}:
		default:
		}
		return modtype.CharacterTable{}, nil
	}
	defer resetUpdateStubs()
	_, driver := open(t)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("character table was not fetched at startup")
	}
}

func open(t *testing.T) (*app, *vapp.Driver) {
	t.Helper()
	isolateSettings(t)
	a := newApp()
	driver, err := vapp.NewDriver(ui.Configure(ui.NewPage(a.pageConfig()), config(a)), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return a, driver
}

func click(t *testing.T, driver *vapp.Driver, name string) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == name && !hit.IsLabel {
			bounds := hit.Bounds
			if err := driver.Click(bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no control named %q on screen", name)
}

func hasControl(driver *vapp.Driver, name string) bool {
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == name && !hit.IsLabel {
			return true
		}
	}
	return false
}

func shows(driver *vapp.Driver, want string) bool {
	for _, label := range driver.Snapshot().Labels {
		if strings.Contains(label.Value, want) {
			return true
		}
	}
	return false
}

func advance(t *testing.T, driver *vapp.Driver, duration time.Duration) {
	t.Helper()
	for elapsed := time.Duration(0); elapsed < duration; elapsed += 100 * time.Millisecond {
		if err := driver.Advance(100 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFirstLaunchAsksForAModFolder(t *testing.T) {
	a, driver := open(t)
	_ = a
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "Choose your Marvel Rivals mod folder") {
		t.Fatal("first launch did not ask for a mod folder")
	}
	click(t, driver, "Library settings")
	if !shows(driver, "Mod folder") {
		t.Fatal("library settings did not show the mod folder row")
	}
}

func loadFixtureLibrary(t *testing.T, a *app) {
	t.Helper()
	a.mods = []Mod{
		{ID: 1, Name: "Moonlit butterfly", Subtitle: "Psylocke · Fleeting Butterfly", Folder: Characters, Category: "Mesh", Size: "12.4 MB", Enabled: true, Priority: 999},
		{ID: 2, Name: "Darkchild butterfly", Subtitle: "Magik · Soulless Sword", Folder: Characters, Category: "Mesh", Size: "24.1 MB", Enabled: true, Priority: 999},
		{ID: 3, Name: "Clean interface", Subtitle: "Interface · Minimal HUD", Folder: Interface, Category: "UI", Size: "2.4 MB", Enabled: true, Priority: 600},
	}
	a.folders = Folders{next: customFolder + 1, nodes: []folderNode{
		{Characters, Root, "Characters"},
		{Interface, Root, "Interface"},
		{Audio, Root, "Audio"},
	}}
	a.location.Path = t.TempDir()
	a.location.Status = statusReady
	a.touch()
}

func TestDeleteWaitsForTheAcknowledgement(t *testing.T) {
	a, driver := open(t)
	loadFixtureLibrary(t, a)
	a.prefs.ConfirmationDelay = true
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "Select Moonlit butterfly")
	click(t, driver, "Actions")
	click(t, driver, "Delete mods…")
	click(t, driver, "Delete")
	if a.op == nil || a.op.Phase != phaseReview {
		t.Fatal("deletion started without the acknowledgement")
	}
	click(t, driver, "I reviewed this mod for deletion.")
	click(t, driver, "Delete (3s)")
	if a.op.Phase != phaseReview {
		t.Fatal("deletion started before the confirmation delay ended")
	}
	advance(t, driver, 3200*time.Millisecond)
	click(t, driver, "Delete")
	if a.op.Phase == phaseReview {
		t.Fatal("deletion did not start after acknowledgement and delay")
	}
}

func TestFoldersVisibleSortsSiblingsAlphabetically(t *testing.T) {
	folders := &Folders{nodes: []folderNode{
		{ID: customFolder + 2, Parent: Root, Name: "zebra"},
		{ID: customFolder, Parent: Root, Name: "Apple"},
		{ID: customFolder + 1, Parent: Root, Name: "kitty"},
		{ID: customFolder + 4, Parent: customFolder, Name: "snow"},
		{ID: customFolder + 3, Parent: customFolder, Name: "Baxter"},
	}}
	expanded := map[Folder]bool{customFolder: true}
	got := folders.visible(expanded)
	var names []string
	for _, entry := range got[1:] {
		names = append(names, folders.name(entry.ID))
	}
	want := []string{"Apple", "Baxter", "snow", "kitty", "zebra"}
	if len(names) != len(want) {
		t.Fatalf("visible folders = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("visible folders = %v, want %v", names, want)
		}
	}
}

func TestSearchNarrowsTheList(t *testing.T) {
	a, driver := open(t)
	loadFixtureLibrary(t, a)
	click(t, driver, "Search mods")
	if err := driver.Type("butterfly"); err != nil {
		t.Fatal(err)
	}
	advance(t, driver, 200*time.Millisecond)
	if len(a.visible) != 2 || !shows(driver, "Moonlit butterfly") || shows(driver, "Clean interface") {
		t.Fatalf("search shows %d rows", len(a.visible))
	}
}

func TestSearchMatchesEveryField(t *testing.T) {
	mods := []Mod{
		{ID: 1, Name: "Moonlit Butterfly", Subtitle: "Psylocke", Folder: Characters, Category: "Texture", Tags: "night wings", Enabled: true},
		{ID: 2, Name: "Clean Interface", Subtitle: "UI Pack", Folder: Interface, Category: "UI", Tags: "hud metal"},
		{ID: 3, Name: "Silent Loop", Subtitle: "SFX", Folder: Audio, Category: "Audio", Tags: "ambient", Enabled: true},
		{ID: 4, Name: "Snowdrift", Subtitle: "Environment", Folder: customFolder, Category: "Mesh", Tags: "snow", Enabled: true},
	}
	folders := &Folders{nodes: []folderNode{{ID: customFolder, Parent: Root, Name: "Winter Bundle"}}}
	duplicates := duplicateIDs(mods)
	for _, test := range []struct {
		name string
		view view
		want []int
	}{
		{"empty query", view{}, []int{1, 2, 3, 4}},
		{"blank query", view{Query: "   "}, []int{1, 2, 3, 4}},
		{"name substring", view{Query: "butter"}, []int{1}},
		{"name case-insensitive", view{Query: "MOONLIT"}, []int{1}},
		{"subtitle", view{Query: "psylocke"}, []int{1}},
		{"tags", view{Query: "hud"}, []int{2}},
		{"category", view{Query: "texture"}, []int{1}},
		{"built-in folder", view{Query: "characters"}, []int{1}},
		{"custom folder", view{Query: "winter bundle"}, []int{4}},
		{"phrase in one field", view{Query: "moonlit butterfly"}, []int{1}},
		{"phrase across fields", view{Query: "butterfly psylocke"}, nil},
		{"words across mods", view{Query: "snow wings"}, nil},
		{"trimmed query", view{Query: "  hud  "}, []int{2}},
		{"no match", view{Query: "zzz"}, nil},
		{"query with disabled state", view{Query: "hud", State: stateDisabled}, []int{2}},
		{"query excludes enabled state", view{Query: "hud", State: stateEnabled}, nil},
		{"query with other category", view{Query: "interface", Category: 7}, nil},
		{"query with its category", view{Query: "interface", Category: 8}, []int{2}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var got []int
			for _, i := range visibleMods(mods, folders, duplicates, test.view) {
				got = append(got, mods[i].ID)
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("visible mods = %v, want %v", got, test.want)
			}
		})
	}
}

func TestRescanKeepsModsUntilTheNewSnapshotArrives(t *testing.T) {
	a, _ := open(t)
	loadFixtureLibrary(t, a)
	path := a.location.Path
	a.startScan(path)
	if !a.location.loading() || len(a.mods) != 3 {
		t.Fatalf("same-folder rescan blanked the library: status=%v mods=%d", a.location.Status, len(a.mods))
	}
	if a.canEdit() || !a.chromeEditable() || !a.available() {
		t.Fatal("refresh flicker predicates: actions locked but chrome must stay painted and available")
	}
	a.location.Status = statusReady
	a.startScan(t.TempDir())
	if len(a.mods) != 0 {
		t.Fatalf("opening a different folder kept %d stale mods", len(a.mods))
	}
}

func TestRescanFromLibrarySettingsKeepsSettingsOpen(t *testing.T) {
	a, driver := open(t)
	a.scan(t.TempDir(), false)
	awaitWorkspace(t, driver, a.location.ready)
	a.settingsTab = settingsLibrary
	click(t, driver, "Settings")
	serial := a.loadKey.Serial
	click(t, driver, "Rescan")
	awaitWorkspace(t, driver, func() bool { return a.loadKey.Serial > serial && a.location.ready() })
	if !shows(driver, "Mod folder") {
		t.Fatal("manual rescan left Library settings")
	}
}

func TestWatcherRescansWithoutLeavingSettings(t *testing.T) {
	a, driver := open(t)
	libraryDir := t.TempDir()
	nested := filepath.Join(libraryDir, "Folder", "Nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"alpha_P.pak", "Zebra_P.pak"} {
		if err := os.WriteFile(filepath.Join(nested, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.scan(libraryDir, false)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	awaitWorkspace(t, driver, func() bool { return a.location.ready() })
	if len(a.mods) != 2 {
		t.Fatalf("initial scan: %d mods", len(a.mods))
	}
	snapshot, err := library.Discover(t.Context(), libraryDir)
	if err != nil {
		t.Fatal(err)
	}
	if a.watchBaseline != snapshotFingerprint(snapshot) {
		t.Fatal("watcher would rescan an unchanged library")
	}
	a.settingsTab = settingsSafety
	click(t, driver, "Settings")
	if err := os.WriteFile(filepath.Join(libraryDir, "Two_9999999_P.pak"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	awaitWorkspace(t, driver, func() bool { return len(a.mods) == 3 })
	if !shows(driver, "Confirm deletions") {
		t.Fatal("automatic rescan left Safety settings")
	}
}

func TestGameRunningBlocksWorkspaceOperation(t *testing.T) {
	e := newE2E(t)
	root := e.browseTemp()
	source := filepath.Join(t.TempDir(), "Blocked.pak")
	e.check(os.WriteFile(source, []byte("source"), 0o600))
	e.pick(source)
	e.wait("1 ready")
	previous := gamerun.Running
	gamerun.Running = func() (bool, error) { return true, nil }
	t.Cleanup(func() { gamerun.Running = previous })
	e.click("Install")
	e.wait("Close Marvel Rivals")
	if _, err := os.Stat(filepath.Join(root, "Blocked.pak")); !os.IsNotExist(err) {
		t.Fatalf("game-running gate allowed the install: %v", err)
	}
}

func TestSecondInstanceLockFails(t *testing.T) {
	isolateSettings(t)
	if err := acquireInstanceLock(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		instanceLockFile.Close()
		instanceLockFile = nil
	}()
	if err := acquireInstanceLock(); err == nil {
		t.Fatal("second acquire unexpectedly succeeded")
	}
}

func TestPlainSecondLaunchWakesTheExistingWindow(t *testing.T) {
	a := &app{}
	wakes := 0
	driver, err := vapp.NewDriver(vapp.Config{
		Width: 920, Height: 620,
		Invalidator: &a.invalidator,
		OnWake:      func() { wakes++ },
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	before := wakes
	a.receiveLaunch("")
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if wakes != before+1 {
		t.Fatalf("plain launch should wake the existing window once, got %d wakes", wakes-before)
	}
}

func TestInstallReviewCarriesBundleIdentity(t *testing.T) {
	a, _ := open(t)
	op := &operation{Request: operationRequest{Kind: requestInstall}, Phase: phaseRunning, open: true}
	bundles := []workspace.Bundle{{
		Name: "skin_9999999_P", Files: []string{"skin_9999999_P.pak"},
		Portrait: "1054301", Hero: "1054", HeroName: "Phoenix", SkinName: "Ice Phoenix", Category: "Mesh",
	}}
	a.installReview(op, bundles, "")
	if len(op.Plan.Entries) != 1 {
		t.Fatalf("entries: %+v", op.Plan.Entries)
	}
	entry := op.Plan.Entries[0]
	if entry.Item.Portrait != "1054301" || entry.Item.Hero != "1054" {
		t.Fatalf("entry identity not carried: %+v", entry.Item)
	}
	if entry.Name != "skin" || entry.Detail != "Phoenix · Ice Phoenix · Mesh" || op.Installs[0].Name != bundles[0].Name {
		t.Fatalf("unexpected install preview: %+v", entry)
	}
}

func TestInstallReviewRetargetsDestination(t *testing.T) {
	a, driver := open(t)
	loadFixtureLibrary(t, a)
	a.entries = map[int]library.Entry{99: {Folder: "Characters", Name: "skin_9999999_P"}}
	op := &operation{Title: "Install mods", Request: operationRequest{Kind: requestInstall}, Draft: draft{Folder: Root}, Phase: phaseRunning, open: true, Folders: a.folders}
	bundles := []workspace.Bundle{{
		Name: "skin_9999999_P", Files: []string{"skin_9999999_P.pak"},
		Portrait: "1054301", Hero: "1054", HeroName: "Phoenix", SkinName: "Ice Phoenix", Category: "Mesh",
	}}
	a.installReview(op, bundles, "")
	if len(op.Installs) != 1 {
		t.Fatalf("root install not ready: %+v", op.Plan.Entries)
	}
	op.installFolders[0] = Characters
	a.op = op
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasControl(driver, "Destination folder") {
		t.Fatalf("install review has no destination choice; labels: %v", driver.Snapshot().Labels)
	}

	a.installReview(op, bundles, "")
	if len(op.Installs) != 0 || len(op.installAssignments) != 0 || op.Plan.Entries[0].Status != entrySkipped || op.Plan.Entries[0].Item.Folder != Characters {
		t.Fatalf("occupied destination: installs=%d assignments=%+v entries=%+v", len(op.Installs), op.installAssignments, op.Plan.Entries)
	}

	op.installFolders[0] = Root
	a.installReview(op, bundles, "")
	if len(op.Installs) != 1 || len(op.installAssignments) != 1 || op.installAssignments[0].Folder != "" {
		t.Fatalf("back to root: installs=%d assignments=%+v", len(op.Installs), op.installAssignments)
	}

	// A nested start folder must be recognised as the default destination
	// (option paths use "/", relative paths use OS separators).
	nested := Folder(customFolder + 10)
	a.folders.nodes = append(a.folders.nodes, folderNode{ID: nested, Parent: Characters, Name: "balls"})
	nestedPath, ok := a.folders.relative(nested)
	if !ok {
		t.Fatal("nested folder has no relative path")
	}
	a.entries[100] = library.Entry{Folder: nestedPath, Name: "skin_9999999_P"}
	op.Folders = a.folders
	op.installFolders = nil
	a.installReview(op, bundles, nestedPath)
	if op.installFolders[0] != nested {
		t.Fatalf("nested default destination = %v, want %v", op.installFolders[0], nested)
	}
	if len(op.Installs) != 0 || op.Plan.Entries[0].Status != entrySkipped {
		t.Fatalf("nested occupied destination not skipped: %+v", op.Plan.Entries)
	}
}

func TestInstallReviewPerModSelection(t *testing.T) {
	a, driver := open(t)
	loadFixtureLibrary(t, a)
	op := &operation{Title: "Install mods", Request: operationRequest{Kind: requestInstall}, Draft: draft{Folder: Root}, Phase: phaseRunning, open: true, Folders: a.folders}
	bundles := []workspace.Bundle{
		{Name: "alpha_9999999_P", Files: []string{"alpha_9999999_P.pak"}},
		{Name: "beta_9999999_P", Files: []string{"beta_9999999_P.pak"}},
	}
	a.installReview(op, bundles, "")
	if len(op.Installs) != 2 || len(op.installAssignments) != 2 {
		t.Fatalf("both selected by default: installs=%d assignments=%d", len(op.Installs), len(op.installAssignments))
	}

	a.op = op
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasControl(driver, "Install alpha") || !hasControl(driver, "Install beta") {
		t.Fatalf("per-mod selection controls missing; hits: %v", driver.Snapshot().Hits)
	}

	op.installSelected[0] = false
	a.installReview(op, bundles, "")
	if len(op.Installs) != 1 || op.Installs[0].Name != "beta_9999999_P" || len(op.installAssignments) != 1 {
		t.Fatalf("deselected bundle still installs: %+v", op.Installs)
	}
	if op.Plan.Entries[0].Status != entrySkipped || !strings.Contains(op.Plan.Entries[0].Detail, "Not selected") || !op.Plan.Entries[0].selectable {
		t.Fatalf("deselected entry: %+v", op.Plan.Entries[0])
	}
	if op.Plan.Entries[1].Status != entryReady {
		t.Fatalf("remaining entry not ready: %+v", op.Plan.Entries[1])
	}

	op.installSelected[1] = false
	a.installReview(op, bundles, "")
	if len(op.Installs) != 0 || len(op.installAssignments) != 0 || op.Plan.ready() != 0 {
		t.Fatalf("all deselected: installs=%d assignments=%d ready=%d", len(op.Installs), len(op.installAssignments), op.Plan.ready())
	}
}

func TestSidebarUpdaterWalksThroughItsStates(t *testing.T) {
	releaseCheck := make(chan struct{})
	fetchRelease = func(ctx context.Context) (updateResult, error) {
		select {
		case <-releaseCheck:
		case <-ctx.Done():
			return updateResult{}, ctx.Err()
		}
		return updateResult{Version: "0.2.0", URL: "https://github.com/mewclouds/cratebug/releases/download/v0.2.0/cratebug-windows-amd64.zip", Size: 17 << 20}, nil
	}
	releaseDownload := make(chan struct{})
	downloadUpdate = func(ctx context.Context, _ string, progress *atomic.Int64) (string, error) {
		select {
		case <-releaseDownload:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return "staging", nil
	}
	applied := ""
	applyUpdate = func(staging string) error { applied = staging; return nil }
	t.Cleanup(resetUpdateStubs)
	a, driver := open(t)

	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasControl(driver, "Check for updates") {
		t.Fatal("the sidebar has no update button")
	}
	close(releaseCheck)
	awaitWorkspace(t, driver, func() bool { return a.update.phase == updateAvailable })
	if !hasControl(driver, "Update available") || hasControl(driver, "Check for updates") {
		t.Fatal("the update button did not change when an update was found")
	}
	click(t, driver, "Update available")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if a.update.phase != updateDownloading || !shows(driver, "0/17 MB") {
		t.Fatalf("download status is missing in phase %v", a.update.phase)
	}
	close(releaseDownload)
	awaitWorkspace(t, driver, func() bool { return a.update.phase == updateReady })
	if !hasControl(driver, "Restart now") || !shows(driver, "5s") || !shows(driver, "Restarting…") {
		t.Fatalf("the countdown or its notice is missing; labels: %v", driver.Snapshot().Labels)
	}
	if applied != "" {
		t.Fatal("the update was applied before the countdown ended")
	}
	advance(t, driver, 6*time.Second)
	if applied != "staging" {
		t.Fatalf("the update was not applied after the countdown: %q", applied)
	}
}

func TestUpdateCountdownWaitsForOpenWork(t *testing.T) {
	fetchRelease = func(context.Context) (updateResult, error) {
		return updateResult{Version: "0.2.0", URL: "https://github.com/mewclouds/cratebug/releases/download/v0.2.0/cratebug-windows-amd64.zip", Size: 17 << 20}, nil
	}
	downloadUpdate = func(context.Context, string, *atomic.Int64) (string, error) { return "staging", nil }
	applied := ""
	applyUpdate = func(staging string) error { applied = staging; return nil }
	t.Cleanup(resetUpdateStubs)
	a, driver := open(t)
	loadFixtureLibrary(t, a)

	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	awaitWorkspace(t, driver, func() bool { return a.update.phase == updateAvailable })
	click(t, driver, "Update available")
	awaitWorkspace(t, driver, func() bool { return a.update.phase == updateReady })
	a.openOperation(operationRequest{Kind: requestBatch, Batch: batchDelete, IDs: []int{1}})
	if a.op == nil {
		t.Fatal("the review dialog did not open")
	}
	advance(t, driver, 6*time.Second)
	if applied != "" {
		t.Fatal("the app restarted while a review was open")
	}
	a.op = nil
	click(t, driver, "Restart now")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if applied != "staging" {
		t.Fatalf("Restart now did not apply the update: %q", applied)
	}
}

func TestNewerVersion(t *testing.T) {
	for _, test := range []struct {
		tag, current string
		want         bool
	}{
		{"v0.2.0", "0.1.0", true},
		{"0.1.1", "0.1.0", true},
		{"1.0.0", "0.9.9", true},
		{"v10.0.0", "9.9.9", true},
		{"v0.1.0", "0.1.0", false},
		{"0.1.0", "0.1.0", false},
		{"v0.0.9", "0.1.0", false},
		{"0.2", "0.1.0", false},
		{"v0.2.0-beta", "0.1.0", false},
		{"", "0.1.0", false},
	} {
		if got := newerVersion(test.tag, test.current); got != test.want {
			t.Errorf("newerVersion(%q, %q) = %v, want %v", test.tag, test.current, got, test.want)
		}
	}
}

func TestRelaunchedRecognisesOnlyItsOwnStagingFolder(t *testing.T) {
	original := os.Args
	t.Cleanup(func() { os.Args = original })
	staging := filepath.Join(os.TempDir(), updatePrefix+"test")
	for _, test := range []struct {
		arguments []string
		want      bool
	}{
		{[]string{"cratebug"}, false},
		{[]string{"cratebug", relaunchFlag}, false},
		{[]string{"cratebug", relaunchFlag, staging}, true},
		{[]string{"cratebug", relaunchFlag, filepath.Join(os.TempDir(), "elsewhere")}, false},
		{[]string{"cratebug", relaunchFlag, filepath.Join(t.TempDir(), updatePrefix+"test")}, false},
	} {
		os.Args = test.arguments
		if got, ok := relaunched(); ok != test.want || (ok && got != staging) {
			t.Errorf("relaunched(%v) = %q, %v, want %v", test.arguments, got, ok, test.want)
		}
	}
}

func TestLatestGitHubRelease(t *testing.T) {
	name := fmt.Sprintf("cratebug-%s-%s.zip", runtime.GOOS, runtime.GOARCH)
	asset := "https://github.com/mewclouds/cratebug/releases/download/v9.9.9/" + name
	tag := "v" + appVersion
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		fmt.Fprintf(writer, `{"tag_name":%q,"assets":[{"name":"cratebug-other.zip","browser_download_url":"https://example.com/other.zip","size":1},{"name":%q,"browser_download_url":%q,"size":42}]}`, tag, name, asset)
	}))
	defer server.Close()
	if result, err := latestGitHubRelease(context.Background(), server.URL); err != nil || result != (updateResult{}) {
		t.Fatalf("the running version was offered as an update: %+v, %v", result, err)
	}
	tag = "v9.9.9"
	result, err := latestGitHubRelease(context.Background(), server.URL)
	if err != nil || result.Version != "9.9.9" || result.URL != asset || result.Size != 42 {
		t.Fatalf("unexpected release: %+v, %v", result, err)
	}
}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeTestFile(t *testing.T, folder, name, content string) {
	t.Helper()
	path := filepath.Join(folder, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, folder, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestExtractZip(t *testing.T) {
	folder := t.TempDir()
	payload := filepath.Join(folder, "payload")
	if err := os.MkdirAll(payload, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"cratebug.exe": "program", "assets/extra.dll": "library"}
	writeZip(t, filepath.Join(folder, "update.zip"), files)
	if err := extractZip(filepath.Join(folder, "update.zip"), payload); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if got := readTestFile(t, payload, name); got != content {
			t.Fatalf("%s is %q, want %q", name, got, content)
		}
	}
	writeZip(t, filepath.Join(folder, "escaping.zip"), map[string]string{"../escaped.txt": "bad"})
	if err := extractZip(filepath.Join(folder, "escaping.zip"), payload); err == nil {
		t.Fatal("a path outside the payload was accepted")
	}
	if _, err := os.Stat(filepath.Join(folder, "escaped.txt")); err == nil {
		t.Fatal("a file was written outside the payload")
	}
}

func TestSwapPayload(t *testing.T) {
	dir, payload := t.TempDir(), t.TempDir()
	writeTestFile(t, dir, "cratebug.exe", "old")
	writeTestFile(t, dir, "notes.txt", "keep")
	writeTestFile(t, payload, "cratebug.exe", "new")
	writeTestFile(t, payload, "assets/extra.dll", "library")
	if err := swapPayload(payload, dir); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"cratebug.exe": "new", "cratebug.exe" + oldSuffix: "old", "notes.txt": "keep", "assets/extra.dll": "library"} {
		if got := readTestFile(t, dir, name); got != content {
			t.Fatalf("%s is %q, want %q", name, got, content)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), newSuffix) {
			t.Fatalf("%s was left behind", entry.Name())
		}
	}
}

func TestSwapPayloadLeavesTheFolderUntouchedWhenItFails(t *testing.T) {
	dir, payload := t.TempDir(), t.TempDir()
	writeTestFile(t, dir, "cratebug.exe", "old")
	writeTestFile(t, dir, "assets", "a file where a folder should go")
	writeTestFile(t, payload, "A.txt", "first")
	writeTestFile(t, payload, "assets/extra.dll", "library")
	if err := swapPayload(payload, dir); err == nil {
		t.Fatal("a blocked folder was accepted")
	}
	if got := readTestFile(t, dir, "cratebug.exe"); got != "old" {
		t.Fatalf("cratebug.exe is %q, want the old program", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), newSuffix) || strings.HasSuffix(entry.Name(), oldSuffix) || entry.Name() == "A.txt" {
			t.Fatalf("%s was left behind", entry.Name())
		}
	}
}

func TestRemoveRetiredFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range retiredFiles {
		writeTestFile(t, dir, name, "old")
	}
	for _, keep := range []string{"cratebug.exe", "LICENSE", "notes.txt", "Pakvals-custom.txt"} {
		writeTestFile(t, dir, keep, "keep")
	}
	if left := removeRetiredFiles(dir); left != 0 {
		t.Fatalf("left = %d, want 0", left)
	}
	for _, name := range retiredFiles {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s was not removed: %v", name, err)
		}
	}
	for _, keep := range []string{"cratebug.exe", "LICENSE", "notes.txt", "Pakvals-custom.txt"} {
		if got := readTestFile(t, dir, keep); got != "keep" {
			t.Fatalf("%s changed to %q", keep, got)
		}
	}

	dirWithFolder := t.TempDir()
	if err := os.Mkdir(filepath.Join(dirWithFolder, "Pakvals.exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if left := removeRetiredFiles(dirWithFolder); left != 0 {
		t.Fatalf("left = %d, want 0 when skipping a directory", left)
	}
	if info, err := os.Stat(filepath.Join(dirWithFolder, "Pakvals.exe")); err != nil || !info.IsDir() {
		t.Fatalf("directory named Pakvals.exe was removed: %v", err)
	}
}
