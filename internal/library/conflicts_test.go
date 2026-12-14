package library

import "testing"

func TestFindConflicts(t *testing.T) {
	entries := []Entry{{Enabled: true}, {Enabled: true}, {Enabled: true}, {Enabled: false}, {Enabled: true}}
	listings := [][]string{
		{"../../../Marvel/Content/Foo.uasset", "Marvel/Content/Foo.uasset", "/chunknames"},
		{"/Game/foo.uasset", "bar.uasset", "private.uasset"},
		{"Marvel/Content/Foo.uasset", "BAR.uasset"},
		{"private.uasset"},
		{"chunknames", "patched_files"},
	}
	findConflicts(entries, listings)
	for index, want := range []int{1, 2, 2, 0, 0} {
		if entries[index].ConflictCount != want {
			t.Fatalf("bundle %d: %+v, want %d shared paths", index, entries[index], want)
		}
	}
}
