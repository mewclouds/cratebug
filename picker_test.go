package main

import (
	"testing"

	vapp "github.com/vivaui/viva/app"
)

func TestNativePickersCanRepaint(t *testing.T) {
	t.Run("install", func(t *testing.T) {
		e := newE2E(t)
		e.browseTemp()
		original := openModFiles
		t.Cleanup(func() { openModFiles = original })
		calls := 0
		openModFiles = func(vapp.OpenFileOptions) ([]string, error) {
			calls++
			if calls != 1 {
				t.Fatal("install picker reopened during its own repaint")
			}
			// A Windows modal picker can deliver a repaint before returning.
			e.check(e.Frame())
			return nil, vapp.ErrCanceled
		}
		e.click("Install mods…")
		if calls != 1 || e.a.op != nil {
			t.Fatalf("picker calls = %d; install review open = %v", calls, e.a.op != nil)
		}
	})

	t.Run("browse", func(t *testing.T) {
		e := newE2E(t)
		folder := t.TempDir()
		original := openModDirectory
		t.Cleanup(func() { openModDirectory = original })
		calls := 0
		openModDirectory = func(vapp.OpenDirectoryOptions) (string, error) {
			calls++
			if calls != 1 {
				t.Fatal("folder picker reopened during its own repaint")
			}
			e.check(e.Frame())
			return folder, nil
		}
		e.click("Settings")
		e.click("Browse…")
		e.ready()
		if calls != 1 || e.a.location.Path != folder {
			t.Fatalf("picker calls = %d; selected folder = %q", calls, e.a.location.Path)
		}
	})
}
