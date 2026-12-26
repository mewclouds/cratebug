package workspace

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cratebug-viva/internal/gamerun"
	"cratebug-viva/internal/library"
	"cratebug-viva/internal/modtype"
)

func TestMain(m *testing.M) {
	gamerun.Running = func() (bool, error) { return false, nil }
	RecycleBin = nil
	os.Exit(m.Run())
}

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

func TestToggleAndTagKeepPriorityZeroFilenames(t *testing.T) {
	w, root, _ := openWorkspace(t)
	ctx := context.Background()
	writeTestFile(t, filepath.Join(root, "Plain.pak"), "plain")
	writeTestFile(t, filepath.Join(root, "!Marked.pak"), "marked")
	for _, file := range []string{"Plain", "!Marked"} {
		var before library.Entry
		for _, entry := range scanNames(t, root).Entries {
			if entry.Name == file {
				before = entry
			}
		}
		name, priority := NamePriority(file)
		change := Change{Before: before, Name: name, Priority: priority, Enabled: true, Tags: "Favorite"}
		if err := w.Apply(ctx, []Change{change}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(root, file+".pak")); err != nil {
			t.Fatal(err)
		}
		for _, entry := range scanNames(t, root).Entries {
			if entry.Name == file {
				change.Before = entry
			}
		}
		change.Enabled = false
		if err := w.Apply(ctx, []Change{change}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(root, file+".pak_crateoff")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCopyMoveRetainsFileRevision(t *testing.T) {
	w, root, _ := openWorkspace(t)
	const from, to = "Cape.pak", "Cape.pak_crateoff"
	source := filepath.Join(root, from)
	writeTestFile(t, source, "cape")
	if err := os.Chtimes(source, time.Time{}, time.Unix(1720000000, 0)); err != nil {
		t.Fatal(err)
	}
	before := scanNames(t, root)
	info, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.copyMove(move{from, to}, info); err != nil {
		t.Fatal(err)
	}
	after := scanNames(t, root)
	if len(after.Entries) != 1 || after.Entries[0].Revision != before.WithEnabled(0, false).Entries[0].Revision {
		t.Fatal("the copy changed the revision beyond the planned rename")
	}
}

func TestInstallBatchRollsBackAllDestinations(t *testing.T) {
	w, root, _ := openWorkspace(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := os.Mkdir(filepath.Join(root, "Other"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Same name.pak")
	writeTestFile(t, path, "mod")
	bundles, err := PrepareInstall(ctx, []string{path})
	if err != nil {
		t.Fatal(err)
	}
	groups := []InstallGroup{{Bundles: bundles}, {Folder: "Other", Bundles: bundles}}
	first := filepath.Join(root, filepath.Base(path))
	second := filepath.Join(root, "Other", filepath.Base(path))
	if err := w.InstallBatch(cancelAfterPublish{ctx, first, cancel}, groups); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation during publish, got %v", err)
	}
	for _, target := range []string{first, second, filepath.Join(root, privateDir)} {
		if _, err := os.Stat(target); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("rollback left %s: %v", target, err)
		}
	}
	if err := w.InstallBatch(context.Background(), groups); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{first, second} {
		data, err := os.ReadFile(target)
		if err != nil || string(data) != "mod" {
			t.Fatalf("wrong installed content in %s: %q, %v", target, data, err)
		}
	}
}

func TestReplaceInstallKeepsOldBundleOnRollback(t *testing.T) {
	w, root, _ := openWorkspace(t)
	folder := filepath.Join(root, "Other")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	oldPak := filepath.Join(root, "Example_9999999_P.pak_crateoff")
	oldToc := filepath.Join(root, "Example_9999999_P.utoc")
	oldCas := filepath.Join(root, "Example_9999999_P.ucas")
	for _, path := range []string{oldPak, oldToc, oldCas} {
		writeTestFile(t, path, "old")
	}
	previous := scanNames(t, root).Entries[0]
	source := filepath.Join(t.TempDir(), "Example.pak")
	writeTestFile(t, source, "new")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bundles, err := PrepareInstall(ctx, []string{source})
	if err != nil {
		t.Fatal(err)
	}
	groups := []InstallGroup{
		{Bundles: []Bundle{bundles[0].Replacing(previous)}},
		{Folder: "Other", Bundles: bundles},
	}
	if err := w.InstallBatch(cancelAfterPublish{ctx, filepath.Join(folder, "Example.pak"), cancel}, groups); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	for _, path := range []string{oldPak, oldToc, oldCas} {
		if data, err := os.ReadFile(path); err != nil || string(data) != "old" {
			t.Fatalf("rollback lost %s: %v", path, err)
		}
	}
	if err := w.InstallBatch(context.Background(), groups); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(oldPak); err != nil || string(data) != "new" {
		t.Fatalf("replacement failed to retain the disabled filename: %v", err)
	}
	for _, path := range []string{oldToc, oldCas} {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("replacement left an old sidecar: %s: %v", path, err)
		}
	}
	if data, err := os.ReadFile(source); err != nil || string(data) != "new" {
		t.Fatalf("replacement changed install source: %v", err)
	}
}

func TestRecycleBinReceivesOnlyReviewedItems(t *testing.T) {
	w, root, config := openWorkspace(t)
	ctx := context.Background()
	previous := RecycleBin
	t.Cleanup(func() { RecycleBin = previous })
	destination := t.TempDir()
	var sent []string
	RecycleBin = func(paths []string) error {
		sent = append(sent, paths...)
		for _, path := range paths {
			if err := os.Rename(path, filepath.Join(destination, filepath.Base(path))); err != nil {
				return err
			}
		}
		return nil
	}
	keep := filepath.Join(root, "Keep.pak")
	remove := filepath.Join(root, "Mod.pak")
	folder := filepath.Join(root, "Folder")
	writeTestFile(t, keep, "keep")
	writeTestFile(t, remove, "remove")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(folder, "notes.txt"), "notes")
	entry := scanNames(t, root).Entries[1]
	if err := w.Apply(ctx, []Change{{Before: entry, Name: entry.Name, Delete: true}}); err != nil {
		t.Fatal(err)
	}
	if err := w.ChangeFolder(ctx, FolderChange{From: "Folder", Delete: true}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sent, []string{remove, folder}) {
		t.Fatalf("recycle targets = %v", sent)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(config, recoveryDir)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("recycle path created a private backup: %v", err)
	}
}

type cancelAfterPublish struct {
	context.Context
	target string
	cancel context.CancelFunc
}

func (c cancelAfterPublish) Err() error {
	if _, err := os.Stat(c.target); err == nil {
		c.cancel()
	}
	return c.Context.Err()
}

func TestWorkspaceRejectsWritesWhenGameCheckFails(t *testing.T) {
	w, root, config := openWorkspace(t)
	ctx := context.Background()
	writeTestFile(t, filepath.Join(root, "Installed.pak"), "installed")
	entry := scanNames(t, root).Entries[0]
	source := filepath.Join(t.TempDir(), "New.pak")
	writeTestFile(t, source, "new")
	bundles, err := PrepareInstall(ctx, []string{source})
	if err != nil {
		t.Fatal(err)
	}
	previous := gamerun.Running
	t.Cleanup(func() { gamerun.Running = previous })
	unavailable := errors.New("process snapshot failed")
	gamerun.Running = func() (bool, error) { return false, unavailable }
	for _, err := range []error{
		w.Install(ctx, "", bundles),
		w.ChangeFolder(ctx, FolderChange{Name: "Blocked"}),
		w.Apply(ctx, []Change{{Before: entry, Name: entry.Name, Tags: "Blocked"}}),
	} {
		if !errors.Is(err, unavailable) {
			t.Fatalf("expected game-check error, got %v", err)
		}
	}
	for _, path := range []string{filepath.Join(root, "New.pak"), filepath.Join(root, "Blocked"), filepath.Join(config, tagsFile)} {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("unexpected write to %s: %v", path, err)
		}
	}
	gamerun.Running = func() (bool, error) { return true, nil }
	if err := w.Install(ctx, "", bundles); err == nil || !strings.Contains(err.Error(), "Close Marvel Rivals") {
		t.Fatalf("expected running game to block install, got %v", err)
	}
	// A game starting during extraction must still block publication.
	checks := 0
	gamerun.Running = func() (bool, error) {
		checks++
		return checks > 1, nil
	}
	if err := w.Install(ctx, "", bundles); err == nil || !strings.Contains(err.Error(), "Close Marvel Rivals") {
		t.Fatalf("expected a game started during staging to block install, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "New.pak")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("published despite the last check: %v", err)
	}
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

func writeTarGz(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	for name, content := range entries {
		header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareAndInstallTarGzArchive(t *testing.T) {
	w, root, _ := openWorkspace(t)
	ctx := context.Background()
	archive := filepath.Join(t.TempDir(), "mod.tar.gz")
	writeTarGz(t, archive, map[string]string{
		"skin/Example_9999999_P.pak":  "pak",
		"skin/Example_9999999_P.utoc": "utoc",
		"skin/Example_9999999_P.ucas": "ucas",
		"skin/readme.txt":             "ignored",
	})
	prepared, err := PrepareInstall(ctx, []string{archive})
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared) != 1 || prepared[0].Incomplete || len(prepared[0].Files) != 3 {
		t.Fatalf("incorrect tar bundle: %+v", prepared)
	}
	if err := w.Install(ctx, "", prepared); err != nil {
		t.Fatal(err)
	}
	snapshot := scanNames(t, root)
	if len(snapshot.Entries) != 1 || snapshot.Entries[0].Name != "Example_9999999_P" {
		t.Fatalf("tar bundle was not installed: %+v", snapshot.Entries)
	}
}

func TestPrepareInstallRejectsUnsafeTarEntry(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "evil.tar.gz")
	writeTarGz(t, archive, map[string]string{"../evil_9999999_P.pak": "x"})
	if _, err := PrepareInstall(context.Background(), []string{archive}); err == nil {
		t.Fatal("unsafe tar entry was accepted")
	}
}
