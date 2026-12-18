package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

type e2e struct {
	t *testing.T
	a *app
	*headless.Session
}

func newE2E(t *testing.T) *e2e {
	t.Helper()
	isolateSettings(t)
	settings, err := settingsPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := saveSettings(settingsFile{Version: settingsVersion, Preferences: &savedPreferences{ReduceMotion: true, ConfirmationDelay: true}}); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(filepath.Dir(settings), "character-ids.json")
	data := fmt.Sprintf(`{"fetchedAt":%q,"characterNames":{"1054":"Phoenix"},"skins":{"1054301":{"characterID":"1054","skinName":"Ice Phoenix"}}}`, time.Now().Format(time.RFC3339Nano))
	if err := os.WriteFile(cache, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return reopenE2E(t)
}

func reopenE2E(t *testing.T) *e2e {
	t.Helper()
	a := newApp()
	a.settingsTab = settingsLibrary
	session, err := headless.Open(ui.Configure(ui.NewPage(a.pageConfig()), config(a)), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	return &e2e{t, a, session}
}

func (e *e2e) check(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}
func (e *e2e) click(name string)     { e.t.Helper(); e.check(e.ClickLabel(name)) }
func (e *e2e) expect(args ...string) { e.t.Helper(); e.check(e.Expect(args...)) }
func (e *e2e) wait(text string)      { e.t.Helper(); e.expect("text", text, "within", "15000") }
func (e *e2e) layout()               { e.t.Helper(); e.expect("layout", "clean"); e.expect("named") }

func (e *e2e) browse(path string) {
	e.t.Helper()
	e.click("Settings")
	e.check(e.Driver().QueueOpenDirectory(path, nil))
	e.click("Browse…")
}

func (e *e2e) browseTemp() string {
	e.t.Helper()
	dir := e.t.TempDir()
	e.browse(dir)
	e.ready()
	return dir
}

func (e *e2e) ready() {
	e.t.Helper()
	awaitWorkspace(e.t, e.Driver(), func() bool { return e.a.location.ready() && e.a.workTask == nil })
}

func (e *e2e) pick(paths ...string) {
	e.t.Helper()
	var result error
	if len(paths) == 0 {
		result = vapp.ErrCanceled
	}
	e.check(e.Driver().QueueOpenFiles(paths, result))
	e.click("Install mods…")
}

func (e *e2e) input(name, value string) {
	e.t.Helper()
	e.click("textfield:" + name)
	e.check(e.Keys("cmd+a"))
	e.check(e.Type(value))
}

func (e *e2e) apply(button string) {
	e.t.Helper()
	e.click(button)
	e.wait("Changes applied")
	e.ready()
	e.click("Done")
}

func testPakvalsFixtures(t *testing.T) string {
	t.Helper()
	root := os.Getenv("PAKVALS_FIXTURES")
	if root == "" || os.Getenv("PAKVALS_EXE") == "" {
		t.Skip("set PAKVALS_EXE and PAKVALS_FIXTURES")
	}
	return root
}

func fixtureFiles(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var result []string
	for _, entry := range entries {
		if slices.Contains([]string{".pak", ".utoc", ".ucas"}, filepath.Ext(entry.Name())) {
			result = append(result, filepath.Join(folder, entry.Name()))
		}
	}
	return result
}

func TestE2EReadOnlyLibrary(t *testing.T) {
	root := testPakvalsFixtures(t)
	e := newE2E(t)
	e.browse(root)
	e.ready()
	if len(e.a.mods) != 12 {
		t.Fatalf("got %d bundles, want 12 (the ambiguous fixture splits into two entries)", len(e.a.mods))
	}
	e.expect("exists", "Install mods…")
	e.layout()
	statuses := map[string]string{
		"01-complete": "", "02-missing-ucas": "Missing files: UCAS", "03-missing-utoc": "Missing files: UTOC",
		"04-missing-pak": "Missing files: PAK", "05-pak-only": "Unknown mod format", "06-utoc-only": "Missing files: PAK, UCAS",
		"07-disabled": "", "08-ambiguous": "Several PAK files", "09-classic": "", "10-encrypted": "", "11-corrupt": "Pakvals couldn't read",
	}
	for _, mod := range e.a.mods {
		entry := e.a.entries[mod.ID]
		issue, found := statuses[entry.Folder]
		if !found || (issue == "" && mod.InspectionIssue != "") || !strings.Contains(mod.InspectionIssue, issue) {
			t.Errorf("%s: unexpected warning %q", entry.Folder, mod.InspectionIssue)
		}
		if entry.Folder == "09-classic" && (!mod.Classic || mod.Category != "Audio") {
			t.Error("classic PAK was not classified as Audio")
		}
		if entry.Folder == "07-disabled" && mod.Enabled {
			t.Error("disabled IoStore was shown as enabled")
		}
	}
	if t.Failed() {
		return
	}
	e.input("Search mods", "Ice Phoenix")
	e.wait("6 results")
	e.expect("text", "Phoenix · Ice Phoenix")
	e.check(e.Keys("esc"))
	e.click("Conflicts")
	e.expect("text", "3 mods in 1 conflict group")
	e.expect("text", "Cratebug couldn't fully check")
	e.layout()
	e.check(e.Resize(920, 620))
	e.layout()
	e.click("Rescan")
	e.ready()
	e.expect("text", "3 mods in 1 conflict group")
	t.Log("12 mod bundles (ambiguous split in two): complete, classic, disabled, encrypted input, ambiguous, corrupt, PAK-only and four missing-sidecar combinations; search, conflict coverage, rescan, both sizes")
}

func TestE2EOpenFailuresAndRetry(t *testing.T) {
	root := testPakvalsFixtures(t)
	executable := os.Getenv("PAKVALS_EXE")
	e := newE2E(t)
	e.browse(t.TempDir())
	e.wait("Your library is empty")
	e.browse(filepath.Join(t.TempDir(), "no such folder"))
	e.wait("the mod folder no longer exists")
	e.check(e.Resize(920, 620))
	e.layout()
	wrong := filepath.Join(t.TempDir(), "not a directory.txt")
	if err := os.WriteFile(wrong, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.browse(wrong)
	e.wait("is not a folder")
	t.Setenv("PAKVALS_EXE", filepath.Join(t.TempDir(), "missing-pakvals"))
	// Scan a fresh copy: the shared in-process inspect cache would otherwise
	// serve this fixture from an earlier test without starting a worker.
	copied := t.TempDir()
	for _, file := range fixtureFiles(t, filepath.Join(root, "01-complete")) {
		copyBundleFile(t, file, filepath.Join(copied, filepath.Base(file)))
	}
	e.browse(copied)
	// A missing worker degrades to filename-only discovery instead of
	// failing the whole library; fixing the path and rescanning recovers.
	e.wait("Cratebug couldn't find Pakvals")
	e.ready()
	if len(e.a.mods) != 1 {
		t.Fatalf("degraded scan: %d mods, want 1", len(e.a.mods))
	}
	e.layout()
	t.Setenv("PAKVALS_EXE", executable)
	e.click("Rescan")
	e.wait("Phoenix · Ice Phoenix")
	e.ready()
	t.Log("empty folder, missing folder, non-folder, missing Pakvals degrades then recovers on rescan")
}

func TestE2EInstallReviewAndEdit(t *testing.T) {
	root := testPakvalsFixtures(t)
	e := newE2E(t)
	e.browseTemp()
	flaro := fixtureFiles(t, filepath.Join(root, "01-complete"))
	if len(flaro) != 3 {
		t.Fatal(flaro)
	}
	e.pick()
	e.expect("absent", "Cancel")
	e.expect("no-text", "Could not choose mod files")
	e.pick(fixtureFiles(t, filepath.Join(root, "02-missing-ucas"))...)
	e.wait("0 ready · 1 skipped")
	e.expect("text", "Missing files")
	e.expect("state", "Install", "disabled")
	e.click("Cancel")
	e.pick(flaro...)
	e.wait("1 ready")
	e.expect("text", "Phoenix · Ice Phoenix · Mesh")
	e.click("Cancel")
	if len(e.a.mods) != 0 {
		t.Fatal("cancelled install added files")
	}
	hash := fileDigest(t, flaro[0])
	accepted, err := e.Drop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: 700, Y: 410, Paths: flaro})
	e.check(err)
	if !accepted {
		t.Fatal("library did not accept file drop")
	}
	e.wait("1 ready")
	e.layout()
	e.apply("Install")
	if digest := fileDigest(t, flaro[0]); digest != hash {
		t.Fatal("install changed the source")
	}
	e.pick(flaro...)
	e.wait("Name already in use")
	e.expect("state", "Install", "disabled")
	e.click("Cancel")

	name := e.a.mods[0].Name
	e.click("Actions for " + name)
	e.click("Rename…")
	e.input("Mod name", "Phoenix 雪")
	e.input("Priority", "3")
	e.input("Tags", "Favorites, QA")
	e.click("Review changes")
	e.wait("Rename to Phoenix 雪 · Priority 1 to 3 · Tags: Favorites, QA")
	e.apply("Apply changes")
	item := e.a.mods[0]
	entry := e.a.entries[item.ID]
	if item.Name != "Phoenix 雪" || item.Priority != 3 || item.Tags != "Favorites, QA" || entry.Name != "Phoenix 雪_999999999_P" || len(entry.Files) != 3 {
		t.Fatalf("rename, priority or tags mismatch: %+v (%+v)", item, entry)
	}
	e = reopenE2E(t)
	e.ready()
	e.click("Library")
	if e.a.mods[0].Name != item.Name || e.a.mods[0].Tags != item.Tags {
		t.Fatal("library settings did not survive restart")
	}
	e.click("Actions for Phoenix 雪")
	e.click("Disable mod…")
	path := e.a.entries[e.a.mods[0].ID].Files[0]
	if err := os.Chtimes(path, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	e.click("Apply changes")
	e.wait("changed since review")
	e.ready()
	e.click("Done")
	if !e.a.mods[0].Enabled {
		t.Fatal("stale review applied a disable")
	}
	bad := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(bad, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.pick(bad)
	e.wait("not a valid ZIP file")
	e.click("Done")
	if len(e.a.mods) != 1 {
		t.Fatal("corrupt ZIP altered the library")
	}
	t.Log("cancelled picker, incomplete/duplicate install review, cancel review, drop-to-install, source digest, Unicode rename, priority and tags across restart, stale review, corrupt ZIP")
}

func TestE2EWorkspaceFoldersAndSafety(t *testing.T) {
	root := testPakvalsFixtures(t)
	e := newE2E(t)
	e.browseTemp()
	classic := fixtureFiles(t, filepath.Join(root, "09-classic"))
	addFolder := func(name string) {
		t.Helper()
		e.click("New folder")
		e.input("Folder name", name)
		e.click("Apply")
		e.wait(name)
		e.ready()
	}
	addFolder("Archive")
	e.click("Archive")
	e.pick(classic...)
	e.wait("1 ready")
	e.apply("Install")
	e.check(e.RightClickLabel("Archive"))
	e.click("Rename folder")
	e.input("Folder name", "Archive 雪")
	e.click("Apply")
	e.wait("Archive 雪")
	e.ready()
	if len(e.a.mods) != 1 || e.a.entries[e.a.mods[0].ID].Folder != "Archive 雪" {
		t.Fatal("folder rename did not carry the mod")
	}

	e.check(e.RightClickLabel("Archive 雪"))
	e.click("Delete folder")
	e.expect("state", "Delete", "disabled")
	e.click("I reviewed the folder and its contents.")
	e.expect("state", "Delete", "disabled")
	e.check(e.Advance(3100 * time.Millisecond))
	e.click("Delete")
	awaitWorkspace(t, e.Driver(), func() bool { return e.a.location.ready() && e.a.workTask == nil && len(e.a.mods) == 0 })
	settingsPathForTest, pathErr := settingsPath()
	if pathErr != nil {
		t.Fatal(pathErr)
	}
	recovered, err := filepath.Glob(filepath.Join(filepath.Dir(settingsPathForTest), "recovered", "removed-folder-*", "*", "*.pak"))
	e.check(err)
	if len(recovered) != 1 || fileDigest(t, recovered[0]) != fileDigest(t, classic[0]) {
		t.Fatalf("folder recovery did not preserve the installed copy: %v", recovered)
	}
	t.Log("folder create/rename, folder removal acknowledgement and delay, recovered file digest")
}

func TestE2EUserLibrary(t *testing.T) {
	root := testPakvalsFixtures(t)
	e := newE2E(t)
	libraryDir := t.TempDir()
	e.browse(libraryDir)
	e.ready()
	e.expect("exists", "Install mods…")
	flaro := fixtureFiles(t, filepath.Join(root, "01-complete"))
	e.pick(flaro...)
	e.wait("1 ready")
	e.apply("Install")
	if len(e.a.mods) != 1 || !e.a.mods[0].Enabled {
		t.Fatalf("installed mods: %+v", e.a.mods)
	}
	name := e.a.mods[0].Name
	e.click("Actions for " + name)
	e.click("Disable mod…")
	e.wait("1 ready")
	e.apply("Apply changes")
	if e.a.mods[0].Enabled {
		t.Fatal("disable did not persist")
	}
	if extension := filepath.Ext(e.a.entries[e.a.mods[0].ID].Pak); extension != ".pak_crateoff" {
		t.Fatalf("disabled PAK has extension %s", extension)
	}
	e.click("Actions for " + name)
	e.click("Delete mod…")
	e.click("I reviewed this mod for deletion.")
	advance(t, e.Driver(), 3100*time.Millisecond)
	e.apply("Delete")
	if len(e.a.mods) != 0 {
		t.Fatalf("bundle was not removed: %+v", e.a.mods)
	}
	recovered, err := filepath.Glob(filepath.Join(os.Getenv("LOCALAPPDATA"), "Cratebug", "recovered", "removed-*", "*"))
	if err != nil || len(recovered) != 3 {
		t.Fatalf("removed bundle was not recoverable: %v, %v", recovered, err)
	}
	t.Log("real library install, disable, and recoverable removal keep storage outside the library")
}

func fileDigest(t *testing.T, name string) string {
	t.Helper()
	file, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	_, copyErr := io.Copy(hash, file)
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		t.Fatalf("hash %q: %v, %v", name, copyErr, closeErr)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func TestE2ELibraryScale(t *testing.T) {
	testPakvalsFixtures(t)
	root := os.Getenv("PAKVALS_SCALE_FIXTURES")
	if root == "" {
		t.Skip("set PAKVALS_SCALE_FIXTURES to the 1,000-bundle benchmark library")
	}
	t.Run("medium-100", func(t *testing.T) {
		e := newE2E(t)
		e.browseTemp()
		started := time.Now()
		for _, offset := range []int{0, 500, 750} {
			count := 25
			if offset == 0 {
				count = 50
			}
			for number := offset + 1; number <= offset+count; number++ {
				folder := fmt.Sprintf("mod-%04d", number)
				to := filepath.Join(e.a.location.Path, folder)
				if err := os.Mkdir(to, 0o700); err != nil {
					t.Fatal(err)
				}
				for _, file := range fixtureFiles(t, filepath.Join(root, folder)) {
					copyBundleFile(t, file, filepath.Join(to, filepath.Base(file)))
				}
			}
		}
		t.Logf("prepared 100 independent copies in %v", time.Since(started).Round(time.Millisecond))
		e.click("Conflicts")
		started = time.Now()
		e.click("Rescan")
		e.ready()
		t.Logf("100-bundle launch/scan/rescan-to-ready: %v", time.Since(started).Round(time.Millisecond))
		if len(e.a.mods) != 100 {
			t.Fatalf("got %d bundles", len(e.a.mods))
		}
		e.expect("text", "100 mods in")
		e.layout()
		e.click("Library")
		e.click("Select all visible mods")
		e.expect("text", "100 selected")
		e.click("Actions")
		e.click("Disable mods…")
		e.wait("100 ready")
		e.click("Next")
		e.expect("text", "2 / 10")
		e.input("Search this list", "nothing matches")
		e.wait("No matching mods")
		e.click("Cancel")
		if slices.ContainsFunc(e.a.mods, func(item Mod) bool { return !item.Enabled }) {
			t.Fatal("cancelled bulk operation disabled mods")
		}
		e.click("Actions")
		e.click("Disable mods…")
		e.wait("100 ready")
		e.apply("Apply changes")
		if len(e.a.mods) != 100 || slices.ContainsFunc(e.a.mods, func(item Mod) bool { return item.Enabled || item.Conflict }) {
			t.Fatal("bulk disable did not persist or clear conflicts")
		}
		for _, entry := range e.a.entries {
			if filepath.Ext(entry.Pak) != ".pak_crateoff" {
				t.Fatalf("primary was not renamed: %s", entry.Pak)
			}
		}
		e.click("Conflicts")
		e.expect("text", "No conflicts found")
		e.check(e.Resize(920, 620))
		e.layout()
	})
	t.Run("large-1000", func(t *testing.T) {
		e := newE2E(t)
		started := time.Now()
		e.browse(root)
		e.ready()
		t.Logf("1,000-bundle browse-to-ready: %v", time.Since(started).Round(time.Millisecond))
		if len(e.a.mods) != 1000 {
			t.Fatalf("got %d bundles", len(e.a.mods))
		}
		e.layout()
		e.input("Search mods", "mod-1000")
		e.wait("1 result")
		if len(e.a.visible) != 1 {
			t.Fatalf("got %d folder matches", len(e.a.visible))
		}
		e.check(e.Keys("esc"))
		e.click("Conflicts")
		e.expect("text", "1000 mods in")
		e.layout()
		e.check(e.Resize(920, 620))
		e.layout()
		e.click("Rescan")
		e.ready()
		e.expect("text", "1000 mods in")
	})
}

func copyBundleFile(t *testing.T, source, destination string) {
	t.Helper()
	input, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil || closeErr != nil {
		t.Fatalf("copy %q: %v, %v", source, copyErr, closeErr)
	}
}
