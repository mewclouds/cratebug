package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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

// Scan and Discover both retain discovery order and native folder paths.
func snapshotFingerprint(snapshot library.Snapshot) string {
	var fingerprint strings.Builder
	for _, folder := range snapshot.Folders {
		fmt.Fprintf(&fingerprint, "dir:%s;", folder)
	}
	for _, entry := range snapshot.Entries {
		fmt.Fprintf(&fingerprint, "%s\x00%s\x00%s;", entry.Folder, entry.Name, entry.Revision)
	}
	return fingerprint.String()
}

// runWatch waits for filesystem events under the library root (inotify on
// Linux, ReadDirectoryChangesW on Windows, kqueue on macOS via fsnotify),
// debounces bursts, then completes when it detects a change. One startup
// check after watches are attached catches changes made while the watcher
// was suspended (own operations and scans) without periodic idle polling.
func runWatch(ctx context.Context, key watchKey) (bool, error) {
	changed := func() bool {
		snapshot, err := library.Discover(ctx, key.Path)
		return err != nil || snapshotFingerprint(snapshot) != key.Baseline
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return pollWatch(ctx, changed)
	}
	defer watcher.Close()
	if err := addWatchDirs(watcher, key.Path); err != nil {
		return pollWatch(ctx, changed)
	}
	if changed() {
		return true, nil
	}
	var debounce *time.Timer
	var debounceC <-chan time.Time
	armDebounce := func() {
		if debounce == nil {
			debounce = time.NewTimer(300 * time.Millisecond)
		} else {
			debounce.Reset(300 * time.Millisecond)
		}
		debounceC = debounce.C
	}
	defer func() {
		if debounce != nil {
			debounce.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case event, ok := <-watcher.Events:
			if !ok {
				return pollWatch(ctx, changed)
			}
			if event.Op&fsnotify.Chmod != 0 && event.Op&^(fsnotify.Chmod) == 0 {
				continue
			}
			if event.Op&fsnotify.Create != 0 {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					_ = addWatchDirs(watcher, event.Name)
				}
			}
			armDebounce()
		case _, ok := <-watcher.Errors:
			if !ok {
				return pollWatch(ctx, changed)
			}
			armDebounce()
		case <-debounceC:
			debounceC = nil
			if changed() {
				return true, nil
			}
		}
	}
}

func pollWatch(ctx context.Context, changed func() bool) (bool, error) {
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-ticker.C:
			if changed() {
				return true, nil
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
