package workspace

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"cratebug-viva/internal/gamerun"
)

type FolderChange struct {
	From   string
	Parent string
	Name   string
	Delete bool
}

func (w *Workspace) ChangeFolder(ctx context.Context, change FolderChange) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := gamerun.Check(); err != nil {
		return err
	}
	parent, err := destination(w.root, change.Parent)
	if err != nil {
		return err
	}
	if !change.Delete {
		if err := validateName(change.Name); err != nil {
			return err
		}
	}
	if change.From == "" && !change.Delete {
		return w.root.Mkdir(filepath.Join(parent, change.Name), 0o700)
	}
	from, err := destination(w.root, change.From)
	if err != nil {
		return err
	}
	if from == "." {
		return errors.New("the library root cannot be moved or removed")
	}
	tags, err := w.Tags()
	if err != nil {
		return err
	}
	if change.Delete {
		return w.removeFolder(ctx, from, tags)
	}
	to := filepath.Join(parent, change.Name)
	sourceKey, targetKey := EntryKey("", from), EntryKey("", to)
	separator := string(filepath.Separator)
	if targetKey == sourceKey || strings.HasPrefix(targetKey, sourceKey+separator) {
		return errors.New("choose a folder outside the one you're moving")
	}
	if _, err := w.root.Lstat(to); err == nil {
		return fmt.Errorf("folder %q already exists", to)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for key, value := range tags {
		if suffix, ok := strings.CutPrefix(key, sourceKey+separator); ok {
			delete(tags, key)
			tags[filepath.Join(targetKey, suffix)] = value
		}
	}
	if err := w.root.Rename(from, to); err != nil {
		return err
	}
	if err := w.saveTags(tags); err != nil {
		return errors.Join(err, w.root.Rename(to, from))
	}
	return nil
}

// removeFolder verifies the whole tree before sending it to the Recycle Bin
// or copying it to recovery storage.
func (w *Workspace) removeFolder(ctx context.Context, from string, tags map[string]string) error {
	prefix := EntryKey("", from) + string(filepath.Separator)
	for key := range tags {
		if strings.HasPrefix(key, prefix) {
			delete(tags, key)
		}
	}
	var dirs, files []string
	err := fs.WalkDir(w.root.FS(), filepath.ToSlash(from), func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		path = filepath.FromSlash(path)
		if entry.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%q is not a regular file", path)
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		return err
	}
	if RecycleBin != nil {
		if err := w.recycle(ctx, []string{from}); err != nil {
			return err
		}
		return w.saveTags(tags)
	}
	recovery, err := w.recovery()
	if err != nil {
		return err
	}
	base := filepath.Join(recovery, "removed-folder-"+rand.Text(), filepath.Base(from))
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		relative, err := filepath.Rel(from, file)
		if err != nil {
			return err
		}
		if err := w.copyFileToStorage(file, filepath.Join(base, relative)); err != nil {
			return err
		}
	}
	for _, file := range files {
		if err := w.root.Remove(file); err != nil {
			return err
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, dir := range dirs {
		if err := w.root.Remove(dir); err != nil {
			return err
		}
	}
	return w.saveTags(tags)
}
