package main

import (
	"context"
	"os"
	"path/filepath"

	"cratebug-viva/internal/gamedetect"

	"github.com/vivaui/viva/ui"
)

type libraryLookup struct {
	launcher gamedetect.Launcher
	current  string
}

type librarySuggestion struct {
	path  string
	inUse bool
}

var detectModFolder = gamedetect.Find

func findModFolder(ctx context.Context, lookup *libraryLookup) (librarySuggestion, error) {
	if err := ctx.Err(); err != nil {
		return librarySuggestion{}, err
	}
	path, err := detectModFolder(lookup.launcher)
	if err != nil {
		return librarySuggestion{}, err
	}
	return librarySuggestion{path: path, inUse: lookup.current != "" && sameFolder(lookup.current, path)}, nil
}

func sameFolder(first, second string) bool {
	if filepath.Clean(first) == filepath.Clean(second) {
		return true
	}
	current, err := os.Stat(first)
	if err != nil {
		return false
	}
	detected, err := os.Stat(second)
	return err == nil && os.SameFile(current, detected)
}

func (a *app) findingLibrary(c ui.C) {
	if a.libraryLookup == nil {
		return
	}
	ui.Effect(c, a.findLibrary, a.libraryLookup)
	suggestion, err, done := a.findLibrary.Take()
	if !done {
		return
	}
	a.libraryLookup = nil
	if err != nil {
		a.prefs.LocationMessage = err.Error()
		return
	}
	a.librarySuggestion = suggestion
}

func (a *app) saveLibraryLauncher(launcher gamedetect.Launcher) {
	settings, err := loadSettings()
	if err == nil {
		settings.LibraryLauncher = launcher
		err = saveSettings(settings)
	}
	if err != nil {
		a.showError("Could not save the game launcher", err)
		return
	}
	a.libraryLauncher = launcher
	a.librarySuggestion, a.prefs.LocationMessage = librarySuggestion{}, ""
}
