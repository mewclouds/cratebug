package workspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/mholt/archives"
)

// Supported archive wrappers around mod bundles. The bundles inside are
// still only .pak/.utoc/.ucas (see bundleExtension).
var archiveExtensions = []string{
	".zip",
	".7z",
	".rar",
	".tar",
	".tar.gz",
	".tgz",
	".tar.bz2",
	".tbz2",
	".tar.xz",
	".txz",
	".tar.zst",
	".tzst",
}

func isArchiveFile(name string) bool {
	lower := strings.ToLower(name)
	for _, extension := range archiveExtensions {
		if strings.HasSuffix(lower, extension) {
			return true
		}
	}
	return false
}

var errArchiveMemberFound = errors.New("archive member found")

// eachArchiveFile calls handle for every regular file entry in the
// archive at archivePath, with the entry's cleaned forward-slash path.
// Links and traversal paths are rejected before handle runs.
func eachArchiveFile(ctx context.Context, archivePath string, handle func(cleaned string, entry archives.FileInfo) error) (err error) {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, file.Close())
	}()
	format, reader, err := archives.Identify(ctx, archivePath, file)
	if err != nil {
		return err
	}
	extractor, ok := format.(archives.Extractor)
	if !ok {
		return fmt.Errorf("archive format for %q does not support extraction", archivePath)
	}
	return extractor.Extract(ctx, reader, func(ctx context.Context, entry archives.FileInfo) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		name := entry.NameInArchive
		if name == "" {
			name = entry.Name()
		}
		if entry.Mode()&fs.ModeSymlink != 0 || entry.LinkTarget != "" {
			return fmt.Errorf("archive entry %q contains an unsafe link", name)
		}
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("archive entry %q is not a regular file", name)
		}
		cleaned, err := cleanArchiveEntry(name)
		if err != nil {
			return err
		}
		return handle(cleaned, entry)
	})
}

func cleanArchiveEntry(name string) (string, error) {
	cleaned := path.Clean(strings.ReplaceAll(name, "\\", "/"))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") ||
		path.IsAbs(cleaned) || strings.Contains(cleaned, ":") || !fs.ValidPath(cleaned) {
		return "", fmt.Errorf("unsafe path in archive: %q", name)
	}
	return cleaned, nil
}

// readArchiveMember copies one entry (identified by its cleaned path
// from eachArchiveFile) to dst and reports the bytes written.
func readArchiveMember(ctx context.Context, archivePath, member string, dst io.Writer) (int64, error) {
	var written int64
	found := false
	err := eachArchiveFile(ctx, archivePath, func(cleaned string, entry archives.FileInfo) error {
		if cleaned != member {
			return nil
		}
		reader, err := entry.Open()
		if err != nil {
			return err
		}
		written, err = io.Copy(dst, installReader{ctx, reader})
		closeErr := reader.Close()
		found = true
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		return errArchiveMemberFound
	})
	if found && errors.Is(err, errArchiveMemberFound) {
		return written, nil
	}
	if err != nil {
		return written, err
	}
	return written, fmt.Errorf("archive entry %q not found in %q", member, archivePath)
}
