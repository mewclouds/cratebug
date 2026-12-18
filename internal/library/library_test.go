package library

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cratebug-viva/internal/modtype"
	"cratebug-viva/internal/pakbridge"
)

func TestApplyInspection(t *testing.T) {
	root := t.TempDir()
	pak := filepath.Join(root, "skin.pak")
	utoc := filepath.Join(root, "skin.utoc")
	ucas := filepath.Join(root, "skin.ucas")
	snapshot := Snapshot{Entries: []Entry{{Name: "skin", Files: []string{pak, utoc, ucas}, Category: "Uncategorized"}}}
	report := pakbridge.Report{Bundles: []pakbridge.Bundle{{Format: pakbridge.FormatIoStore, Status: pakbridge.StatusInspected, Category: "Mesh", Primary: "skin.pak", Enabled: true,
		Files:    pakbridge.BundleFiles{Pak: []string{pak}, Utoc: []string{utoc}, Ucas: []string{ucas}},
		PakPaths: []string{}, IoStorePaths: []string{`Marvel\Content\Marvel\Characters\1054\1054301\Meshes\SK_1054.uasset`}}}, RejectedFiles: []pakbridge.Issue{}}
	result, err := applyInspection(snapshot, report, testCharacters())
	if err != nil {
		t.Fatal(err)
	}
	if item := result.Entries[0]; item.Category != "Mesh" || item.Classic || item.Issue != "" || item.HeroName != "Phoenix" || item.SkinName != "Ice Phoenix" {
		t.Fatalf("classification: %+v", result.Entries[0])
	}

	report.Bundles[0].Status = pakbridge.StatusError
	report.Bundles[0].Category = "Unknown"
	report.Bundles[0].Issues = []pakbridge.Issue{{Message: "Failed to read UTOC"}}
	report.Bundles[0].IoStorePaths = nil
	result, err = applyInspection(Snapshot{Entries: []Entry{{Name: "skin", Files: []string{pak, utoc, ucas}, Category: "Uncategorized"}}}, report, testCharacters())
	if err != nil {
		t.Fatal(err)
	}
	if result.Entries[0].Category != "Uncategorized" || !strings.Contains(result.Entries[0].Issue, "Failed to read UTOC") {
		t.Fatalf("failure: %+v", result.Entries[0])
	}

	report.Bundles[0].Files.Ucas = nil
	degraded, err := applyInspection(snapshot, report, testCharacters())
	if err != nil {
		t.Fatalf("partial worker result failed the scan: %v", err)
	}
	if !strings.Contains(degraded.Entries[0].Issue, "Failed to read UTOC") {
		t.Fatalf("partial worker result was not reported on the entry: %+v", degraded.Entries[0])
	}

	// Only IoStore container encryption counts. A routinely encrypted
	// companion pak index must not flag the bundle (the old UAssetTool
	// check looked at the utoc container flag alone), and classic paks
	// never count.
	falseValue, trueValue := false, true
	for _, tc := range []struct {
		name     string
		format   pakbridge.Format
		ioStore  *bool
		pakIndex *bool
		want     bool
	}{
		{"pak index only does not count", pakbridge.FormatIoStore, &falseValue, &trueValue, false},
		{"io store container counts", pakbridge.FormatIoStore, &trueValue, &trueValue, true},
		{"classic pak never counts", pakbridge.FormatPak, nil, &trueValue, false},
	} {
		report.Bundles[0].Format = tc.format
		report.Bundles[0].Status = pakbridge.StatusInspected
		report.Bundles[0].Category = "Mesh"
		report.Bundles[0].Issues = nil
		report.Bundles[0].Files.Ucas = []string{ucas}
		report.Bundles[0].IoStorePaths = []string{`Marvel\Content\Marvel\Characters\1054\1054301\Meshes\SK_1054.uasset`}
		report.Bundles[0].IoStoreEncrypted = tc.ioStore
		report.Bundles[0].PakIndexEncrypted = tc.pakIndex
		result, err := applyInspection(Snapshot{Entries: []Entry{{Name: "skin", Files: []string{pak, utoc, ucas}, Category: "Uncategorized"}}}, report, testCharacters())
		if err != nil {
			t.Fatal(err)
		}
		if got := result.Entries[0].Encrypted; got != tc.want {
			t.Errorf("%s: Encrypted = %t, want %t", tc.name, got, tc.want)
		}
	}
}

func testCharacters() modtype.CharacterTable {
	return modtype.CharacterTable{
		FetchedAt:      time.Now(),
		CharacterNames: map[string]string{"1054": "Phoenix"},
		Skins:          map[string]modtype.SkinReference{"1054301": {CharacterID: "1054", SkinName: "Ice Phoenix"}},
	}
}

func TestScanRealPakvalsFixtures(t *testing.T) {
	fixtures := os.Getenv("PAKVALS_FIXTURES")
	if fixtures == "" || os.Getenv("PAKVALS_EXE") == "" {
		t.Skip("set PAKVALS_EXE and PAKVALS_FIXTURES")
	}
	cache := filepath.Join(t.TempDir(), "character-ids.json")
	data, err := json.Marshal(testCharacters())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache, data, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		folder, category, hero, skin string
		incomplete                   bool
	}{
		{"01-complete", "Mesh", "Phoenix", "Ice Phoenix", false},
		{"02-missing-ucas", "Uncategorized", "", "", true},
		{"09-classic", "Audio", "", "", false},
	} {
		t.Run(tc.folder, func(t *testing.T) {
			snapshot, err := Scan(context.Background(), filepath.Join(fixtures, tc.folder), cache)
			if err != nil {
				t.Fatal(err)
			}
			if len(snapshot.Entries) != 1 {
				t.Fatalf("got %d entries", len(snapshot.Entries))
			}
			item := snapshot.Entries[0]
			if item.Category != tc.category || item.Incomplete != tc.incomplete || item.HeroName != tc.hero || item.SkinName != tc.skin {
				t.Fatalf("got %+v", item)
			}
		})
	}
}

func TestBundleCacheKeyIsScopedToTheLibraryRoot(t *testing.T) {
	write := func(root string) string {
		path := filepath.Join(t.TempDir(), root, "Sub", "skin.pak")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	one := write("one")
	two := write("two")
	sameTime := time.Unix(1700000000, 0)
	for _, path := range []string{one, two} {
		if err := os.Chtimes(path, sameTime, sameTime); err != nil {
			t.Fatal(err)
		}
	}
	if bundleGroupKey([]string{one}) == bundleGroupKey([]string{two}) {
		t.Fatal("identical bundles in different roots share a cache key")
	}
	if bundleGroupKey([]string{one}) != bundleGroupKey([]string{one}) {
		t.Fatal("same bundle in the same root does not keep its cache key")
	}
}

func TestScanServesUnchangedBundlesFromCache(t *testing.T) {
	fixtures := os.Getenv("PAKVALS_FIXTURES")
	if fixtures == "" || os.Getenv("PAKVALS_EXE") == "" {
		t.Skip("set PAKVALS_EXE and PAKVALS_FIXTURES")
	}
	cache := filepath.Join(t.TempDir(), "character-ids.json")
	data, err := json.Marshal(testCharacters())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache, data, 0o600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(fixtures, "03-missing-utoc")
	first, err := Scan(context.Background(), root, cache)
	if err != nil || len(first.Entries) != 1 || !first.Entries[0].Incomplete {
		t.Fatalf("first scan: %+v, %v", first.Entries, err)
	}
	// Unchanged bundles come from the cache, so no worker is started.
	t.Setenv("PAKVALS_EXE", filepath.Join(t.TempDir(), "missing-pakvals"))
	second, err := Scan(context.Background(), root, cache)
	if err != nil {
		t.Fatalf("cached rescan started a worker: %v", err)
	}
	if len(second.Entries) != 1 || !second.Entries[0].Incomplete {
		t.Fatalf("cached rescan: %+v", second.Entries)
	}
}
