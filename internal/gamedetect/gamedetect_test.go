package gamedetect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSteamFindsModFolderInAnotherLibrary(t *testing.T) {
	steam, library := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(steam, "steamapps"), 0o700); err != nil {
		t.Fatal(err)
	}
	escaped := strings.ReplaceAll(library, `\`, `\\`)
	vdf := "\t\"path\"\t\"" + escaped + "\"\n"
	if err := os.WriteFile(filepath.Join(steam, "steamapps", "libraryfolders.vdf"), []byte(vdf), 0o600); err != nil {
		t.Fatal(err)
	}
	expect := filepath.Join(library, "steamapps", "common", "MarvelRivals", "MarvelGame", "Marvel", "Content", "Paks", "~mods")
	if err := os.MkdirAll(filepath.Dir(expect), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := findSteam([]string{steam}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing mods folder: %v", err)
	}
	if err := os.Mkdir(expect, 0o700); err != nil {
		t.Fatal(err)
	}
	if found, err := findSteam([]string{steam}); err != nil || found != expect {
		t.Fatalf("findSteam = %q, %v", found, err)
	}
}

func TestEpicIgnoresDLCAndUsesMatchingManifest(t *testing.T) {
	manifests := t.TempDir()
	for _, name := range []string{"DLC", "Game"} {
		root := t.TempDir()
		item := map[string]string{"DisplayName": "Marvel Rivals", "InstallLocation": root}
		if name == "DLC" {
			item["MainGameAppName"] = "parent"
		}
		data, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(manifests, name+".item"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		expect := filepath.Join(root, "MarvelGame", "Marvel", "Content", "Paks", "~mods")
		if err := os.MkdirAll(expect, 0o700); err != nil {
			t.Fatal(err)
		}
		if name == "Game" {
			if found, err := findEpic(manifests); err != nil || found != expect {
				t.Fatalf("findEpic = %q, %v", found, err)
			}
		}
	}
}
