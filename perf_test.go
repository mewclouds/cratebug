package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

func isolateBenchSettings(b *testing.B) {
	b.Helper()
	home := b.TempDir()
	b.Setenv("HOME", home)
	b.Setenv("LOCALAPPDATA", home)
	b.Setenv("XDG_CONFIG_HOME", home)
}

func populateBenchLibrary(b *testing.B, a *app, modCount, folderCount int) {
	b.Helper()
	nodes := make([]folderNode, 0, folderCount)
	for i := range folderCount {
		id := Folder(int(customFolder) + 1 + i)
		parent := Root
		if i >= 4 {
			parent = Folder(int(customFolder) + 1 + (i % 4))
		}
		name := fmt.Sprintf("Hero Pack %d 12345 1.2.0 2026-12-01T10-20-30Z Ab12Cd34E", i)
		nodes = append(nodes, folderNode{ID: id, Parent: parent, Name: name})
	}
	mods := make([]Mod, 0, modCount)
	for i := range modCount {
		folder := nodes[i%len(nodes)].ID
		mods = append(mods, Mod{
			ID:       i + 1,
			Name:     fmt.Sprintf("Skin Mod %03d", i+1),
			Subtitle: "Psylocke · Fleeting Butterfly",
			Folder:   folder,
			Category: "Mesh",
			Size:     "12.4 MB",
			Portrait: "1011100",
			Hero:     "1011",
			Enabled:  i%3 != 0,
			Priority: 500 + (i % 10),
			Conflict: i%10 == 0,
			Tags:     "skin, favorite",
		})
	}
	a.folders = Folders{nodes: nodes, next: Folder(int(customFolder) + 1 + folderCount)}
	for i := range 4 {
		a.expanded[nodes[i].ID] = true
	}
	a.mods = mods
	a.location.Path = b.TempDir()
	a.location.Status = statusReady
	a.touch()
}

func openBenchApp(b *testing.B, date time.Time, reduceMotion bool) (*app, *vapp.Driver) {
	b.Helper()
	isolateBenchSettings(b)
	old := nowFunc
	nowFunc = func() time.Time { return date }
	b.Cleanup(func() { nowFunc = old })

	a := newApp()
	a.prefs.ReduceMotion = reduceMotion
	a.applyPreferences()
	populateBenchLibrary(b, a, 200, 20)
	driver, err := vapp.NewDriver(ui.Configure(ui.NewPage(a.pageConfig()), config(a)), nil)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(driver.Close)
	if err := driver.Paint(); err != nil {
		b.Fatal(err)
	}
	return a, driver
}

func BenchmarkNewApp(b *testing.B) {
	isolateBenchSettings(b)
	b.ReportAllocs()
	for b.Loop() {
		_ = newApp()
	}
}

func BenchmarkLibraryPaintNYE(b *testing.B) {
	_, driver := openBenchApp(b, time.Date(2027, time.January, 1, 12, 0, 0, 0, time.Local), false)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := driver.Paint(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLibraryAdvance1sNYE(b *testing.B) {
	_, driver := openBenchApp(b, time.Date(2027, time.January, 1, 12, 0, 0, 0, time.Local), false)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := driver.Advance(time.Second); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSettingsAppearancePaint(b *testing.B) {
	a, driver := openBenchApp(b, time.Date(2026, time.December, 29, 12, 0, 0, 0, time.Local), true)
	a.page = PageSettings
	a.settingsTab = settingsAppearance
	if err := driver.Paint(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := driver.Paint(); err != nil {
			b.Fatal(err)
		}
	}
}

func TestParticlesThrottleAndPauseWhenDeactivated(t *testing.T) {
	isolateSettings(t)
	old := nowFunc
	nowFunc = func() time.Time { return time.Date(2027, time.January, 1, 12, 0, 0, 0, time.Local) }
	t.Cleanup(func() { nowFunc = old })

	a := newApp()
	a.prefs.ReduceMotion = false
	a.applyPreferences()

	paints := 0
	pageCfg := a.pageConfig()
	baseView := pageCfg.View
	pageCfg.View = func(c ui.C) {
		paints++
		baseView(c)
	}
	driver, err := vapp.NewDriver(ui.Configure(ui.NewPage(pageCfg), config(a)), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)

	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if driver.Transitioning() {
		t.Fatal("seasonal particles asked for display-cadence frames instead of RequestFrameIn")
	}

	paints = 0
	if err := driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if paints < 20 || paints > 45 {
		t.Fatalf("active NYE particles painted %d times in 1s, want ~30", paints)
	}

	if err := driver.DeactivateWindow(); err != nil {
		t.Fatal(err)
	}
	// Let any already-armed 33 ms particle frame finish once; after that, the
	// deactivated window must stay completely idle.
	if err := driver.Advance(50 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	frozen := a.particleTime
	paints = 0
	if err := driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if paints != 0 {
		t.Fatalf("inactive window painted %d times in 1s, want 0", paints)
	}
	if a.particleTime != frozen {
		t.Fatalf("particleTime moved while inactive: %v -> %v", frozen, a.particleTime)
	}

	if err := driver.ActivateWindow(); err != nil {
		t.Fatal(err)
	}
	paints = 0
	if err := driver.Advance(200 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if paints == 0 {
		t.Fatal("particles did not resume after ActivateWindow")
	}
}

func TestPortraitsDecodeLazily(t *testing.T) {
	if !hasPortrait("1011100") {
		t.Fatal("expected bundled portrait 1011100 in index")
	}
	if hasPortrait("does-not-exist-portrait") {
		t.Fatal("unexpected hit for missing portrait")
	}
	bmp, ok := loadPortrait("1011100")
	if !ok || bmp.Width <= 0 || bmp.Height <= 0 || bmp.ID == 0 || len(bmp.Pix) != bmp.Width*bmp.Height*4 {
		t.Fatalf("bad lazy portrait: ok=%v bmp=%dx%d id=%d len=%d", ok, bmp.Width, bmp.Height, bmp.ID, len(bmp.Pix))
	}
	bmp2, ok := loadPortrait("1011100")
	if !ok || bmp2.ID != bmp.ID {
		t.Fatalf("cached portrait mismatch: ok=%v id=%d want %d", ok, bmp2.ID, bmp.ID)
	}
}

func TestWatcherCatchesPreAttachChangeWithoutPolling(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Added_P.pak"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	changed, err := runWatch(ctx, watchKey{Path: dir, Baseline: ""})
	if err != nil || !changed {
		t.Fatalf("runWatch pre-attach diff: changed=%v err=%v", changed, err)
	}
}

func TestCachedLookupsTrackLibraryAndFolderState(t *testing.T) {
	isolateSettings(t)
	a := newApp()
	child := Folder(int(customFolder) + 1)
	grandchild := Folder(int(customFolder) + 2)
	a.folders = Folders{next: grandchild + 1, nodes: []folderNode{
		{ID: child, Parent: Root, Name: "Heroes 123 1.0 2026-12-01T10-20-30Z Ab12Cd34E"},
		{ID: grandchild, Parent: child, Name: "Psylocke"},
	}}
	a.mods = []Mod{
		{ID: 10, Name: "One", Folder: child, Enabled: true, Conflict: true},
		{ID: 20, Name: "Two", Folder: grandchild, Enabled: false, Conflict: false},
	}
	a.location.Status = statusReady
	a.touch()
	a.refresh()

	if got := a.findMod(20); got == nil || got.Name != "Two" {
		t.Fatalf("findMod(20) = %v, want Two", got)
	}
	if a.findMod(999) != nil {
		t.Fatal("findMod(999) returned non-nil")
	}
	if a.rowOf(10) != 0 || a.rowOf(20) != 1 || a.rowOf(999) != -1 {
		t.Fatalf("unexpected rowOf: 10->%d 20->%d 999->%d", a.rowOf(10), a.rowOf(20), a.rowOf(999))
	}
	if a.conflictCount != 1 {
		t.Fatalf("conflictCount = %d, want 1", a.conflictCount)
	}
	if counts := a.toolbarCounts(); counts != [3]int{2, 1, 1} {
		t.Fatalf("toolbarCounts = %v, want [2 1 1]", counts)
	}
	if got := a.folderDisplayName(child); got != "Heroes" {
		t.Fatalf("folderDisplayName = %q, want Heroes", got)
	}
	if got := a.folderDisplayPath(grandchild); got != "Heroes / Psylocke" {
		t.Fatalf("folderDisplayPath = %q, want Heroes / Psylocke", got)
	}
	if !a.folderExpandable(child) || a.folderExpandable(grandchild) {
		t.Fatalf("folderExpandable: child=%v grandchild=%v", a.folderExpandable(child), a.folderExpandable(grandchild))
	}
	if got := len(a.visibleFolders()); got != 2 {
		t.Fatalf("collapsed visibleFolders = %d, want 2", got)
	}
	a.expanded[child] = true
	if got := len(a.visibleFolders()); got != 3 {
		t.Fatalf("expanded visibleFolders = %d, want 3", got)
	}
}
