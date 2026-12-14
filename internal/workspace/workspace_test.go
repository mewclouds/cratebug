package workspace

import (
	"archive/zip"
	"context"
	"cratebug-viva/internal/modtype"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cratebug-viva/internal/library"
)

func writeTestFile(t *testing.T, name, data string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func openWorkspace(t *testing.T) (*Workspace, string, string) {
	t.Helper()
	libraryDir, config := t.TempDir(), t.TempDir()
	w, err := OpenLibrary(libraryDir, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	return w, libraryDir, config
}

func scanNames(t *testing.T, root string) library.Snapshot {
	t.Helper()
	snapshot, err := library.Discover(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestInstallAndOrganizeCopies(t *testing.T) {
	w, root, config := openWorkspace(t)
	ctx := context.Background()
	source := t.TempDir()
	var paths []string
	for _, extension := range []string{".pak", ".utoc", ".ucas"} {
		file := filepath.Join(source, "Example_9999999_P"+extension)
		writeTestFile(t, file, extension)
		paths = append(paths, file)
	}
	prepared, err := PrepareInstall(ctx, paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared) != 1 || prepared[0].Incomplete {
		t.Fatalf("incorrect install bundle: %+v", prepared)
	}
	if err := w.Install(ctx, "", prepared); err != nil {
		t.Fatal(err)
	}
	if err := w.Install(ctx, "", prepared); err == nil {
		t.Fatal("existing bundle was replaced")
	}
	if err := w.ChangeFolder(ctx, FolderChange{Name: "Skins"}); err != nil {
		t.Fatal(err)
	}
	snapshot := scanNames(t, root)
	if len(snapshot.Entries) != 1 || len(snapshot.Folders) != 1 {
		t.Fatalf("unexpected files: %+v", snapshot)
	}
	original := snapshot.Entries[0]
	change := Change{Before: original, Name: "Renamed", Folder: "Skins", Priority: 2, Tags: "Favorites"}
	if err := w.Apply(ctx, []Change{change}); err != nil {
		t.Fatal(err)
	}
	if err := w.Apply(ctx, []Change{change}); err == nil {
		t.Fatal("stale review was accepted")
	}
	updated := scanNames(t, root).Entries[0]
	if updated.Name != "Renamed_99999999_P" || updated.Folder != "Skins" || updated.Pak != updated.Name+".pak_crateoff" || updated.Incomplete || updated.Enabled || len(updated.Files) != 3 {
		t.Fatalf("bundle was not moved together: %+v", updated)
	}
	if err := w.ChangeFolder(ctx, FolderChange{From: "Skins", Name: "Favorites"}); err != nil {
		t.Fatal(err)
	}
	updated = scanNames(t, root).Entries[0]
	tags, err := w.Tags()
	if err != nil {
		t.Fatal(err)
	}
	if tags[EntryKey("Favorites", updated.Name)] != "Favorites" || len(tags) != 1 {
		t.Fatalf("tags did not follow the mod: %v", tags)
	}
	change = Change{Before: updated, Name: "Renamed", Folder: "Favorites", Priority: 2, Enabled: true, Tags: "Favorites"}
	if err := w.Apply(ctx, []Change{change}); err != nil {
		t.Fatal(err)
	}
	change.Before = scanNames(t, root).Entries[0]
	if !change.Before.Enabled {
		t.Fatal("bundle was not enabled")
	}
	change.Delete = true
	if err := w.Apply(ctx, []Change{change}); err != nil {
		t.Fatal(err)
	}
	if len(scanNames(t, root).Entries) != 0 {
		t.Fatal("removed bundle still appears")
	}
	recovery, err := filepath.Glob(filepath.Join(config, "recovered", "removed-*", "Favorites", "*"))
	if err != nil || len(recovery) != 3 {
		t.Fatalf("bundle not recoverable: %v, %v", recovery, err)
	}
	for _, from := range paths {
		data, err := os.ReadFile(from)
		if err != nil || string(data) != filepath.Ext(from) {
			t.Fatalf("source changed: %s: %v", from, err)
		}
	}
}

func TestInstallZIPReviewRejectsUnsafePathsAndSourceChanges(t *testing.T) {
	w, root, _ := openWorkspace(t)
	ctx := context.Background()
	source := filepath.Join(t.TempDir(), "source.zip")
	createZIP := func(names ...string) {
		t.Helper()
		file, err := os.Create(source)
		if err != nil {
			t.Fatal(err)
		}
		writer := zip.NewWriter(file)
		for _, name := range names {
			entry, err := writer.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := entry.Write([]byte(name)); err != nil {
				t.Fatal(err)
			}
		}
		if err := errors.Join(writer.Close(), file.Close()); err != nil {
			t.Fatal(err)
		}
	}
	createZIP("../Escape.pak")
	if _, err := PrepareInstall(ctx, []string{source}); err == nil {
		t.Fatal("unsafe archive was accepted")
	}
	createZIP("sub/Mod.pak", "sub/Partial.utoc")
	bundles, err := PrepareInstall(ctx, []string{source})
	if err != nil {
		t.Fatal(err)
	}
	if len(bundles) != 2 || !bundles[1].Incomplete {
		t.Fatalf("incomplete bundle not marked: %+v", bundles)
	}
	if err := w.Install(ctx, "", bundles[:1]); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "Mod.pak"))
	if err != nil || string(data) != "sub/Mod.pak" {
		t.Fatalf("wrong installed content: %q (%v)", data, err)
	}
	createZIP("Changed.pak")
	if err := w.ChangeFolder(ctx, FolderChange{Name: "Other"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Install(ctx, "Other", bundles[:1]); err == nil || !strings.Contains(err.Error(), "source changed") {
		t.Fatalf("changed ZIP: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "Other", "Mod.pak")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stale install created a file: %v", err)
	}
}

func TestUserLibraryKeepsStorageOutside(t *testing.T) {
	libraryDir, config := t.TempDir(), t.TempDir()
	for _, extension := range []string{".pak", ".utoc", ".ucas"} {
		writeTestFile(t, filepath.Join(libraryDir, "Hero_9999999_P"+extension), extension)
	}
	w, err := OpenLibrary(libraryDir, config)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	ctx := context.Background()
	entry := scanNames(t, libraryDir).Entries[0]
	if err := w.Apply(ctx, []Change{{Before: entry, Name: "Renamed", Priority: 2, Tags: "Favorite"}}); err != nil {
		t.Fatal(err)
	}
	updated := scanNames(t, libraryDir).Entries[0]
	tags, err := w.Tags()
	if err != nil || tags[EntryKey("", updated.Name)] != "Favorite" {
		t.Fatalf("tags = %v, %v", tags, err)
	}
	if _, err := os.Stat(filepath.Join(libraryDir, privateDir)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Cratebug storage was written inside the library: %v", err)
	}
	if _, err := os.Stat(filepath.Join(config, "tags.json")); err != nil {
		t.Fatal("tags were not kept in the config directory")
	}
	if err := w.ChangeFolder(ctx, FolderChange{Name: "Sub"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Apply(ctx, []Change{{Before: updated, Name: updated.Name, Priority: 2, Enabled: updated.Enabled, Folder: "Sub"}}); err != nil {
		t.Fatal(err)
	}
	moved := scanNames(t, libraryDir).Entries[0]
	if moved.Folder != "Sub" {
		t.Fatalf("bundle was not moved: %+v", moved)
	}
	if err := w.ChangeFolder(ctx, FolderChange{From: "Sub", Delete: true}); err != nil {
		t.Fatal(err)
	}
	if len(scanNames(t, libraryDir).Entries) != 0 {
		t.Fatal("removed folder still has bundles")
	}
	recovered, err := filepath.Glob(filepath.Join(config, "recovered", "removed-folder-*", "Sub", "*"))
	if err != nil || len(recovered) != 3 {
		t.Fatalf("folder files were not recoverable: %v, %v", recovered, err)
	}
}

func TestWorkspaceRejectsEscapesAndRollsBack(t *testing.T) {
	w, root, _ := openWorkspace(t)
	ctx := context.Background()
	writeTestFile(t, filepath.Join(root, "One.pak"), "original")
	entry := scanNames(t, root).Entries[0]
	if err := w.Apply(ctx, []Change{{Before: entry, Name: "One", Folder: ".."}}); err == nil {
		t.Fatal("root escape was accepted")
	}
	if err := w.ChangeFolder(ctx, FolderChange{From: ".", Delete: true}); err == nil {
		t.Fatal("removing the root was accepted")
	}
	failure := errors.New("metadata unavailable")
	if err := w.applyMoves(ctx, []move{{"One.pak", "Two.pak"}}, func() error { return failure }); !errors.Is(err, failure) {
		t.Fatalf("failure not returned: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "One.pak")); err != nil || string(data) != "original" {
		t.Fatalf("rollback failed: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(root, "Two.pak")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("rollback left destination: %v", err)
	}
}

func TestFolderChangeRejectsCyclesAndCollisions(t *testing.T) {
	w, root, _ := openWorkspace(t)
	ctx := context.Background()
	if err := w.ChangeFolder(ctx, FolderChange{Name: "A"}); err != nil {
		t.Fatal(err)
	}
	if err := w.ChangeFolder(ctx, FolderChange{Parent: "A", Name: "B"}); err != nil {
		t.Fatal(err)
	}
	if err := w.ChangeFolder(ctx, FolderChange{From: "A", Parent: filepath.Join("A", "B"), Name: "A"}); err == nil {
		t.Fatal("a folder was moved into its own child")
	}
	if err := w.ChangeFolder(ctx, FolderChange{Name: "C"}); err != nil {
		t.Fatal(err)
	}
	if err := w.ChangeFolder(ctx, FolderChange{From: "C", Name: "A"}); err == nil {
		t.Fatal("a folder was renamed over a sibling")
	}
	if _, err := os.Stat(filepath.Join(root, "A", "B")); err != nil {
		t.Fatalf("folder tree changed after rejected moves: %v", err)
	}
}

func TestCorruptTagsAreQuarantinedAndRecovered(t *testing.T) {
	w, _, config := openWorkspace(t)
	primary := filepath.Join(config, tagsFile)
	if err := os.WriteFile(primary, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(primary+".bak", []byte(`{"a":"b"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tags, err := w.readTags()
	if err != nil || tags["a"] != "b" {
		t.Fatalf("backup recovery: %v, %v", tags, err)
	}
	if data, _ := os.ReadFile(primary + ".corrupt"); string(data) != "{broken" {
		t.Fatalf("corrupt tags were not quarantined: %s", data)
	}
	if data, _ := os.ReadFile(primary); string(data) != `{"a":"b"}` {
		t.Fatalf("primary was not healed from backup: %s", data)
	}
	if err := os.WriteFile(primary, []byte("{broken again"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(primary + ".bak"); err != nil {
		t.Fatal(err)
	}
	tags, err = w.readTags()
	if err != nil || len(tags) != 0 {
		t.Fatalf("fresh fallback: %v, %v", tags, err)
	}
}

func TestInspectBundlesEnrichesIdentity(t *testing.T) {
	executable, fixtures := os.Getenv("PAKVALS_EXE"), os.Getenv("PAKVALS_FIXTURES")
	if executable == "" || fixtures == "" {
		t.Skip("set PAKVALS_EXE and PAKVALS_FIXTURES")
	}
	cache := filepath.Join(t.TempDir(), "character-ids.json")
	table := modtype.CharacterTable{
		FetchedAt:      time.Now(),
		CharacterNames: map[string]string{"1054": "Phoenix"},
		Skins:          map[string]modtype.SkinReference{"1054301": {CharacterID: "1054", SkinName: "Ice Phoenix"}},
	}
	data, err := json.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache, data, 0o600); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(fixtures, "01-complete")
	var loose []string
	entries, err := os.ReadDir(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		switch filepath.Ext(entry.Name()) {
		case ".pak", ".utoc", ".ucas":
			loose = append(loose, filepath.Join(source, entry.Name()))
		}
	}
	ctx := context.Background()
	bundles, err := PrepareInstall(ctx, loose)
	if err != nil {
		t.Fatal(err)
	}
	if err := InspectBundles(ctx, bundles, cache); err != nil {
		t.Fatal(err)
	}
	if len(bundles) != 1 || bundles[0].Category != "Mesh" || bundles[0].Hero != "1054" || bundles[0].Portrait != "1054301" || bundles[0].SkinName != "Ice Phoenix" {
		t.Fatalf("loose identity: %+v", bundles)
	}
	zipPath := filepath.Join(t.TempDir(), "mod.zip")
	archive, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(archive)
	for _, file := range loose {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		member, err := writer.Create(filepath.Base(file))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := member.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(writer.Close(), archive.Close()); err != nil {
		t.Fatal(err)
	}
	bundles, err = PrepareInstall(ctx, []string{zipPath})
	if err != nil {
		t.Fatal(err)
	}
	if err := InspectBundles(ctx, bundles, cache); err != nil {
		t.Fatal(err)
	}
	if len(bundles) != 1 || bundles[0].Portrait != "1054301" || bundles[0].Category != "Mesh" {
		t.Fatalf("zip identity: %+v", bundles)
	}
}
