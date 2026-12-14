package modtype

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadCharacterTable(t *testing.T) {
	const markdown = "| ID | NAME | SKIN ID | SKIN NAME |\n" +
		"| 1054 | Phoenix | 1054100 | Return of Jean Grey |\n" +
		"| | | 1054301 | Ice Phoenix\n" +
		"| 1054 | Other Hero (Old) | 1054102 | Ignore |\n" +
		"| ???? | Future Hero | 1054103 | Ignore |\n" +
		"| 4017 | Galacta | 4017500 | Ignore |\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte(markdown)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "character-ids.json")
	table, err := loadCharacterTable(ctx, path, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(table.CharacterNames) != 1 || table.CharacterNames["1054"] != "Phoenix" || len(table.Skins) != 2 || table.Skins["1054301"].SkinName != "Ice Phoenix" {
		t.Fatalf("parsed table: %+v", table)
	}
	server.Close()
	if cached, err := loadCharacterTable(ctx, path, server.URL); err != nil || len(cached.Skins) != 2 {
		t.Fatalf("fresh cache: %+v, %v", cached, err)
	}

	table.FetchedAt = time.Now().Add(-8 * 24 * time.Hour)
	if err := saveCharacterTable(path, table); err != nil {
		t.Fatal(err)
	}
	if stale, err := loadCharacterTable(ctx, path, server.URL); err == nil || len(stale.Skins) != 2 {
		t.Fatalf("stale cache fallback: %+v, %v", stale, err)
	}
	if unavailable, err := loadCharacterTable(ctx, filepath.Join(t.TempDir(), "missing.json"), server.URL); err == nil || len(unavailable.CharacterNames) != 0 {
		t.Fatalf("no cache fallback: %+v, %v", unavailable, err)
	}
}
