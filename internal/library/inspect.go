package library

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"cratebug-viva/internal/modtype"
	"cratebug-viva/internal/pakbridge"
)

func workerPath() (string, error) {
	return pakbridge.LocateWorker()
}

// Include the absolute folder in the key to keep reports separate across libraries.
var inspectCache = struct {
	sync.Mutex
	bundles map[string]pakbridge.Bundle
}{bundles: map[string]pakbridge.Bundle{}}

func bundleGroupKey(files []string) string {
	sorted := append([]string{}, files...)
	sort.Strings(sorted)
	var fingerprint strings.Builder
	for _, file := range sorted {
		if info, err := os.Stat(file); err == nil {
			fmt.Fprintf(&fingerprint, "%q:%d:%d;", filepath.Base(file), info.Size(), info.ModTime().UnixNano())
		}
	}
	folder := ""
	if len(sorted) > 0 {
		folder = filepath.Dir(sorted[0])
	}
	return folder + "\x00" + fingerprint.String()
}

type bundleGroup struct {
	id    string
	files []string
}

func entryGroups(entries []Entry) []*bundleGroup {
	byID := map[string]*bundleGroup{}
	var groups []*bundleGroup
	for _, entry := range entries {
		id := entry.Folder + "\x00" + strings.ToLower(entry.Name)
		group := byID[id]
		if group == nil {
			group = &bundleGroup{id: id}
			byID[id] = group
			groups = append(groups, group)
		}
		for _, file := range entry.Files {
			if !slices.Contains(group.files, file) {
				group.files = append(group.files, file)
			}
		}
	}
	for _, group := range groups {
		sort.Strings(group.files)
	}
	return groups
}

// Scan falls back to filenames when Pakvals can't inspect the mods.
func Scan(ctx context.Context, root, characterCache string) (Snapshot, error) {
	snapshot, err := Discover(ctx, root)
	if err != nil || len(snapshot.Entries) == 0 {
		return snapshot, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	groups := entryGroups(snapshot.Entries)
	merged := make([]pakbridge.Bundle, 0, len(groups))
	misses := map[string]*bundleGroup{}
	var missFiles []string
	inspectCache.Lock()
	for _, group := range groups {
		if bundle, ok := inspectCache.bundles[bundleGroupKey(group.files)]; ok {
			merged = append(merged, bundle)
		} else {
			misses[group.id] = group
			missFiles = append(missFiles, group.files...)
		}
	}
	inspectCache.Unlock()
	var rejected []pakbridge.Issue
	if len(missFiles) > 0 {
		bundles, inspectRejected, inspectErr := inspectMisses(ctx, missFiles)
		if inspectErr != nil {
			log.Printf("mod inspection: %v", inspectErr)
			snapshot.InspectionNote = "Some mod details are unavailable. Check Pakvals and rescan."
			if errors.Is(inspectErr, os.ErrNotExist) {
				snapshot.InspectionNote = "Cratebug couldn't find Pakvals. Put it beside Cratebug and rescan."
			}
		} else {
			rejected = inspectRejected
			if fresh, matched := matchGroups(misses, bundles); matched {
				inspectCache.Lock()
				for id, bundle := range fresh {
					// Retry read failures on the next scan.
					if bundle.Status != pakbridge.StatusError {
						inspectCache.bundles[bundleGroupKey(misses[id].files)] = bundle
					}
				}
				inspectCache.Unlock()
				merged = append(merged, bundles...)
			} else {
				snapshot.InspectionNote = "Pakvals returned details for different mods. Rescan your library."
			}
		}
	}
	characters, cached := modtype.CachedCharacterTable(characterCache)
	if !cached || time.Since(characters.FetchedAt) >= modtype.CharacterTableMaxAge {
		go func() {
			refreshCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := modtype.RefreshCharacterTable(refreshCtx, characterCache); err != nil {
				log.Printf("character data refresh: %v", err)
			}
		}()
		if !cached {
			snapshot.CharacterNote = "Downloading hero and skin names. Rescan to show them."
		}
	}
	return applyInspection(snapshot, pakbridge.Report{Bundles: merged, RejectedFiles: rejected}, characters)
}

func inspectMisses(ctx context.Context, files []string) ([]pakbridge.Bundle, []pakbridge.Issue, error) {
	executable, err := workerPath()
	if err != nil {
		return nil, nil, err
	}
	worker, err := pakbridge.Start(ctx, executable)
	if err != nil {
		return nil, nil, fmt.Errorf("start Pakvals: %w", err)
	}
	report, inspectErr := worker.Inspect(ctx, files)
	closeErr := worker.Close()
	if inspectErr != nil {
		return nil, nil, fmt.Errorf("inspect mod library: %w", errors.Join(inspectErr, closeErr))
	}
	if closeErr != nil {
		return nil, nil, fmt.Errorf("stop Pakvals: %w", closeErr)
	}
	return report.Bundles, report.RejectedFiles, nil
}

// matchGroups maps fresh Pakvals bundles back to the bundle groups they were
// sent from, requiring an exact file-set match per group.
func matchGroups(wanted map[string]*bundleGroup, bundles []pakbridge.Bundle) (map[string]pakbridge.Bundle, bool) {
	ids := map[string]string{}
	for id, group := range wanted {
		for _, path := range group.files {
			ids[strings.ToLower(filepath.Clean(path))] = id
		}
	}
	matched := map[string]pakbridge.Bundle{}
	seen := map[string]bool{}
	for _, bundle := range bundles {
		id := ""
		files := append(append(append([]string{}, bundle.Files.Pak...), bundle.Files.Utoc...), bundle.Files.Ucas...)
		for _, path := range files {
			key := strings.ToLower(filepath.Clean(path))
			groupID, ok := ids[key]
			if !ok || seen[key] || (id != "" && id != groupID) {
				return nil, false
			}
			id = groupID
			seen[key] = true
		}
		if id == "" {
			return nil, false
		}
		if _, dup := matched[id]; dup {
			return nil, false
		}
		matched[id] = bundle
	}
	if len(matched) != len(wanted) || len(seen) != len(ids) {
		return nil, false
	}
	return matched, true
}
