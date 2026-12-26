// Package workspace performs reviewed file operations inside a mod library.
// Tags live under Cratebug's config directory. A private folder inside the
// library holds files during installs.
package workspace

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"cratebug-viva/internal/gamerun"
	"cratebug-viva/internal/library"
)

const (
	privateDir  = ".cratebug-workspace"
	tagsFile    = "tags.json"
	recoveryDir = "recovered"
)

// Workspace confines library changes to one root. A second root holds tags
// and recovery copies on platforms without a Recycle Bin.
type Workspace struct {
	root      *os.Root
	storage   *os.Root
	tagPrefix string
}

// OpenLibrary opens the selected library and its separate config directory.
func OpenLibrary(libraryDir, configDir string) (*Workspace, error) {
	if !filepath.IsAbs(libraryDir) || !filepath.IsAbs(configDir) {
		return nil, errors.New("the library and config directories must be absolute")
	}
	info, err := os.Stat(libraryDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("the mod folder no longer exists")
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("the selected path is not a folder")
	}
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(libraryDir)
	if err != nil {
		return nil, err
	}
	storage, err := os.OpenRoot(configDir)
	if err != nil {
		return nil, errors.Join(err, root.Close())
	}
	tagPrefix := filepath.Clean(libraryDir)
	if runtime.GOOS == "windows" {
		tagPrefix = strings.ToLower(tagPrefix)
	}
	return &Workspace{
		root: root, storage: storage,
		tagPrefix: tagPrefix + "\x00",
	}, nil
}

func (w *Workspace) Close() error {
	return errors.Join(w.root.Close(), w.storage.Close())
}

func physicalDir(root *os.Root, folder string) error {
	if !filepath.IsLocal(folder) {
		return fmt.Errorf("invalid folder %q", folder)
	}
	if folder == "." {
		return nil
	}
	if err := physicalDir(root, filepath.Dir(folder)); err != nil {
		return err
	}
	info, err := root.Lstat(folder)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a physical folder", folder)
	}
	return nil
}

func destination(root *os.Root, folder string) (string, error) {
	folder = filepath.Clean(folder)
	first, _, _ := strings.Cut(filepath.ToSlash(folder), "/")
	if strings.EqualFold(first, privateDir) {
		return "", errors.New("the workspace storage folder is reserved")
	}
	return folder, physicalDir(root, folder)
}

func validateName(name string) error {
	return validateNameLimit(name, 230)
}

func validateNameLimit(name string, limit int) error {
	if name == "" || strings.HasSuffix(name, ".") || strings.TrimSpace(name) != name || len(utf16.Encode([]rune(name))) > limit || strings.EqualFold(name, privateDir) || !filepath.IsLocal(name) || strings.ContainsAny(name, `\/:*?"<>|`) {
		return fmt.Errorf("invalid library name %q", name)
	}
	for _, character := range name {
		if unicode.IsControl(character) {
			return fmt.Errorf("invalid library name %q", name)
		}
	}
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	base = strings.TrimRight(base, " ")
	if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" || (len([]rune(base)) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && strings.ContainsAny(base[3:], "123456789¹²³")) {
		return fmt.Errorf("reserved device name %q", name)
	}
	return nil
}

// NamePriority separates the display name from the filename's priority markers.
func NamePriority(stem string) (string, int) {
	if name, ok := strings.CutPrefix(stem, "!"); ok && name != "" {
		return name, 0
	}
	base, ok := strings.CutSuffix(stem, "_P")
	if !ok {
		return stem, 0
	}
	cut := strings.LastIndexByte(base, '_')
	if cut <= 0 {
		return stem, 0
	}
	digits := base[cut+1:]
	if len(digits) < 7 || strings.Trim(digits, "9") != "" {
		return stem, 0
	}
	return base[:cut], len(digits) - 6
}

// MaxPriority reserves room for the longest suffix within the 255 UTF-16 unit filename limit.
func MaxPriority(displayName string, longestSuffixLen int) int {
	overhead := len(utf16.Encode([]rune(displayName))) + 1 + 6 + 2
	ceiling := 255 - longestSuffixLen - overhead
	if ceiling < 0 {
		return 0
	}
	return ceiling
}

func newStem(original, name string, priority int) (string, error) {
	if priority < 0 {
		return "", errors.New("priority must be zero or greater")
	}
	oldName, oldPriority := NamePriority(original)
	if priority == oldPriority && name == oldName {
		return original, nil
	}
	if err := validateName(name); err != nil {
		return "", err
	}
	stem := name
	decoded, _ := NamePriority(name)
	switch {
	case priority > 0:
		if priority > MaxPriority(name, 0) {
			return "", errors.New("priority is too high for this name")
		}
		stem += "_" + strings.Repeat("9", priority+6) + "_P"
	case oldPriority != 0 || strings.HasPrefix(original, "!") || decoded != name:
		stem = "!" + name
	}
	if err := validateNameLimit(stem, 255); err != nil {
		return "", err
	}
	return stem, nil
}

func EntryKey(folder, stem string) string {
	joined := filepath.Join(folder, stem)
	if runtime.GOOS == "windows" {
		return strings.ToLower(joined)
	}
	return joined
}

func (w *Workspace) Tags() (map[string]string, error) {
	all, err := w.readTags()
	if err != nil {
		return nil, err
	}
	tags := map[string]string{}
	for key, value := range all {
		if suffix, ok := strings.CutPrefix(key, w.tagPrefix); ok {
			tags[suffix] = value
		}
	}
	return tags, nil
}

// readTags never fails on a corrupt file: the bad primary is renamed
// aside to tags.json.corrupt, the last-known-good backup is restored, and
// an empty tag set is the last resort. A corrupt tags file must never
// block the library from opening.
func (w *Workspace) readTags() (map[string]string, error) {
	tags := map[string]string{}
	data, err := w.storage.ReadFile(tagsFile)
	if errors.Is(err, os.ErrNotExist) {
		return tags, nil
	}
	if err != nil {
		return nil, err
	}
	if decoded, decodeErr := decodeTags(data); decodeErr == nil {
		return decoded, nil
	}
	_ = w.storage.Remove(tagsFile + ".corrupt")
	_ = w.storage.Rename(tagsFile, tagsFile+".corrupt")
	backup, backupErr := w.storage.ReadFile(tagsFile + ".bak")
	if backupErr == nil {
		if decoded, decodeErr := decodeTags(backup); decodeErr == nil {
			w.writeTagsFile(backup)
			return decoded, nil
		}
	}
	return tags, nil
}

func decodeTags(data []byte) (map[string]string, error) {
	var tags map[string]string
	if err := json.Unmarshal(data, &tags); err != nil {
		return nil, err
	}
	if tags == nil {
		return nil, errors.New("invalid library tags")
	}
	return tags, nil
}

func (w *Workspace) writeTagsFile(data []byte) {
	file, err := w.storage.OpenFile(tagsFile, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = file.Write(data)
	_ = file.Close()
}

func (w *Workspace) rootStorage() error {
	if err := w.root.Mkdir(privateDir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return physicalDir(w.root, privateDir)
}

func (w *Workspace) recovery() (string, error) {
	if err := w.storage.Mkdir(recoveryDir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	if err := physicalDir(w.storage, recoveryDir); err != nil {
		return "", err
	}
	return recoveryDir, nil
}

// saveTags replaces this library's tags and leaves another library's in the
// shared file.
func (w *Workspace) saveTags(tags map[string]string) error {
	all, err := w.readTags()
	if err != nil {
		return err
	}
	for key := range all {
		if strings.HasPrefix(key, w.tagPrefix) {
			delete(all, key)
		}
	}
	for key, value := range tags {
		all[w.tagPrefix+key] = value
	}
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	if current, err := w.storage.ReadFile(tagsFile); err == nil {
		backupName := "tags-bak-" + rand.Text()
		backup, err := w.storage.OpenFile(backupName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, writeErr := backup.Write(current)
		if err := errors.Join(writeErr, backup.Close()); err != nil {
			return err
		}
		if err := w.storage.Rename(backupName, tagsFile+".bak"); err != nil {
			return err
		}
	}
	name := "tags-" + rand.Text()
	file, err := w.storage.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err == nil {
		err = w.storage.Rename(name, tagsFile)
	}
	if err != nil {
		return errors.Join(err, w.storage.Remove(name))
	}
	return nil
}

type Change struct {
	Before   library.Entry
	Folder   string
	Name     string
	Priority int
	Enabled  bool
	Tags     string
	Delete   bool
}

type move struct{ from, to string }

func (w *Workspace) Apply(ctx context.Context, changes []Change) error {
	byKey, err := w.entriesByKey(ctx)
	if err != nil {
		return err
	}
	return w.apply(ctx, changes, byKey)
}

// ApplyEach keeps an independently failed mod from blocking other reviewed changes.
func (w *Workspace) ApplyEach(ctx context.Context, changes []Change) ([]error, error) {
	byKey, err := w.entriesByKey(ctx)
	if err != nil {
		return nil, err
	}
	results := make([]error, len(changes))
	for index, change := range changes {
		results[index] = w.apply(ctx, []Change{change}, byKey)
	}
	return results, nil
}

func (w *Workspace) entriesByKey(ctx context.Context) (map[string]library.Entry, error) {
	snapshot, err := library.Discover(ctx, w.root.Name())
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]library.Entry, len(snapshot.Entries))
	for _, entry := range snapshot.Entries {
		byKey[EntryKey(entry.Folder, entry.Name)] = entry
	}
	return byKey, nil
}

func (w *Workspace) apply(ctx context.Context, changes []Change, byKey map[string]library.Entry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tags, err := w.Tags()
	if err != nil {
		return err
	}
	var moves []move
	var removals []move
	recoveryBase := ""
	seen := map[string]bool{}
	tagsChanged := false
	for _, change := range changes {
		key := EntryKey(change.Before.Folder, change.Before.Name)
		current, found := byKey[key]
		if !found || current.Revision != change.Before.Revision || seen[key] {
			return fmt.Errorf("%q changed since review. Rescan and try again.", change.Before.Name)
		}
		seen[key] = true
		folder, err := destination(w.root, change.Folder)
		if err != nil {
			return err
		}
		stem, err := newStem(current.Name, change.Name, change.Priority)
		if err != nil {
			return err
		}
		destKey := EntryKey(folder, stem)
		if change.Delete && RecycleBin == nil {
			if recoveryBase == "" {
				recoveryBase = filepath.Join(recoveryDir, "removed-"+rand.Text())
			}
		}
		if !change.Delete && destKey != key {
			if other, exists := byKey[destKey]; exists {
				return fmt.Errorf("a mod named %q already exists in this folder", other.Name)
			}
		}
		if current.Orphaned || change.Before.Orphaned {
			return fmt.Errorf("%q is missing its PAK file", current.Name)
		}
		structural := stem != current.Name || folder != filepath.Clean(current.Folder)
		if change.Before.Ambiguous && (change.Delete || structural || change.Enabled != current.Enabled) {
			return fmt.Errorf("several files match %q", current.Name)
		}
		// Enable/disable (and tags) only touch the primary filename or the
		// tag store, so they stay available on incomplete or flagged
		// bundles. Rename, move and priority changes need a complete,
		// unambiguous bundle.
		if !change.Delete && structural && (change.Before.Issue != "" || current.Incomplete || current.Issue != "") {
			return fmt.Errorf("check the files for %q before renaming, moving or changing priority", current.Name)
		}
		var revision strings.Builder
		for _, source := range current.Files {
			from, err := filepath.Rel(w.root.Name(), source)
			if err != nil {
				return err
			}
			info, err := w.root.Lstat(from)
			if err != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("%q changed since review. Rescan and try again.", change.Before.Name)
			}
			fmt.Fprintf(&revision, "%q:%d:%d;", filepath.Base(from), info.Size(), info.ModTime().UnixNano())
			extension := filepath.Ext(from)
			name := filepath.Base(from)
			if change.Delete {
				removals = append(removals, move{from, filepath.Join(recoveryBase, current.Folder, name)})
				continue
			}
			if stem != current.Name {
				name = stem + extension
			}
			if !strings.EqualFold(extension, ".utoc") && !strings.EqualFold(extension, ".ucas") && change.Enabled != current.Enabled {
				name = library.PrimaryName(stem, change.Enabled)
			}
			to := filepath.Join(folder, name)
			if from != to {
				moves = append(moves, move{from, to})
			}
		}
		if revision.String() != current.Revision {
			return fmt.Errorf("%q changed since review. Rescan and try again.", change.Before.Name)
		}
		if previous, exists := tags[key]; exists && (change.Delete || key != destKey || previous != change.Tags) {
			delete(tags, key)
			tagsChanged = true
		}
		if !change.Delete && change.Tags != "" && tags[destKey] != change.Tags {
			tags[destKey] = change.Tags
			tagsChanged = true
		}
	}
	var finish func() error
	if tagsChanged && len(removals) == 0 {
		finish = func() error { return w.saveTags(tags) }
	}
	if err := gamerun.Check(); err != nil {
		return err
	}
	if err := w.applyMoves(ctx, moves, finish); err != nil {
		return err
	}
	if len(removals) > 0 {
		if err := w.removeBundles(ctx, removals); err != nil {
			return err
		}
		if tagsChanged {
			if err := w.saveTags(tags); err != nil {
				return fmt.Errorf("files were removed, but their tags could not be saved: %w", err)
			}
		}
	}
	return nil
}

func (w *Workspace) removeBundles(ctx context.Context, removals []move) error {
	if RecycleBin == nil {
		return w.recover(ctx, removals)
	}
	paths := make([]string, 0, len(removals))
	for _, file := range removals {
		paths = append(paths, file.from)
	}
	return w.recycle(ctx, paths)
}

// recover copies every removed file into Cratebug's storage first and only
// then deletes the library copies, so a failed copy leaves the bundle
// intact instead of half-deleted.
func (w *Workspace) recover(ctx context.Context, removals []move) error {
	if _, err := w.recovery(); err != nil {
		return err
	}
	for _, item := range removals {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := w.copyFileToStorage(item.from, item.to); err != nil {
			return err
		}
	}
	for _, item := range removals {
		if err := w.root.Remove(item.from); err != nil {
			return err
		}
	}
	return nil
}

// copyFileToStorage copies one library file into storage without touching
// the source. Callers delete sources only after every copy succeeded.
func (w *Workspace) copyFileToStorage(from, to string) (err error) {
	if err := physicalDir(w.root, filepath.Dir(from)); err != nil {
		return err
	}
	if err := w.storage.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := physicalDir(w.storage, filepath.Dir(to)); err != nil {
		return err
	}
	input, err := w.root.Open(from)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	info, err := input.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a regular file", from)
	}
	output, err := w.storage.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(output, input)
	err = errors.Join(copyErr, output.Close())
	if err == nil && written != info.Size() {
		err = errors.New("the recovery copy was incomplete")
	}
	if err != nil {
		return errors.Join(err, w.storage.Remove(to))
	}
	return nil
}

func (w *Workspace) applyMoves(ctx context.Context, moves []move, finish func() error) error {
	seen := map[string]bool{}
	for _, entry := range moves {
		key := strings.ToLower(entry.to)
		if seen[key] {
			return fmt.Errorf("multiple files target %q", entry.to)
		}
		seen[key] = true
		if _, err := w.root.Lstat(entry.to); err == nil {
			return fmt.Errorf("destination %q already exists", entry.to)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	completed := 0
	var err error
	for _, entry := range moves {
		if err = ctx.Err(); err != nil {
			break
		}
		if err = w.moveFile(entry); err != nil {
			break
		}
		completed++
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && finish != nil {
		err = finish()
	}
	if err == nil {
		return nil
	}
	for index := completed - 1; index >= 0; index-- {
		entry := moves[index]
		if rollback := w.moveFile(move{entry.to, entry.from}); rollback != nil {
			err = errors.Join(err, fmt.Errorf("restore %q: %w", entry.from, rollback))
		}
	}
	return err
}

func (w *Workspace) moveFile(entry move) error {
	if err := physicalDir(w.root, filepath.Dir(entry.from)); err != nil {
		return err
	}
	if err := physicalDir(w.root, filepath.Dir(entry.to)); err != nil {
		return err
	}
	info, err := w.root.Lstat(entry.from)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a regular file", entry.from)
	}
	// Link refuses to overwrite, even if another process creates the destination after review.
	if err := w.root.Link(entry.from, entry.to); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return err
		}
		// Filesystems without hard links (FAT/exFAT, some shares) cannot
		// Link; fall back to copy-then-remove with the same no-clobber rule.
		return w.copyMove(entry, info)
	}
	if err := w.root.Remove(entry.from); err != nil {
		return errors.Join(err, w.root.Remove(entry.to))
	}
	return nil
}

func (w *Workspace) copyMove(entry move, info fs.FileInfo) (err error) {
	input, err := w.root.Open(entry.from)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	output, err := w.root.OpenFile(entry.to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(output, input)
	err = errors.Join(copyErr, output.Close())
	if err == nil && written != info.Size() {
		err = errors.New("the moved copy was incomplete")
	}
	if err == nil {
		// A rename must retain the file revision aside from its name.
		err = w.root.Chtimes(entry.to, time.Time{}, info.ModTime())
	}
	if err != nil {
		return errors.Join(err, w.root.Remove(entry.to))
	}
	if err := w.root.Remove(entry.from); err != nil {
		return errors.Join(err, w.root.Remove(entry.to))
	}
	return nil
}
