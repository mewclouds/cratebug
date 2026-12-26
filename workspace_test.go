package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cratebug-viva/internal/workspace"

	vapp "github.com/vivaui/viva/app"
)

func TestWorkspaceTaskLeavesEarlierDestinationUntouchedOnCollision(t *testing.T) {
	isolateSettings(t)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "Other"), 0o700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "Example.pak")
	if err := os.WriteFile(source, []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	bundles, err := workspace.PrepareInstall(ctx, []string{source})
	if err != nil {
		t.Fatal(err)
	}
	collision := filepath.Join(root, "Other", "Example.pak")
	if err := os.WriteFile(collision, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = runWorkspaceTask(ctx, &workspaceTask{library: root, installGroups: []workspace.InstallGroup{
		{Bundles: bundles}, {Folder: "Other", Bundles: bundles},
	}})
	if err == nil {
		t.Fatal("install accepted a collision")
	}
	if _, err := os.Stat(filepath.Join(root, "Example.pak")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("install left a file in the first destination: %v", err)
	}
	if data, err := os.ReadFile(collision); err != nil || string(data) != "existing" {
		t.Fatalf("install changed the existing file: %v", err)
	}
}

func TestFolderHeadingCreatesInsideSelectedFolder(t *testing.T) {
	e := newE2E(t)
	root := e.t.TempDir()
	parent := filepath.Join(root, "Parent")
	e.check(os.Mkdir(parent, 0o700))
	e.browse(root)
	e.ready()
	e.click("Parent")
	e.click("New folder")
	e.expect("text", "Create in Parent")
	e.input("Folder name", "Child")
	e.click("Apply")
	e.ready()
	e.expect("exists", "Child")
	info, err := os.Stat(filepath.Join(parent, "Child"))
	if err != nil || !info.IsDir() {
		t.Fatalf("expected Child inside Parent: %v", err)
	}
}

func TestWorkspaceWithPakvals(t *testing.T) {
	fixtures := os.Getenv("PAKVALS_FIXTURES")
	if fixtures == "" || os.Getenv("PAKVALS_EXE") == "" {
		t.Skip("set PAKVALS_EXE and PAKVALS_FIXTURES")
	}
	a, driver := open(t)
	a.scan(t.TempDir(), false)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	awaitWorkspace(t, driver, func() bool { return a.location.ready() })

	source := filepath.Join(fixtures, "01-complete")
	entries, err := os.ReadDir(source)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, entry := range entries {
		switch filepath.Ext(entry.Name()) {
		case ".pak", ".utoc", ".ucas":
			paths = append(paths, filepath.Join(source, entry.Name()))
		}
	}
	if len(paths) != 3 {
		t.Fatalf("unexpected sources: %v", paths)
	}
	install := func() {
		if err := driver.QueueOpenFiles(paths, nil); err != nil {
			t.Fatal(err)
		}
		click(t, driver, "Install mods…")
		awaitWorkspace(t, driver, func() bool { return shows(driver, "1 ready") })
		click(t, driver, "Install")
		awaitWorkspace(t, driver, func() bool { return shows(driver, "Changes applied") && a.location.ready() })
		click(t, driver, "Done")
	}
	install()
	if len(a.mods) != 1 || !a.mods[0].Enabled || a.mods[0].Category != "Mesh" {
		t.Fatalf("unexpected installed mods: %+v", a.mods)
	}

	name := a.mods[0].Name
	click(t, driver, "New folder")
	click(t, driver, "Folder name")
	if err := driver.Type("Comparison"); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "Apply")
	awaitWorkspace(t, driver, func() bool {
		return a.location.ready() && a.workTask == nil && a.folderEdit == nil && len(a.folders.nodes) == 1
	})
	click(t, driver, "Comparison")
	install()
	if len(a.mods) != 2 || !a.mods[0].Conflict || !a.mods[1].Conflict {
		t.Fatalf("enabled copies were not flagged: %+v", a.mods)
	}
	click(t, driver, "Conflicts")
	if !shows(driver, "2 mods in 1 conflict group") {
		t.Fatal("conflict count was not shown")
	}
	click(t, driver, "Library root")
	click(t, driver, "Actions for "+name)
	click(t, driver, "Disable mod…")
	awaitWorkspace(t, driver, func() bool { return shows(driver, "1 ready") })
	click(t, driver, "Apply changes")
	awaitWorkspace(t, driver, func() bool { return shows(driver, "Changes applied") && a.location.ready() })
	click(t, driver, "Done")
	if len(a.mods) != 2 || a.mods[0].Enabled || a.mods[0].Conflict || a.mods[1].Conflict {
		t.Fatalf("disabling did not clear the overlap after rescan: %+v", a.mods)
	}
	if extension := filepath.Ext(a.entries[a.mods[0].ID].Pak); extension != ".pak_crateoff" {
		t.Fatalf("disabled PAK has extension %s", extension)
	}
	click(t, driver, "Library root")
	click(t, driver, "Actions for "+name)
	click(t, driver, "Delete mod…")
	click(t, driver, "I reviewed this mod for deletion.")
	advance(t, driver, 3100*time.Millisecond)
	click(t, driver, "Delete")
	awaitWorkspace(t, driver, func() bool { return shows(driver, "Changes applied") && a.location.ready() })
	click(t, driver, "Done")
	if len(a.mods) != 1 || a.mods[0].Folder == Root {
		t.Fatalf("wrong bundle removed: %+v", a.mods)
	}
	settingsPathForTest, pathErr := settingsPath()
	if pathErr != nil {
		t.Fatal(pathErr)
	}
	recovered, err := filepath.Glob(filepath.Join(filepath.Dir(settingsPathForTest), "recovered", "removed-*", "*.pak_crateoff"))
	if err != nil || len(recovered) != 1 {
		t.Fatalf("missing recoverable copy: %v, %v", recovered, err)
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("source bundle was changed: %v", err)
		}
	}
}

func awaitWorkspace(t *testing.T, driver *vapp.Driver, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !ready() && time.Now().Before(deadline) {
		if err := driver.Advance(20 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !ready() {
		t.Fatalf("workspace did not reach the expected state; labels: %v", driver.Snapshot().Labels)
	}
}
