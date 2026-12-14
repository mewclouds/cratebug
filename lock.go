package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// instanceLockFile is held for the whole process lifetime; the OS releases
// the lock when the process exits.
var instanceLockFile *os.File

// acquireInstanceLock takes the single-instance lock in the config folder.
// A second Cratebug process must not mutate the same library concurrently.
func acquireInstanceLock() error {
	settings, err := settingsPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(settings)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(dir, "cratebug.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := lockFile(file); err != nil {
		file.Close()
		return fmt.Errorf("Cratebug is already running: %w", err)
	}
	instanceLockFile = file
	return nil
}
