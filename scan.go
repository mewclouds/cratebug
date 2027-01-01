package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/draw"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"cratebug-viva/internal/gamedetect"
	"cratebug-viva/internal/library"
	"cratebug-viva/internal/modtype"
	"cratebug-viva/internal/urlscheme"
	"cratebug-viva/internal/workspace"

	"golang.org/x/image/webp"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

//go:embed assets/*.webp
var assets embed.FS

var (
	portraitIndexOnce sync.Once
	portraitFiles     map[string]string
	portraitIDs       map[string]uint64

	portraitMu    sync.Mutex
	portraitCache = map[string]gfx.Bitmap{}
)

func initPortraitIndex() {
	portraitIndexOnce.Do(func() {
		entries, err := assets.ReadDir("assets")
		if err != nil {
			log.Fatal(err)
		}
		portraitFiles = make(map[string]string, len(entries))
		portraitIDs = make(map[string]uint64, len(entries))
		for index, each := range entries {
			name := each.Name()
			key := strings.TrimSuffix(name, ".webp")
			portraitFiles[key] = name
			portraitIDs[key] = uint64(index + 1)
		}
	})
}

func hasPortrait(key string) bool {
	initPortraitIndex()
	_, ok := portraitFiles[key]
	return ok
}

func loadPortrait(key string) (gfx.Bitmap, bool) {
	initPortraitIndex()
	name, ok := portraitFiles[key]
	if !ok {
		return gfx.Bitmap{}, false
	}
	portraitMu.Lock()
	if bitmap, cached := portraitCache[key]; cached {
		portraitMu.Unlock()
		return bitmap, true
	}
	portraitMu.Unlock()

	data, err := assets.ReadFile("assets/" + name)
	if err != nil {
		log.Printf("portrait %s: %v", name, err)
		return gfx.Bitmap{}, false
	}
	decoded, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		log.Printf("portrait %s: %v", name, err)
		return gfx.Bitmap{}, false
	}
	bounds := decoded.Bounds()
	rgba := image.NewRGBA(bounds)
	draw.Draw(rgba, bounds, decoded, bounds.Min, draw.Src)
	for i := 0; i < len(rgba.Pix); i += 4 {
		rgba.Pix[i], rgba.Pix[i+2] = rgba.Pix[i+2], rgba.Pix[i]
	}
	bitmap := gfx.Bitmap{
		Pix:     rgba.Pix,
		Width:   bounds.Dx(),
		Height:  bounds.Dy(),
		Stride:  rgba.Stride,
		ID:      portraitIDs[key],
		Version: 1,
	}
	portraitMu.Lock()
	portraitCache[key] = bitmap
	portraitMu.Unlock()
	return bitmap, true
}

func (a *app) fileRows(item *Mod) []bundleFile {
	if rows, ok := a.files[item.ID]; ok {
		return rows
	}
	return item.bundleFileRows()
}

const settingsVersion = 1

type settingsFile struct {
	Version         int                 `json:"version"`
	LibraryPath     *string             `json:"library_path"`
	Preferences     *savedPreferences   `json:"preferences,omitempty"`
	LibraryLauncher gamedetect.Launcher `json:"library_launcher,omitempty"`

	// NexusProtocol is the displaced nxm:// handler to restore on
	// unregister. Paths only, never secrets.
	NexusProtocol       *savedNexusProtocol `json:"nexus_protocol,omitempty"`
	NexusProtocolOptOut bool                `json:"nexus_protocol_opt_out,omitempty"`
	recoveryNotice      string
}

type savedNexusProtocol struct {
	Command     string `json:"command,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Description string `json:"description,omitempty"`
	DesktopFile string `json:"desktop_file,omitempty"`
}

type savedPreferences struct {
	Appearance        Appearance `json:"appearance"`
	Accent            Accent     `json:"accent"`
	Compact           bool       `json:"compact"`
	ReduceMotion      bool       `json:"reduce_motion"`
	ConfirmationDelay bool       `json:"confirmation_delay"`
	Style             ThemeStyle `json:"style"`
	StylePinned       *bool      `json:"style_pinned,omitempty"`
	SeasonalSurprises *bool      `json:"seasonal_surprises,omitempty"`
}

func (a *app) storePreferences(prefs Preferences) {
	settings, err := loadSettings()
	if err == nil {
		a.showSettingsRecovery(settings)
		settings.Preferences = &savedPreferences{prefs.Appearance, prefs.Accent, prefs.Compact, prefs.ReduceMotion, prefs.ConfirmationDelay, prefs.Style, &prefs.StylePinned, &prefs.SeasonalSurprises}
		err = saveSettings(settings)
	}
	if err != nil {
		a.showError("Could not save preferences", err)
		return
	}
	a.prefs = prefs
	a.applyPreferences()
}

func (a *app) showSettingsRecovery(settings settingsFile) {
	if settings.recoveryNotice != "" {
		a.toaster.Show("Cratebug recovered its settings", settings.recoveryNotice, ui.ToastWarning)
	}
}

func settingsPath() (string, error) {
	directory := os.Getenv("LOCALAPPDATA")
	if runtime.GOOS != "windows" || directory == "" {
		var err error
		if directory, err = os.UserConfigDir(); err != nil {
			return "", err
		}
	}
	current := filepath.Join(directory, "Cratebug", "settings.json")
	if _, err := os.Stat(filepath.Dir(current)); errors.Is(err, fs.ErrNotExist) {
		for _, legacyName := range []string{"Cratebug Desktop", "Cratebug Viva"} {
			legacyDir := filepath.Join(directory, legacyName)
			if _, err := os.Stat(legacyDir); err == nil {
				_ = os.Rename(legacyDir, filepath.Dir(current))
				break
			}
		}
	}
	return current, nil
}

// An unreadable settings file is an error. An invalid document is
// quarantined so a valid backup or fresh settings can be used.
func loadSettings() (settingsFile, error) {
	fresh := settingsFile{Version: settingsVersion}
	path, err := settingsPath()
	if err != nil {
		return fresh, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fresh, nil
	}
	if err != nil {
		return fresh, err
	}
	if settings, decodeErr := decodeSettings(data); decodeErr == nil {
		return settings, nil
	}
	if backup, backupErr := os.ReadFile(path + ".bak"); backupErr == nil {
		if settings, decodeErr := decodeSettings(backup); decodeErr == nil {
			// Leave the primary available for another recovery attempt if
			// writing the replacement fails.
			if err := writeSettingsFile(path+".corrupt", data); err != nil {
				return fresh, fmt.Errorf("preserve damaged settings: %w", err)
			}
			if err := writeSettingsFile(path, backup); err != nil {
				return fresh, fmt.Errorf("restore settings backup: %w", err)
			}
			settings.recoveryNotice = "Cratebug restored your settings from a backup and saved the damaged file as settings.json.corrupt."
			return settings, nil
		}
	} else if !errors.Is(backupErr, fs.ErrNotExist) {
		return fresh, fmt.Errorf("read settings backup: %w", backupErr)
	}
	if err := os.Rename(path, path+".corrupt"); err != nil {
		return fresh, fmt.Errorf("quarantine damaged settings: %w", err)
	}
	fresh.recoveryNotice = "Cratebug started with defaults and saved the damaged file as settings.json.corrupt."
	return fresh, nil
}

func decodeSettings(data []byte) (settingsFile, error) {
	var settings settingsFile
	if err := json.Unmarshal(data, &settings); err != nil {
		return settings, err
	}
	if settings.Version != settingsVersion {
		return settings, fmt.Errorf("unsupported settings version %d", settings.Version)
	}
	return settings, nil
}

func saveLibraryPath(library string) error {
	settings, err := loadSettings()
	if err != nil {
		return err
	}
	settings.LibraryPath = &library
	return saveSettings(settings)
}

func saveSettings(settings settingsFile) error {
	path, err := settingsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if current, err := os.ReadFile(path); err == nil {
		if err := writeSettingsFile(path+".bak", current); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return writeSettingsFile(path, append(data, '\n'))
}

func writeSettingsFile(path string, data []byte) error {
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

type scanResult struct {
	Snapshot            library.Snapshot
	Mods                []Mod
	Folders             Folders
	Files               map[int][]bundleFile
	Entries             map[int]library.Entry
	Fingerprint         string
	InspectionNote      string
	CharacterFetchedAt  time.Time
	Unchecked           int
	ConflictGroups      []conflictGroup
	ConflictUnavailable int
}

// conflictGroup is a set of mods whose enabled bundles share asset paths.
// Relationship is "same_priority" when no load order between them is
// defined yet, or "cross_priority" when priorities already decide it.
type conflictGroup struct {
	mods         []int
	relationship string
	paths        int
	shared       map[int][]string
}

// stableHashID derives a non-zero ID from a stable key (folder path, bundle
// name) so identity survives rescans; used probes forward on collision.
// IDs double as list row keys, so they must stay within 0..2^31-1.
func stableHashID(key string, used map[int]bool) int {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(key))
	id := int(hash.Sum32()>>1) | 1
	for used[id] {
		id += 2
		if id > 1<<31-1 {
			id = 1
		}
	}
	used[id] = true
	return id
}

type scanRequest struct {
	Path   string
	Serial int
}

func newScan() *ui.EffectState[scanResult, scanRequest] {
	return ui.NewEffectKeyed[scanResult, scanRequest](func(ctx context.Context, request scanRequest) (scanResult, error) {
		settings, err := settingsPath()
		if err != nil {
			return scanResult{}, err
		}
		config := filepath.Dir(settings)
		folder, err := workspace.OpenLibrary(request.Path, config)
		if err != nil {
			return scanResult{}, err
		}
		tags, tagErr := folder.Tags()
		if err := errors.Join(tagErr, folder.Close()); err != nil {
			return scanResult{}, err
		}
		snapshot, err := library.Scan(ctx, request.Path, filepath.Join(filepath.Dir(settings), "character-ids.json"))
		if err != nil {
			return scanResult{}, err
		}
		result := libraryViewModel(snapshot)
		result.Fingerprint = snapshotFingerprint(snapshot)
		for index := range result.Mods {
			item := &result.Mods[index]
			entry := result.Entries[item.ID]
			item.Name, item.Priority = workspace.NamePriority(entry.Name)
			item.Tags = tags[workspace.EntryKey(entry.Folder, entry.Name)]
		}
		return result, nil
	})
}

// fetchCharacterData is replaceable so tests never reach the network.
var fetchCharacterData = modtype.LoadCharacterTable

func newCharacterFetch() *ui.EffectState[time.Time, struct{}] {
	return ui.NewEffect[time.Time, struct{}](func(ctx context.Context) (time.Time, error) {
		settings, err := settingsPath()
		if err != nil {
			return time.Time{}, err
		}
		table, err := fetchCharacterData(ctx, filepath.Join(filepath.Dir(settings), "character-ids.json"))
		return table.FetchedAt, err
	})
}

func (a *app) fetchCharacters(c ui.C) {
	ui.Effect(c, a.characterData, struct{}{})
	if fetched, err, done := a.characterData.Take(); done {
		if err != nil {
			log.Printf("character data refresh: %v", err)
		} else {
			a.characterRefresh = fetched
		}
	}
	if !a.characterRefresh.IsZero() && a.location.ready() && a.workTask == nil && a.op == nil && a.folderEdit == nil {
		fetched := a.characterRefresh
		a.characterRefresh = time.Time{}
		if len(a.mods) > 0 && fetched.After(a.libraryCharacterFetchedAt) {
			a.rescan()
		}
	}
}

func libraryViewModel(snapshot library.Snapshot) scanResult {
	result := scanResult{
		Snapshot: snapshot,
		Folders:  Folders{next: customFolder + 1}, Files: map[int][]bundleFile{}, Entries: map[int]library.Entry{},
		InspectionNote: snapshot.InspectionNote, CharacterFetchedAt: snapshot.CharacterFetchedAt, ConflictUnavailable: snapshot.ConflictUnavailable,
	}
	folders := map[string]Folder{"": Root}
	usedFolders := map[int]bool{int(Root): true}
	usedMods := map[int]bool{}
	var folderFor func(string) Folder
	folderFor = func(directory string) Folder {
		if id, ok := folders[directory]; ok {
			return id
		}
		parent := filepath.Dir(directory)
		if parent == "." {
			parent = ""
		}
		id := Folder(int(customFolder) + 1 + int(stableHashRaw(directory)%1000000))
		for usedFolders[int(id)] {
			id++
		}
		usedFolders[int(id)] = true
		result.Folders.nodes = append(result.Folders.nodes, folderNode{id, folderFor(parent), filepath.Base(directory)})
		folders[directory] = id
		return id
	}
	for _, folder := range snapshot.Folders {
		folderFor(folder)
	}
	for _, each := range snapshot.Entries {
		idKey := each.Folder + "\x00" + strings.ToLower(each.Name)
		if each.Orphaned {
			idKey = "orphaned-sidecar\x00" + idKey
		} else if each.Ambiguous {
			idKey += "\x00" + strings.ToLower(each.Pak)
		}
		item := Mod{ID: stableHashID(idKey, usedMods), Name: each.Name, Subtitle: "IoStore", Folder: folderFor(each.Folder), Category: each.Category,
			Size: fmt.Sprintf("%.1f MB", float64(each.Bytes)/1e6), Enabled: each.Enabled, Classic: each.Classic,
			Incomplete: each.Incomplete, InspectionIssue: each.Issue, Conflict: each.ConflictCount > 0,
			Ambiguous: each.Ambiguous, Orphaned: each.Orphaned, Encrypted: each.Encrypted}
		if each.Enabled && !each.PathsComplete {
			result.Unchecked++
		}
		rows := []bundleFile{{each.Pak, each.Pak != ""}}
		if each.Pak == "" {
			rows[0].Name = each.Name + ".pak"
		}
		if each.Classic {
			item.Subtitle = "PAK"
		} else {
			for _, sidecar := range [][2]string{{each.Utoc, ".utoc"}, {each.Ucas, ".ucas"}} {
				name := sidecar[0]
				if name == "" {
					name = each.Name + sidecar[1]
				}
				rows = append(rows, bundleFile{name, sidecar[0] != ""})
			}
		}
		for _, path := range each.Files {
			name := filepath.Base(path)
			if !slices.ContainsFunc(rows, func(row bundleFile) bool { return row.Name == name }) {
				rows = append(rows, bundleFile{name, true})
			}
		}
		if each.HeroName != "" {
			item.Subtitle = each.HeroName
			if each.SkinName != "" {
				item.Subtitle += " · " + each.SkinName
			}
			item.Hero, item.Portrait = each.HeroID, each.SkinID
		} else if each.Category != "" && each.Category != "Uncategorized" {
			item.Subtitle += " · " + each.Category
		}
		result.Mods = append(result.Mods, item)
		result.Files[item.ID] = rows
		result.Entries[item.ID] = each
	}
	result.ConflictGroups = libraryConflicts(snapshot, result.Mods)
	return result
}

func libraryConflicts(snapshot library.Snapshot, mods []Mod) []conflictGroup {
	var groups []conflictGroup
	for _, group := range snapshot.ConflictGroups {
		translated := conflictGroup{relationship: group.Relationship, paths: group.PathCount, shared: map[int][]string{}}
		for _, participant := range group.Participants {
			id := mods[participant.Entry].ID
			translated.mods = append(translated.mods, id)
			translated.shared[id] = participant.Paths
		}
		groups = append(groups, translated)
	}
	return groups
}

func stableHashRaw(key string) uint32 {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(key))
	return hash.Sum32()
}

func (a *app) startup() {
	settings, err := loadSettings()
	a.showSettingsRecovery(settings)
	if prefs := settings.Preferences; err == nil && prefs != nil {
		if prefs.Appearance >= appearanceDark && prefs.Appearance <= appearanceSystem {
			a.prefs.Appearance = prefs.Appearance
		}
		if prefs.Accent >= 0 && int(prefs.Accent) < len(accents) {
			a.prefs.Accent = prefs.Accent
		}
		if prefs.Style >= styleMaterialAccentYou && prefs.Style <= styleNewYearsEve {
			a.prefs.Style = prefs.Style
		}
		if prefs.StylePinned != nil {
			a.prefs.StylePinned = *prefs.StylePinned
		}
		if prefs.SeasonalSurprises != nil {
			a.prefs.SeasonalSurprises = *prefs.SeasonalSurprises
		}
		a.prefs.Compact, a.prefs.ReduceMotion, a.prefs.ConfirmationDelay = prefs.Compact, prefs.ReduceMotion, prefs.ConfirmationDelay
		a.applyPreferences()
		if wiped, expired := a.prefs.resetExpiredSeasonalStyle(nowFunc()); expired {
			a.storePreferences(wiped)
		}
	}
	if err == nil {
		if settings.LibraryLauncher == gamedetect.Epic {
			a.libraryLauncher = gamedetect.Epic
		}
		a.nexusOptOut = settings.NexusProtocolOptOut
		if saved := settings.NexusProtocol; saved != nil {
			a.nexusDisplaced = urlscheme.Snapshot{
				Command:     saved.Command,
				Icon:        saved.Icon,
				Description: saved.Description,
				DesktopFile: saved.DesktopFile,
			}
		}
	}
	switch {
	case err != nil:
		a.beginLoad("")
		a.location.Status = statusFailed
		a.location.Failure = fmt.Sprintf("Could not load settings: %v", err)
	case settings.LibraryPath != nil && *settings.LibraryPath != "":
		a.scan(*settings.LibraryPath, false)
	}
}

func (a *app) beginLoad(path string) {
	a.location.Path = path
	a.location.InspectionNote = ""
	a.location.Unchecked = 0
	a.mods, a.files, a.entries = nil, nil, nil
	a.librarySnapshot = library.Snapshot{}
	a.folders = Folders{next: customFolder + 1}
	clear(a.expanded)
	a.scope, a.order, a.query = Scope{}, orderLibrary, ""
	a.clearFilters()
	a.resetSelection()
}

func (a *app) scan(path string, save bool) {
	if a.location.loading() || a.workTask != nil {
		return
	}
	if save {
		a.location.SaveError = ""
		if err := saveLibraryPath(path); err != nil {
			a.location.SaveError = fmt.Sprintf("Could not save the mod folder: %v", err)
			return
		}
		a.librarySuggestion = librarySuggestion{}
	}
	a.page = PageLibrary
	a.startScan(path)
}

func (a *app) rescan() {
	conflicts := a.scope.Kind == scopeConflicts
	a.startScan(a.location.Path)
	if conflicts {
		a.scope = Scope{Kind: scopeConflicts}
	}
}

func (a *app) startScan(path string) {
	if a.location.loading() || a.workTask != nil {
		return
	}
	// Refreshing the folder already on screen keeps its mods painted until
	// the new snapshot arrives; clearing here made every rescan flicker to
	// an empty library. Opening a different folder still starts blank.
	if path != a.location.Path || !a.location.ready() {
		a.beginLoad(path)
	}
	a.location.Status = statusLoading
	a.loadKey = scanRequest{Path: path, Serial: a.loadKey.Serial + 1}
}

// loading declares the scan while it runs and takes its result.
func (a *app) loading(c ui.C) {
	if !a.location.loading() {
		return
	}
	ui.Effect(c, a.load, a.loadKey)
	result, err, done := a.load.Take()
	if !done {
		return
	}
	if err != nil {
		a.location.Status, a.location.Failure = statusFailed, err.Error()
		return
	}
	a.mods, a.folders, a.files, a.entries = result.Mods, result.Folders, result.Files, result.Entries
	a.librarySnapshot = result.Snapshot
	a.watchBaseline = result.Fingerprint
	a.conflictGroups, a.conflictUnavailable = result.ConflictGroups, result.ConflictUnavailable
	a.location.Status = statusReady
	a.location.InspectionNote = result.InspectionNote
	a.libraryCharacterFetchedAt = result.CharacterFetchedAt
	a.location.Unchecked = result.Unchecked
	a.touch()
}
