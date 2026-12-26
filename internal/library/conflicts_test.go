package library

import (
	"path/filepath"
	"testing"
)

func TestFindConflicts(t *testing.T) {
	entries := []Entry{{Enabled: true}, {Enabled: true}, {Enabled: true}, {Enabled: false}, {Enabled: true}}
	listings := [][]string{
		{"../../../Marvel/Content/Foo.uasset", "Marvel/Content/Foo.uasset", "/chunknames"},
		{"/Game/foo.uasset", "bar.uasset", "private.uasset"},
		{"Marvel/Content/Foo.uasset", "BAR.uasset"},
		{"private.uasset"},
		{"chunknames", "patched_files"},
	}
	for index, paths := range listings {
		entries[index].assetPaths = normalizedPaths(paths)
	}
	findConflicts(entries)
	for index, want := range []int{1, 2, 2, 0, 0} {
		if entries[index].ConflictCount != want {
			t.Fatalf("bundle %d: %+v, want %d shared paths", index, entries[index], want)
		}
	}
}

func TestToggleReusesAssetListings(t *testing.T) {
	snapshot := Snapshot{Entries: []Entry{
		{Name: "Cape", Pak: "Cape.pak", Enabled: true, Files: []string{filepath.Join("mods", "Cape.pak")},
			Revision: `"Cape.pak":4:100;`, PathsComplete: true, assetPaths: []string{"cape.uasset"}},
		{Name: "Other Cape", Enabled: true, PathsComplete: true, assetPaths: []string{"cape.uasset"}},
	}}
	snapshot.ConflictGroups, snapshot.ConflictUnavailable = findConflicts(snapshot.Entries)
	disabled := snapshot.WithEnabled(0, false)
	if len(disabled.ConflictGroups) != 0 || disabled.Entries[1].ConflictCount != 0 {
		t.Fatal("disabling left a stale conflict on the other mod")
	}
	if got := disabled.Entries[0]; got.Enabled || got.Pak != "Cape.pak_crateoff" ||
		got.Files[0] != filepath.Join("mods", got.Pak) || got.Revision != `"Cape.pak_crateoff":4:100;` {
		t.Fatalf("disabled entry has stale file data: %+v", got)
	}
	if !snapshot.Entries[0].Enabled || snapshot.Entries[0].Pak != "Cape.pak" || snapshot.Entries[1].ConflictCount != 1 {
		t.Fatal("updating the toggle mutated the original snapshot")
	}
	enabled := disabled.WithEnabled(0, true)
	if len(enabled.ConflictGroups) != 1 || enabled.Entries[1].ConflictCount != 1 {
		t.Fatal("enabling did not restore the conflict from the inspected paths")
	}
}
