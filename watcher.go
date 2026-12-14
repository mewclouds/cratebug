package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"cratebug-viva/internal/library"
)

// Suspend the watcher during scans and writes so it ignores Cratebug's own changes.
type watchKey struct {
	Path       string
	Generation int
	// Compare against the displayed library to catch changes before the watcher starts.
	Baseline string
}

// libraryBaseline fingerprints the displayed snapshot (entries plus folder
// paths) in exactly the format libraryFingerprint produces from Discover.
func (a *app) libraryBaseline() string {
	if a.baselineVersion == a.version && a.baselineCache != "" {
		return a.baselineCache
	}
	defer func() {
		a.baselineCache = a.libraryBaselineUncached()
		a.baselineVersion = a.version
	}()
	return a.baselineCache
}

func (a *app) libraryBaselineUncached() string {
	var fingerprint strings.Builder
	folders := make([]string, 0, len(a.folders.nodes))
	for _, node := range a.folders.nodes {
		var parts []string
		for current := node; current.ID != Root; {
			parts = append([]string{current.Name}, parts...)
			parent := a.folders.node(current.Parent)
			if parent == nil {
				break
			}
			current = *parent
		}
		folders = append(folders, strings.Join(parts, "/"))
	}
	sort.Strings(folders)
	for _, folder := range folders {
		fmt.Fprintf(&fingerprint, "dir:%s;", folder)
	}
	entries := make([]library.Entry, 0, len(a.entries))
	for _, entry := range a.entries {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Folder != entries[j].Folder {
			return entries[i].Folder < entries[j].Folder
		}
		if entries[i].Name != entries[j].Name {
			return entries[i].Name < entries[j].Name
		}
		return entries[i].Pak < entries[j].Pak
	})
	for _, entry := range entries {
		fmt.Fprintf(&fingerprint, "%s\x00%s\x00%s;", entry.Folder, entry.Name, entry.Revision)
	}
	return fingerprint.String()
}

func libraryFingerprint(ctx context.Context, root string) string {
	snapshot, err := library.Discover(ctx, root)
	if err != nil {
		return ""
	}
	folders := append([]string{}, snapshot.Folders...)
	sort.Strings(folders)
	var fingerprint strings.Builder
	for _, folder := range folders {
		fmt.Fprintf(&fingerprint, "dir:%s;", folder)
	}
	for _, entry := range snapshot.Entries {
		fmt.Fprintf(&fingerprint, "%s\x00%s\x00%s;", entry.Folder, entry.Name, entry.Revision)
	}
	return fingerprint.String()
}

// runWatch waits for filesystem events under the library root (inotify on
// Linux, ReadDirectoryChangesW on Windows, kqueue on macOS via fsnotify),
// debounces bursts, then reports the new fingerprint by completing. A slow
// safety poll covers changes made while the watcher was suspended (own
// operations and scans), when no events are being collected.
func runWatch(ctx context.Context, key watchKey) (string, error) {
	baseline := key.Baseline
	changed := func() (string, bool) {
		fingerprint := libraryFingerprint(ctx, key.Path)
		if fingerprint == baseline {
			return "", false
		}
		if fingerprint == "" {
			return "\x00invalid", true
		}
		return fingerprint, true
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return pollWatch(ctx, key.Path, changed)
	}
	defer watcher.Close()
	if err := addWatchDirs(watcher, key.Path); err != nil {
		return pollWatch(ctx, key.Path, changed)
	}
	safety := time.NewTicker(10 * time.Second)
	defer safety.Stop()
	var debounce *time.Timer
	var debounceC <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-safety.C:
			if fingerprint, ok := changed(); ok {
				return fingerprint, nil
			}
		case event, ok := <-watcher.Events:
			if !ok {
				return pollWatch(ctx, key.Path, changed)
			}
			if event.Op&fsnotify.Chmod != 0 && event.Op&^(fsnotify.Chmod) == 0 {
				continue
			}
			if event.Op&fsnotify.Create != 0 {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					_ = watcher.Add(event.Name)
				}
			}
			if debounce == nil {
				debounce = time.NewTimer(300 * time.Millisecond)
			} else {
				debounce.Reset(300 * time.Millisecond)
			}
			debounceC = debounce.C
		case <-debounceC:
			debounceC = nil
			if fingerprint, ok := changed(); ok {
				return fingerprint, nil
			}
		}
	}
}

func pollWatch(ctx context.Context, root string, changed func() (string, bool)) (string, error) {
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-ticker.C:
			if fingerprint, ok := changed(); ok {
				return fingerprint, nil
			}
		}
	}
}

func addWatchDirs(watcher *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return watcher.Add(path)
		}
		return nil
	})
}
