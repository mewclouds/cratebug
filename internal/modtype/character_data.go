package modtype

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const characterSource = "https://raw.githubusercontent.com/donutman07/MarvelRivalsCharacterIDs/main/MarvelRivalsCharacterIDs.md"

// CharacterTableMaxAge is how long a cached character table stays fresh.
const CharacterTableMaxAge = 7 * 24 * time.Hour

// CharacterTable maps internal IDs to display names from the Rivals community table.
type CharacterTable struct {
	FetchedAt      time.Time                `json:"fetchedAt"`
	CharacterNames map[string]string        `json:"characterNames"`
	Skins          map[string]SkinReference `json:"skins"`
}

type SkinReference struct {
	CharacterID string `json:"characterID"`
	SkinName    string `json:"skinName"`
}

// CachedCharacterTable reads the on-disk cache without any network access.
// The second result is false when no usable cache exists.
func CachedCharacterTable(cachePath string) (CharacterTable, bool) {
	data, err := os.ReadFile(cachePath)
	if err != nil {
		return CharacterTable{}, false
	}
	var table CharacterTable
	if err := json.Unmarshal(data, &table); err != nil || len(table.CharacterNames) == 0 || len(table.Skins) == 0 {
		return CharacterTable{}, false
	}
	return table, true
}

// RefreshCharacterTable fetches the current table and saves it to the cache.
func RefreshCharacterTable(ctx context.Context, cachePath string) error {
	table, err := fetchCharacterTable(ctx, characterSource)
	if err != nil {
		return err
	}
	return saveCharacterTable(cachePath, table)
}

// LoadCharacterTable refreshes the cache weekly. On failure it returns any usable data with the error.
func LoadCharacterTable(ctx context.Context, cachePath string) (CharacterTable, error) {
	return loadCharacterTable(ctx, cachePath, characterSource)
}

func loadCharacterTable(ctx context.Context, cachePath, source string) (CharacterTable, error) {
	var cached CharacterTable
	data, cacheErr := os.ReadFile(cachePath)
	if cacheErr == nil {
		cacheErr = json.Unmarshal(data, &cached)
		if cacheErr == nil && (len(cached.CharacterNames) == 0 || len(cached.Skins) == 0) {
			cacheErr = errors.New("character cache is empty")
		}
	}
	if cacheErr == nil && time.Since(cached.FetchedAt) < CharacterTableMaxAge {
		return cached, nil
	}

	table, err := fetchCharacterTable(ctx, source)
	if err != nil {
		if cacheErr == nil {
			return cached, err
		}
		if errors.Is(cacheErr, os.ErrNotExist) {
			return CharacterTable{}, err
		}
		return CharacterTable{}, errors.Join(err, fmt.Errorf("read character cache: %w", cacheErr))
	}
	if err := saveCharacterTable(cachePath, table); err != nil {
		return table, fmt.Errorf("save character cache: %w", err)
	}
	return table, nil
}

func fetchCharacterTable(ctx context.Context, source string) (CharacterTable, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return CharacterTable{}, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return CharacterTable{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return CharacterTable{}, fmt.Errorf("character data source returned %s", response.Status)
	}
	const maxBytes = 1 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		return CharacterTable{}, err
	}
	if len(data) > maxBytes {
		return CharacterTable{}, errors.New("character data exceeds size limit")
	}
	table := parseCharacterMarkdown(string(data))
	if len(table.CharacterNames) == 0 || len(table.Skins) == 0 {
		return CharacterTable{}, errors.New("no hero or skin names in the character table")
	}
	table.FetchedAt = time.Now()
	return table, nil
}

func saveCharacterTable(path string, table CharacterTable) error {
	data, err := json.Marshal(table)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "character-ids-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// A blank hero cell refers to the previous hero.
func parseCharacterMarkdown(markdown string) CharacterTable {
	table := CharacterTable{CharacterNames: map[string]string{}, Skins: map[string]SkinReference{}}
	var hero string
	for line := range strings.SplitSeq(markdown, "\n") {
		row, ok := strings.CutPrefix(strings.TrimSpace(line), "|")
		if !ok {
			continue
		}
		cells := strings.SplitN(row, "|", 5)
		if len(cells) < 4 {
			continue
		}
		id, name := strings.TrimSpace(cells[0]), strings.TrimSpace(cells[1])
		if id != "" || name != "" {
			hero = ""
			if len(id) != 4 || id < "1011" || id > "1099" || !digits(id) || name == "" || strings.Contains(name, "(Old") || strings.Contains(name, "(For Dev)") || strings.Contains(name, "Proxy") {
				continue
			}
			hero = id
			if _, exists := table.CharacterNames[id]; !exists {
				table.CharacterNames[id] = name
			}
		}
		skinID, skinName := strings.TrimSpace(cells[2]), strings.TrimSpace(cells[3])
		if hero != "" && len(skinID) == 7 && digits(skinID) && skinName != "" {
			if _, exists := table.Skins[skinID]; !exists {
				table.Skins[skinID] = SkinReference{CharacterID: hero, SkinName: skinName}
			}
		}
	}
	return table
}

func digits(id string) bool {
	for index := range len(id) {
		if id[index] < '0' || id[index] > '9' {
			return false
		}
	}
	return true
}
