package workspace

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"cratebug-viva/internal/gamerun"
)

// RecycleBin is nil on platforms where Cratebug uses its recovery folder.
// Tests substitute a fixture handler and never use the real bin.
var RecycleBin func([]string) error

func (w *Workspace) recycle(ctx context.Context, relativePaths []string) error {
	paths := make([]string, 0, len(relativePaths))
	for _, relative := range relativePaths {
		if !filepath.IsLocal(relative) || filepath.Clean(relative) == "." {
			return fs.ErrInvalid
		}
		if err := physicalDir(w.root, filepath.Dir(relative)); err != nil {
			return err
		}
		entry, err := w.root.Lstat(relative)
		if err != nil {
			return err
		}
		if !entry.Mode().IsRegular() && !entry.IsDir() {
			return errors.New("only regular files and folders can be sent to the Recycle Bin")
		}
		path := filepath.Join(w.root.Name(), relative)
		actual, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !os.SameFile(entry, actual) {
			return errors.New("the library folder changed before deletion")
		}
		paths = append(paths, path)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := gamerun.Check(); err != nil {
		return err
	}
	return RecycleBin(paths)
}
