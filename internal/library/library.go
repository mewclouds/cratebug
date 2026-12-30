// Package library discovers and inspects mod bundles without changing them.
package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"cratebug-viva/internal/modtype"
	"cratebug-viva/internal/pakinspect"
)

type Entry struct {
	Name          string
	Folder        string
	Pak           string
	Utoc          string
	Ucas          string
	Files         []string
	Bytes         int64
	Enabled       bool
	Classic       bool
	Incomplete    bool
	Category      string
	HeroID        string
	HeroName      string
	SkinID        string
	SkinName      string
	Issue         string
	ConflictCount int
	SharedAsset   string
	PathsComplete bool
	Revision      string
	// Ambiguous marks stem groups with multiple primaries: one entry per
	// primary, none of them mutable. Orphaned marks sidecars with no primary.
	Ambiguous bool
	Orphaned  bool
	// Encrypted reports IoStore container encryption only, matching the
	// old UAssetTool check: a Marvel Rivals pak index is routinely
	// encrypted and does not count, and classic PAKs report false. It is
	// informational only; Cratebug never encrypts or decrypts.
	Encrypted  bool
	primaries  int
	assetPaths []string
}

type Snapshot struct {
	Entries            []Entry
	Folders            []string
	CharacterFetchedAt time.Time
	// InspectionNote is set when inspection could not run (wholly or
	// partly); entries then carry their discovered state unaudited.
	InspectionNote      string
	ConflictGroups      []ConflictGroup
	ConflictUnavailable int
}

func PrimaryName(stem string, enabled bool) string {
	if enabled {
		return stem + ".pak"
	}
	return stem + ".pak_crateoff"
}

// WithEnabled records a completed primary rename. The asset listings
// still describe the same files, so conflict checks can reuse them.
func (s Snapshot) WithEnabled(index int, enabled bool) Snapshot {
	s.Entries = slices.Clone(s.Entries)
	entry := &s.Entries[index]
	previous := entry.Pak
	entry.Enabled, entry.Pak = enabled, PrimaryName(entry.Name, enabled)
	entry.Files = slices.Clone(entry.Files)
	entry.Files[0] = filepath.Join(filepath.Dir(entry.Files[0]), entry.Pak)
	entry.Revision = fmt.Sprintf("%q:", entry.Pak) + strings.TrimPrefix(entry.Revision, fmt.Sprintf("%q:", previous))
	s.ConflictGroups, s.ConflictUnavailable = findConflicts(s.Entries)
	return s
}

// Discover lists supported files without reading their contents.
func Discover(ctx context.Context, root string) (Snapshot, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return Snapshot{}, fmt.Errorf("resolve mod folder: %w", err)
	}
	info, err := os.Stat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return Snapshot{}, errors.New("the mod folder no longer exists")
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("read mod folder: %w", err)
	}
	if !info.IsDir() {
		return Snapshot{}, errors.New("the selected path is not a folder")
	}
	groups := map[string]*Entry{}
	primariesOf := map[string][]string{}
	type fileStat struct {
		size  int64
		mtime int64
	}
	stats := map[string]fileStat{}
	var folders []string
	err = filepath.WalkDir(root, func(path string, file fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if file.IsDir() {
			if filepath.Dir(path) == root && strings.EqualFold(file.Name(), ".cratebug-workspace") {
				return filepath.SkipDir
			}
			if path != root {
				folder, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				folders = append(folders, folder)
			}
			return nil
		}
		if !file.Type().IsRegular() {
			return nil
		}
		extension := strings.ToLower(filepath.Ext(file.Name()))
		switch extension {
		case ".pak", ".pak_crateoff", ".pak_disabled", ".bak_bento", ".utoc", ".ucas":
		default:
			return nil
		}
		folder, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		if folder == "." {
			folder = ""
		}
		name := strings.TrimSuffix(file.Name(), filepath.Ext(file.Name()))
		folderKey := folder
		if runtime.GOOS == "windows" {
			folderKey = strings.ToLower(folder)
		}
		key := folderKey + "\x00" + strings.ToLower(name)
		item := groups[key]
		if item == nil {
			item = &Entry{Name: name, Folder: folder, Category: "Uncategorized"}
			groups[key] = item
		}
		item.Files = append(item.Files, path)
		switch extension {
		case ".pak", ".pak_crateoff", ".pak_disabled", ".bak_bento":
			primariesOf[key] = append(primariesOf[key], path)
		case ".utoc":
			item.Utoc = file.Name()
		case ".ucas":
			item.Ucas = file.Name()
		}
		info, err := file.Info()
		if err != nil {
			return err
		}
		stats[path] = fileStat{info.Size(), info.ModTime().UnixNano()}
		item.Bytes += info.Size()
		item.Revision += fmt.Sprintf("%q:%d:%d;", file.Name(), info.Size(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return Snapshot{}, fmt.Errorf("read mod folder: %w", err)
	}
	result := Snapshot{Folders: folders}
	revisionOf := func(files []string) (string, int64) {
		var revision strings.Builder
		var bytes int64
		for _, file := range files {
			stat := stats[file]
			fmt.Fprintf(&revision, "%q:%d:%d;", filepath.Base(file), stat.size, stat.mtime)
			bytes += stat.size
		}
		return revision.String(), bytes
	}
	for key, item := range groups {
		primaries := primariesOf[key]
		var sidecars []string
		for _, file := range item.Files {
			switch strings.ToLower(filepath.Ext(file)) {
			case ".utoc", ".ucas":
				sidecars = append(sidecars, file)
			}
		}
		if len(primaries) == 0 {
			orphan := *item
			orphan.Pak = ""
			orphan.Enabled = false
			orphan.Classic = false
			orphan.Incomplete = true
			orphan.Orphaned = true
			orphan.Issue = "Missing PAK file."
			result.Entries = append(result.Entries, orphan)
			continue
		}
		for _, primary := range primaries {
			entry := *item
			entry.Files = append([]string{primary}, sidecars...)
			entry.Pak = filepath.Base(primary)
			entry.Enabled = strings.EqualFold(filepath.Ext(primary), ".pak")
			entry.Classic = len(sidecars) == 0
			entry.Incomplete = !entry.Classic && (entry.Utoc == "" || entry.Ucas == "")
			entry.primaries = len(primaries)
			if len(primaries) > 1 {
				entry.Ambiguous = true
				entry.Issue = "Several PAK files match this mod."
			}
			entry.Revision, entry.Bytes = revisionOf(entry.Files)
			result.Entries = append(result.Entries, entry)
		}
	}
	sort.Slice(result.Entries, func(i, j int) bool {
		if result.Entries[i].Folder != result.Entries[j].Folder {
			return result.Entries[i].Folder < result.Entries[j].Folder
		}
		if strings.ToLower(result.Entries[i].Name) != strings.ToLower(result.Entries[j].Name) {
			return strings.ToLower(result.Entries[i].Name) < strings.ToLower(result.Entries[j].Name)
		}
		return result.Entries[i].Pak < result.Entries[j].Pak
	})
	return result, nil
}

func applyInspection(snapshot Snapshot, report pakinspect.Report, characters modtype.CharacterTable) (Snapshot, error) {
	// Inspection returns one report for files with the same folder and stem.
	groupKeyOf := func(item Entry) string {
		return item.Folder + "\x00" + strings.ToLower(item.Name)
	}
	groupSize := map[string]int{}
	pathToGroup := map[string]string{}
	for index := range snapshot.Entries {
		key := groupKeyOf(snapshot.Entries[index])
		groupSize[key]++
		for _, path := range snapshot.Entries[index].Files {
			pathToGroup[strings.ToLower(filepath.Clean(path))] = key
		}
	}
	byGroup := map[string]pakinspect.Bundle{}
	seen := map[string]bool{}
	for _, bundle := range report.Bundles {
		key := ""
		files := append(append(append([]string{}, bundle.Files.Pak...), bundle.Files.Utoc...), bundle.Files.Ucas...)
		for _, path := range files {
			clean := strings.ToLower(filepath.Clean(path))
			group, ok := pathToGroup[clean]
			if !ok || seen[clean] || (key != "" && key != group) {
				key = ""
				break
			}
			key = group
			seen[clean] = true
		}
		if key == "" {
			continue
		}
		if _, dup := byGroup[key]; !dup {
			byGroup[key] = bundle
		}
	}
	rejected := map[string]bool{}
	for _, issue := range report.RejectedFiles {
		if issue.Path != nil {
			rejected[strings.ToLower(filepath.Clean(*issue.Path))] = true
		}
	}
	for index := range snapshot.Entries {
		item := &snapshot.Entries[index]
		for _, path := range item.Files {
			if rejected[strings.ToLower(filepath.Clean(path))] && item.Issue == "" {
				item.Issue = "Cratebug couldn't read one of this mod's files."
				break
			}
		}
		bundle, ok := byGroup[groupKeyOf(*item)]
		if !ok {
			if item.Issue == "" && snapshot.InspectionNote == "" {
				item.Issue = "Cratebug couldn't check this mod."
			}
			continue
		}
		item.Classic = bundle.Format == pakinspect.FormatPak
		if groupSize[groupKeyOf(*item)] == 1 {
			item.Enabled = bundle.Enabled
		}
		item.Incomplete = bundle.Status == pakinspect.StatusIncomplete
		item.Ambiguous = item.Ambiguous || bundle.Status == pakinspect.StatusAmbiguous
		item.Encrypted = bundle.IoStoreEncrypted != nil && *bundle.IoStoreEncrypted
		switch bundle.Status {
		case pakinspect.StatusIncomplete:
			var missing []string
			if len(bundle.Files.Pak) == 0 {
				missing = append(missing, "PAK")
			}
			if len(bundle.Files.Utoc) == 0 {
				missing = append(missing, "UTOC")
			}
			if len(bundle.Files.Ucas) == 0 {
				missing = append(missing, "UCAS")
			}
			item.Issue = "Missing files: " + strings.Join(missing, ", ") + "."
		case pakinspect.StatusAmbiguous:
			if groupSize[groupKeyOf(*item)] == 1 {
				item.Issue = "Several files match this mod."
			}
		case pakinspect.StatusUnknown:
			item.Issue = "Unknown mod format."
		case pakinspect.StatusError:
			item.Issue = "Cratebug couldn't read this mod."
			if len(bundle.Issues) > 0 && bundle.Issues[0].Message != "" {
				item.Issue += " " + bundle.Issues[0].Message
			}
		}
		item.PathsComplete = bundle.Status == pakinspect.StatusInspected && bundle.PakPaths != nil && (item.Classic || bundle.IoStorePaths != nil)
		if bundle.PakPaths != nil || bundle.IoStorePaths != nil {
			paths := make([]string, 0, len(bundle.PakPaths)+len(bundle.IoStorePaths))
			for _, listing := range [][]string{bundle.PakPaths, bundle.IoStorePaths} {
				for _, path := range listing {
					paths = append(paths, strings.ReplaceAll(path, `\`, "/"))
				}
			}
			if bundle.Category != "" && bundle.Category != "Unknown" {
				item.Category = bundle.Category
			}
			item.HeroID, item.HeroName, item.SkinID, item.SkinName = modtype.ResolveCharacter(characters, paths)
			item.assetPaths = normalizedPaths(paths)
		}
	}
	snapshot.ConflictGroups, snapshot.ConflictUnavailable = findConflicts(snapshot.Entries)
	return snapshot, nil
}
