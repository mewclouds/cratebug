package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cratebug-viva/internal/secret"
	"cratebug-viva/internal/urlscheme"

	vapp "github.com/vivaui/viva/app"
)

type nexusMockAPI struct {
	server       *httptest.Server
	files        *httptest.Server
	premium      bool
	adultMod     bool
	prefsAdult   bool
	sawLinkKey   string
	filePayload  []byte
	validateHits int
}

func newNexusMockAPI(t *testing.T, premium bool) *nexusMockAPI {
	t.Helper()
	mock := &nexusMockAPI{premium: premium, prefsAdult: true}
	zipPath := filepath.Join(t.TempDir(), "cool-mod.zip")
	writeZip(t, zipPath, map[string]string{"cool.pak": strings.Repeat("pak-data-", 64)})
	payload, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	mock.filePayload = payload
	mock.files = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(mock.filePayload)
	}))
	t.Cleanup(mock.files.Close)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/users/validate.json"):
			mock.validateHits++
			fmt.Fprintf(w, `{"user_id":7,"name":"TestUser","is_premium":%t}`, mock.premium)
		case strings.HasSuffix(r.URL.Path, "/download_link.json"):
			mock.sawLinkKey = r.URL.Query().Get("key")
			fmt.Fprintf(w, `[{"URI":%q}]`, mock.files.URL+"/cool-mod.zip")
		case strings.Contains(r.URL.Path, "/files/34.json"):
			fmt.Fprintf(w, `{"file_id":34,"name":"Cool Mod File","file_name":"cool-mod.zip","version":"1.2","mod_version":"2.0","size":%d,"size_kb":%d,"size_in_bytes":%d,"category_name":"MAIN","is_primary":true}`,
				len(mock.filePayload), len(mock.filePayload)/1024+1, len(mock.filePayload))
		case strings.Contains(r.URL.Path, "/mods/12.json"):
			fmt.Fprint(w, `{"name":"Cool Mod","summary":"s","version":"2.0","author":"Author","mod_id":12,"contains_adult_content":false}`)
		case r.URL.Path == "/v2/graphql":
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), "preferences") {
				fmt.Fprintf(w, `{"data":{"preferences":{"adult":%t,"isBlockingContent":false}}}`, mock.prefsAdult)
			} else {
				fmt.Fprintf(w, `{"data":{"legacyModsByDomain":{"nodes":[{"modId":12,"adult":%t,"adultContent":%t}]}}}`, mock.adultMod, mock.adultMod)
			}
		default:
			w.WriteHeader(404)
		}
	})
	mock.server = httptest.NewServer(mux)
	t.Cleanup(mock.server.Close)
	return mock
}

func nexusTestApp(t *testing.T, premium bool) (*app, *vapp.Driver, *nexusMockAPI) {
	t.Helper()
	a, driver := open(t)
	mock := newNexusMockAPI(t, premium)
	a.nexusSecret = secret.NewPlainStore(filepath.Join(t.TempDir(), "nexus.key"), []byte("test-entropy"))
	a.nexusProtocol = urlscheme.NewForTest(urlscheme.SchemeNXM, `C:\Apps\Cratebug\Cratebug.exe`, nil)
	a.nexusAllowAuto = false
	a.nexusBaseURL = mock.server.URL
	a.nexusHTTPClient = mock.files.Client()
	a.nexusClient = nil
	return a, driver, mock
}

func TestNexusLinkSecretsStayOutOfDialogState(t *testing.T) {
	a, _, _ := nexusTestApp(t, false)
	a.receiveNexusURL("nxm://marvelrivals/mods/12/files/34?key=SENTINEL&expires=SENTINEL")
	if a.nexusPending == nil {
		t.Fatal("pending link not stored")
	}
	secrets, ok := a.peekLinkSecrets(12, 34)
	if !ok || secrets.Key != "SENTINEL" {
		t.Fatalf("secrets = %+v, %v", secrets, ok)
	}
	if err := a.nexusSecret.Set("test-key"); err != nil {
		t.Fatal(err)
	}
	result, err := a.runNexusTask(context.Background(), &nexusTask{kind: nexusTaskResolve, req: *a.nexusPending})
	if err != nil {
		t.Fatal(err)
	}
	if result.link.ModName != "Cool Mod" || result.link.FileName != "Cool Mod File" {
		t.Fatalf("link = %+v", result.link)
	}
	if strings.Contains(fmt.Sprintf("%+v", result.link), "SENTINEL") {
		t.Fatal("resolved link leaked signing secrets")
	}
	if result.link.NeedsWebsite {
		t.Fatal("free user with signed secrets marked needs-website")
	}
}

func TestNexusResolveWithoutKeyNeedsAccount(t *testing.T) {
	a, _, _ := nexusTestApp(t, true)
	a.receiveNexusURL("nxm://marvelrivals/mods/12/files/34")
	result, err := a.runNexusTask(context.Background(), &nexusTask{kind: nexusTaskResolve, req: *a.nexusPending})
	if err != nil {
		t.Fatal(err)
	}
	if !result.link.NeedsAccount {
		t.Fatalf("link = %+v, want NeedsAccount", result.link)
	}
}

func TestNexusResolveFreeUserWithoutSecretsNeedsWebsite(t *testing.T) {
	a, _, _ := nexusTestApp(t, false)
	if err := a.nexusSecret.Set("test-key"); err != nil {
		t.Fatal(err)
	}
	a.receiveNexusURL("nxm://marvelrivals/mods/12/files/34")
	result, err := a.runNexusTask(context.Background(), &nexusTask{kind: nexusTaskResolve, req: *a.nexusPending})
	if err != nil {
		t.Fatal(err)
	}
	if !result.link.NeedsWebsite {
		t.Fatalf("link = %+v, want NeedsWebsite", result.link)
	}
}

func TestNexusAutoRegisterAllowed(t *testing.T) {
	stable := filepath.Join("C:", "Apps", "Cratebug", "cratebug.exe")
	if !autoRegisterAllowed(false, stable) {
		t.Fatal("stable install path blocked")
	}
	if autoRegisterAllowed(false, filepath.Join("C:", "tmp", "cratebug.test.exe")) {
		t.Fatal("test binary allowed")
	}
	if autoRegisterAllowed(true, stable) {
		t.Fatal("headless run allowed")
	}
	if autoRegisterAllowed(false, "") {
		t.Fatal("empty exe allowed")
	}
	tempExe := filepath.Join(t.TempDir(), "cratebug.exe")
	if autoRegisterAllowed(false, tempExe) {
		t.Fatal("temp-dir executable allowed")
	}
	if nexusAutoRegisterAllowed() {
		t.Fatal("the test binary itself must not auto-register")
	}
}

func TestNexusAutoClaimsHandlerAtStartup(t *testing.T) {
	a, _, _ := nexusTestApp(t, true)
	a.nexusAllowAuto = true
	a.ensureNexusProtocol()
	if state, _ := a.nexusProtocolStatus(); state.Ownership != "self" {
		t.Fatalf("after automatic claim: %+v, want self", state)
	}
}

func TestNexusWrongGameLinkIgnored(t *testing.T) {
	a, _, _ := nexusTestApp(t, true)
	a.receiveNexusURL("nxm://fallout4/mods/12/files/34?key=x&expires=1")
	if a.nexusPending != nil {
		t.Fatal("wrong-game link stored")
	}
}

func TestNexusDownloadInstallsThroughReview(t *testing.T) {
	a, driver, mock := nexusTestApp(t, true)
	loadFixtureLibrary(t, a)
	if err := a.nexusSecret.Set("test-key"); err != nil {
		t.Fatal(err)
	}
	a.receiveNexusURL("nxm://marvelrivals/mods/12/files/34?key=SENTINEL&expires=999")
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	awaitWorkspace(t, driver, func() bool {
		return a.nexusDlg != nil && !a.nexusDlg.resolving && a.nexusDlg.link.ModName == "Cool Mod"
	})
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !shows(driver, "Cool Mod") || !shows(driver, "Download & install") {
		t.Fatalf("nexus dialog missing; labels: %v", driver.Snapshot().Labels)
	}

	beforeDownloads := map[string]bool{}
	if entries, err := filepath.Glob(filepath.Join(os.TempDir(), "cratebug-nexus-download-*", "cool-mod.zip")); err == nil {
		for _, entry := range entries {
			beforeDownloads[entry] = true
		}
	}
	click(t, driver, "Download & install")
	awaitWorkspace(t, driver, func() bool {
		return a.op != nil && a.op.Phase == phaseReview
	})
	if mock.sawLinkKey != "SENTINEL" {
		t.Fatalf("download_link key = %q, want the signed key", mock.sawLinkKey)
	}
	var downloaded string
	if entries, err := filepath.Glob(filepath.Join(os.TempDir(), "cratebug-nexus-download-*", "cool-mod.zip")); err == nil {
		for _, entry := range entries {
			if !beforeDownloads[entry] {
				downloaded = entry
			}
		}
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "Install")
	awaitWorkspace(t, driver, func() bool {
		return a.op != nil && a.op.Phase == phaseFinished && a.op.Failure == ""
	})
	if downloaded != "" {
		if _, err := os.Stat(downloaded); !os.IsNotExist(err) {
			t.Fatalf("downloaded temp file still exists: %q (%v)", downloaded, err)
		}
	}
	found := false
	_ = filepath.Walk(a.location.Path, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && info.Name() == "cool.pak" {
			found = true
		}
		return nil
	})
	if !found {
		t.Fatalf("cool.pak not installed under %q", a.location.Path)
	}
}

func TestNexusSettingsConnectAndRegisterInDev(t *testing.T) {
	a, driver, _ := nexusTestApp(t, true)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "Settings")
	click(t, driver, "Nexus")
	if !shows(driver, "Nexus Mods") || !shows(driver, "Open Nexus downloads in Cratebug") {
		t.Fatalf("nexus settings missing; labels: %v", driver.Snapshot().Labels)
	}
	click(t, driver, "Nexus Mods API key")
	if err := driver.Type("test-key"); err != nil {
		t.Fatal(err)
	}
	a.nexusAllowAuto = false // dev build: manual toggle must still register
	click(t, driver, "Connect")
	awaitWorkspace(t, driver, func() bool { return a.nexusAccount.Verified })
	if a.nexusAccount.Name != "TestUser" || !a.nexusSecret.Configured() {
		t.Fatalf("account = %+v", a.nexusAccount)
	}
	if a.nexusKeyDraft != "" {
		t.Fatal("api key draft not cleared after connect")
	}

	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	click(t, driver, "Open Nexus downloads in Cratebug")
	awaitWorkspace(t, driver, func() bool { return a.nexusProto.Enabled })
	state, err := a.nexusProtocolStatus()
	if err != nil {
		t.Fatal(err)
	}
	if state.Ownership != "self" {
		t.Fatalf("protocol ownership = %+v, want self", state)
	}
}

func TestNexusProtocolRegisterAndUnregister(t *testing.T) {
	a, _, _ := nexusTestApp(t, true)
	// Takeover and displaced-owner restore are covered in the urlscheme
	// package tests against its memory hive.
	if err := a.registerNexusProtocol(false); err != nil {
		t.Fatal(err)
	}
	if state, _ := a.nexusProtocolStatus(); state.Ownership != "self" {
		t.Fatalf("after register: %+v", state)
	}
	if err := a.unregisterNexusProtocol(); err != nil {
		t.Fatal(err)
	}
	if state, _ := a.nexusProtocolStatus(); state.Ownership != "none" {
		t.Fatalf("after unregister: %+v, want none (no displaced owner recorded)", state)
	}
	if !a.nexusOptOut {
		t.Fatal("unregister did not persist the opt-out")
	}
}
