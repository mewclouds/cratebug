package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"cratebug-viva/internal/gamedetect"
	"cratebug-viva/internal/library"
	"cratebug-viva/internal/modtype"
	"cratebug-viva/internal/pakinspect/paktest"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestTagFilterUsesWholeTags(t *testing.T) {
	mods := []Mod{
		{ID: 1, Name: "Moon", Tags: "Favorites, PvE"},
		{ID: 2, Name: "Sun", Tags: "favorite"},
		{ID: 3, Name: "Sky", Tags: " FAVORITES "},
	}
	if got := libraryTags(mods); !slices.Equal(got, []string{"favorite", "Favorites", "PvE"}) {
		t.Fatalf("tags = %v", got)
	}
	if got := visibleMods(mods, &Folders{}, nil, view{Tag: "favorites"}); !slices.Equal(got, []int{0, 2}) {
		t.Fatalf("tagged mod indexes = %v", got)
	}
}

func TestLibrarySwitchAndExplorerActions(t *testing.T) {
	e := newE2E(t)
	root := e.t.TempDir()
	folder := filepath.Join(root, "Skins")
	file := filepath.Join(folder, "Cape.pak")
	e.check(os.Mkdir(folder, 0o700))
	e.check(os.WriteFile(file, []byte("mod"), 0o600))
	e.browse(root)
	e.ready()
	e.click("Actions for Cape")
	e.click("Show in File Explorer")
	awaitWorkspace(t, e.Driver(), func() bool {
		got, ok := e.Driver().LastRevealedPath()
		return ok && got == file
	})
	e.check(e.RightClickLabel("Skins"))
	e.click("Show in File Explorer")
	awaitWorkspace(t, e.Driver(), func() bool {
		got, ok := e.Driver().LastRevealedPath()
		return ok && got == folder
	})
	scan := e.a.loadKey
	e.click("Disable Cape")
	e.wait("Cape")
	e.expect("exists", "Enable Cape", "within", "10000")
	e.check(fileExists(filepath.Join(folder, "Cape.pak_crateoff")))
	if e.a.loadKey != scan || !e.a.location.ready() {
		t.Fatal("the toggle restarted the library scan")
	}
	disk, err := library.Discover(context.Background(), root)
	e.check(err)
	if e.a.watchBaseline != snapshotFingerprint(disk) {
		t.Fatal("the watcher would treat the toggle as an external edit")
	}
}

func fileExists(path string) error {
	_, err := os.Stat(path)
	return err
}

func TestSidebarDropCanRenameBeforeInstall(t *testing.T) {
	e := newE2E(t)
	root := e.browseTemp()
	source := filepath.Join(t.TempDir(), "Cape.pak")
	e.check(os.WriteFile(source, []byte("source"), 0o600))
	accepted, err := e.Drop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: 60, Y: 124, Paths: []string{source}})
	e.check(err)
	if !accepted {
		t.Fatal("sidebar rejected a mod drop")
	}
	e.wait("1 ready")
	e.click("Rename Cape for install")
	e.input("Install name", "Discard this")
	e.check(e.Keys("esc"))
	e.expect("exists", "Rename Cape for install")
	e.click("Rename Cape for install")
	e.input("Install name", "Winter Cape")
	e.check(e.Keys("enter"))
	e.expect("text", "Winter Cape")
	e.apply("Install")
	e.check(fileExists(filepath.Join(root, "Winter Cape.pak")))
	e.check(fileExists(source))
}

func TestInstallReplacementNeedsExplicitSelection(t *testing.T) {
	e := newE2E(t)
	root := t.TempDir()
	destination := filepath.Join(root, "Cape_9999999_P.pak_crateoff")
	source := filepath.Join(t.TempDir(), "Cape.pak")
	e.check(os.WriteFile(destination, []byte("old"), 0o600))
	e.check(os.WriteFile(source, []byte("new"), 0o600))
	e.browse(root)
	e.ready()
	e.pick(source)
	e.wait("Name already in use")
	e.expect("state", "Install", "disabled")
	e.click("Replace installed mod")
	e.expect("text", "1 ready")
	e.apply("Install")
	data, err := os.ReadFile(destination)
	if err != nil || string(data) != "new" {
		t.Fatalf("replacement did not keep the installed priority and enabled state: %v", err)
	}
}

func TestConflictDetailsShowDirectMatchesOnly(t *testing.T) {
	a, driver := open(t)
	loadFixtureLibrary(t, a)
	a.mods[0].Conflict = true
	a.conflictGroups = []conflictGroup{{
		mods: []int{1, 2, 3},
		shared: map[int][]string{
			1: {"shared-with-darkchild.uasset"},
			2: {"shared-with-darkchild.uasset", "shared-with-interface.uasset"},
			3: {"shared-with-interface.uasset"},
		},
	}}
	a.inspectFlagged(1)
	a.drawer = true
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "Conflict details")
	if !shows(driver, "shared-with-darkchild.uasset") || shows(driver, "shared-with-interface.uasset") {
		t.Fatal("conflict details did not distinguish direct and indirect matches")
	}
}

func TestCharacterNamesRefreshAnAlreadyOpenLibrary(t *testing.T) {
	unblock := make(chan struct{})
	previous := fetchCharacterData
	t.Cleanup(func() { fetchCharacterData = previous })
	fetched := time.Now()
	fetchCharacterData = func(ctx context.Context, _ string) (modtype.CharacterTable, error) {
		select {
		case <-ctx.Done():
			return modtype.CharacterTable{}, ctx.Err()
		case <-unblock:
			return modtype.CharacterTable{FetchedAt: fetched}, nil
		}
	}
	a, driver := open(t)
	scans := 0
	a.load = ui.NewEffectKeyed(func(ctx context.Context, _ scanRequest) (scanResult, error) {
		entry := library.Entry{Name: "Cape", Classic: true, Enabled: true}
		snapshot := library.Snapshot{Entries: []library.Entry{entry}}
		scans++
		if scans == 2 {
			snapshot.CharacterFetchedAt = fetched
			snapshot.Entries[0].HeroID, snapshot.Entries[0].HeroName, snapshot.Entries[0].SkinName = "1054", "Phoenix", "Ice Phoenix"
		}
		return libraryViewModel(snapshot), ctx.Err()
	})
	a.scan(t.TempDir(), false)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	awaitWorkspace(t, driver, a.location.ready)
	if shows(driver, "Ice Phoenix") {
		t.Fatal("hero names appeared before the table was ready")
	}
	close(unblock)
	awaitWorkspace(t, driver, func() bool { return shows(driver, "Phoenix · Ice Phoenix") })
}

func TestLauncherLookupWaitsForFolderConfirmation(t *testing.T) {
	e := newE2E(t)
	root := t.TempDir()
	previous := detectModFolder
	t.Cleanup(func() { detectModFolder = previous })
	requests := make(chan gamedetect.Launcher, 1)
	detectModFolder = func(launcher gamedetect.Launcher) (string, error) {
		requests <- launcher
		return root, nil
	}
	e.click("Settings")
	e.click("Game launcher")
	e.click("Epic")
	e.click("Find folder")
	e.wait("Found mod folder")
	if e.a.location.Path != "" || <-requests != gamedetect.Epic {
		t.Fatal("lookup did not wait for confirmation or used the wrong launcher")
	}
	e.click("Use folder")
	e.ready()
	settings, err := loadSettings()
	if err != nil || settings.LibraryLauncher != gamedetect.Epic || settings.LibraryPath == nil || *settings.LibraryPath != root {
		t.Fatalf("launcher and library were not saved: %v", err)
	}
}

func TestLauncherLookupReportsCurrentFolderAsAlreadyInUse(t *testing.T) {
	e := newE2E(t)
	root := t.TempDir()
	e.browse(root)
	e.ready()
	previous := detectModFolder
	t.Cleanup(func() { detectModFolder = previous })
	detectModFolder = func(gamedetect.Launcher) (string, error) { return root, nil }
	e.click("Settings")
	e.click("Find folder")
	e.wait("Folder already in use")
	if shows(e.Driver(), "Use folder") || shows(e.Driver(), "Found mod folder") {
		t.Fatal("the folder already in use was offered as a new library")
	}
	if e.a.location.Path != root {
		t.Fatalf("library changed to %q, want %q", e.a.location.Path, root)
	}
}

func TestBatchReportsCompletedFailedAndSkippedMods(t *testing.T) {
	e := newE2E(t)
	root := t.TempDir()
	e.check(os.Mkdir(filepath.Join(root, "Other"), 0o700))
	for _, file := range []string{"Cape.pak", "Gloves.pak", "Mask.pak", "Other/Cape.pak"} {
		paktest.WritePak(t, filepath.Join(root, file), []string{"Marvel/Content/WwiseAudio/Media/" + filepath.Base(file) + ".bnk"}, false)
	}
	e.browse(root)
	e.ready()
	var ids []int
	var target Folder
	for _, item := range e.a.mods {
		if item.Folder == Root {
			ids = append(ids, item.ID)
		} else {
			target = item.Folder
		}
	}
	e.a.openOperation(operationRequest{Kind: requestBatch, Batch: batchMoveTo, IDs: ids, Folder: target})
	e.check(e.Driver().Paint())
	e.expect("exists", "Apply to 2 mods")
	e.check(os.WriteFile(filepath.Join(root, "Gloves.pak"), []byte("changed since review"), 0o600))
	e.click("Apply to 2 mods")
	e.wait("1 completed · 1 failed · 1 skipped")
	e.check(fileExists(filepath.Join(root, "Other", "Mask.pak")))
	e.check(fileExists(filepath.Join(root, "Gloves.pak")))
	e.check(fileExists(filepath.Join(root, "Cape.pak")))
}
