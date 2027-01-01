package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"cratebug-viva/icons"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// appVersion is stamped from the release tag by the Release workflow.
// This value serves local builds only.
const (
	appVersion      = "0.1.6"
	updateOwner     = "mewclouds"
	updateRepo      = "cratebug"
	updateCountdown = 5 * time.Second
	updatePrefix    = "cratebug-update-"
	updatePayload   = "payload"
	newSuffix       = ".cratebug-new"
	oldSuffix       = ".cratebug-old"
	relaunchFlag    = "--updated"
)

// Tests replace these; none of them may run in a test.
var (
	fetchRelease = func(ctx context.Context) (updateResult, error) {
		return latestGitHubRelease(ctx, "https://api.github.com/repos/"+updateOwner+"/"+updateRepo+"/releases/latest")
	}
	downloadUpdate = stageUpdate
	applyUpdate    = swapAndRelaunch
	exitApp        = os.Exit
)

type updatePhase int

const (
	updateIdle updatePhase = iota
	updateChecking
	updateAvailable
	updateDownloading
	updateReady
)

type updateRequest struct {
	Kind   updatePhase
	Serial int
	URL    string
}

type updateResult struct {
	Version string
	URL     string
	Size    int64
	Staging string
}

// updater is the state behind the sidebar's update control.
type updater struct {
	effect    *ui.EffectState[updateResult, updateRequest]
	key       updateRequest
	phase     updatePhase
	version   string
	url       string
	size      int64
	received  atomic.Int64
	staging   string
	countdown time.Duration
	clock     time.Duration
	manual    bool
}

func newUpdate(progress *atomic.Int64) *ui.EffectState[updateResult, updateRequest] {
	return ui.NewEffectKeyed[updateResult, updateRequest](func(ctx context.Context, request updateRequest) (updateResult, error) {
		if request.Kind == updateDownloading {
			staging, err := downloadUpdate(ctx, request.URL, progress)
			return updateResult{Staging: staging}, err
		}
		return fetchRelease(ctx)
	})
}

// busy reports work that a restart would interrupt.
func (a *app) busy() bool {
	return a.op != nil || a.workTask != nil || a.location.loading()
}

// updating runs the check or download in the background, then the restart countdown.
func (a *app) updating(c ui.C) {
	ui.Effect(c, a.update.effect, a.update.key)
	result, err, done := a.update.effect.Take()
	if done && a.update.key.Kind == updateDownloading {
		if err != nil {
			a.update.phase = updateAvailable
			a.showError("Could not download the update", err)
		} else {
			a.update.phase, a.update.staging, a.update.countdown, a.update.clock = updateReady, result.Staging, updateCountdown, c.Canvas().Now()
			a.toaster.Show("Updating Cratebug", "Restarting…", ui.ToastInfo)
		}
	} else if done {
		a.update.phase = updateIdle
		switch {
		case err != nil && a.update.manual:
			a.showError("Could not check for updates", err)
		case err == nil && result.Version != "":
			a.update.phase, a.update.version, a.update.url, a.update.size = updateAvailable, result.Version, result.URL, result.Size
		case err == nil && a.update.manual:
			a.toaster.Show("Cratebug is up to date", "", ui.ToastSuccess)
		}
		a.update.manual = false
	}
	if a.update.phase == updateDownloading {
		c.Canvas().RequestFrameIn(100 * time.Millisecond)
	}
	if a.update.phase != updateReady {
		return
	}
	now := c.Canvas().Now()
	if a.busy() {
		a.update.clock = now
		return
	}
	a.update.countdown -= now - a.update.clock
	a.update.clock = now
	if a.update.countdown > 0 {
		c.Canvas().RequestFrameIn(min(100*time.Millisecond, a.update.countdown))
		return
	}
	a.update.phase = updateIdle
	if err := applyUpdate(a.update.staging); err != nil {
		a.update.phase = updateAvailable
		a.showError("Could not install the update", err)
	}
}

// updateControl is the sidebar's update button, whose look follows the phase.
func (a *app) updateControl(c ui.C) {
	p := &a.p
	circle := float32(iconButtonSize / 2)
	switch a.update.phase {
	case updateDownloading:
		status := "Downloading…"
		if a.update.size > 0 {
			status = fmt.Sprintf("%d/%d MB", a.update.received.Load()>>20, a.update.size>>20)
		}
		ui.Row(c).Height(iconButtonSize).Shrink(0).PadX(3).Gap(8).Items(ui.Center).Radius(circle).Background(p.Surface).Children(func() {
			if !a.collapsed {
				ui.Text(c, status).MarginLeft(9).FontSize(secondarySize).Color(p.Foreground)
			}
			ui.Row(c).Size(iconButtonSize-6, iconButtonSize-6).Shrink(0).Center().Radius(circle).Border(1, p.Outline).Children(func() {
				ui.Icon(c, icons.Download).Size(chevronSize, chevronSize).Color(p.MutedForeground)
			})
		})
	case updateReady:
		button := ui.Row(c).Size(iconButtonSize, iconButtonSize).Shrink(0).Center().Radius(circle).Background(p.SurfaceActive).
			Hit(ui.ID(c), "Restart now").Tooltip("Restart now")
		a.interactive(button, p.SurfaceHover, p.SurfaceActive)
		seconds := int((a.update.countdown + time.Second - 1) / time.Second)
		if button.Children(func() {
			ui.Text(c, strconv.Itoa(seconds)+"s").FontSize(smallSize).Weight(gfx.WeightMedium).Color(p.Foreground)
		}).Clicked() && !a.busy() {
			a.update.countdown = 0
			c.Canvas().RequestFrame()
		}
	case updateAvailable:
		button := ui.Row(c).Size(iconButtonSize, iconButtonSize).Shrink(0).Center().Radius(p.ButtonRadius).Background(p.SurfaceActive).
			Hit(ui.ID(c), "Update available").Tooltip("Update to " + a.update.version)
		a.interactive(button, p.SurfaceHover, p.SurfaceActive)
		if button.Children(func() {
			ui.Icon(c, icons.CircleArrowUp).Size(iconSize, iconSize).Color(p.Primary)
		}).Clicked() {
			a.update.received.Store(0)
			a.update.phase = updateDownloading
			a.update.key = updateRequest{Kind: updateDownloading, Serial: a.update.key.Serial + 1, URL: a.update.url}
		}
	default:
		label := "Check for updates"
		if a.update.phase == updateChecking {
			label = "Checking for updates"
		}
		if a.iconButton(c, icons.RefreshCw, label).Clicked() && a.update.phase == updateIdle {
			a.update.manual = true
			a.update.phase = updateChecking
			a.update.key = updateRequest{Kind: updateChecking, Serial: a.update.key.Serial + 1}
		}
	}
}

// newerVersion reports whether the release tag is a later version than the running one.
func newerVersion(tag, current string) bool {
	parse := func(value string) ([3]int, bool) {
		var numbers [3]int
		fields := strings.SplitN(strings.TrimPrefix(strings.TrimSpace(value), "v"), ".", 3)
		if len(fields) != 3 {
			return numbers, false
		}
		for index, field := range fields {
			number, err := strconv.Atoi(field)
			if err != nil || number < 0 {
				return numbers, false
			}
			numbers[index] = number
		}
		return numbers, true
	}
	latest, latestOK := parse(tag)
	running, runningOK := parse(current)
	if !latestOK || !runningOK {
		return false
	}
	for index := range latest {
		if latest[index] != running[index] {
			return latest[index] > running[index]
		}
	}
	return false
}

// latestGitHubRelease returns the release for this platform, or the zero result when the running version is current.
func latestGitHubRelease(ctx context.Context, endpoint string) (updateResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return updateResult{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "cratebug/"+appVersion)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return updateResult{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return updateResult{}, fmt.Errorf("GitHub returned %s", response.Status)
	}
	var latest struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&latest); err != nil {
		return updateResult{}, err
	}
	if !newerVersion(latest.Tag, appVersion) {
		return updateResult{}, nil
	}
	name := fmt.Sprintf("cratebug-%s-%s.zip", runtime.GOOS, runtime.GOARCH)
	for _, asset := range latest.Assets {
		if asset.Name == name {
			return updateResult{Version: strings.TrimPrefix(latest.Tag, "v"), URL: asset.URL, Size: asset.Size}, nil
		}
	}
	return updateResult{}, nil
}

// stageUpdate downloads the release archive into a temporary folder and unpacks it there.
func stageUpdate(ctx context.Context, assetURL string, progress *atomic.Int64) (string, error) {
	parsed, err := url.Parse(assetURL)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() != "github.com" {
		return "", fmt.Errorf("refusing to download from %q", assetURL)
	}
	staging, err := os.MkdirTemp("", updatePrefix)
	if err != nil {
		return "", err
	}
	fail := func(err error) (string, error) {
		os.RemoveAll(staging)
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return fail(err)
	}
	request.Header.Set("User-Agent", "cratebug/"+appVersion)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fail(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("GitHub returned %s", response.Status))
	}
	file, err := os.Create(filepath.Join(staging, "update.zip"))
	if err != nil {
		return fail(err)
	}
	buffer := make([]byte, 1<<16)
	for {
		read, readErr := response.Body.Read(buffer)
		if read > 0 {
			if _, err := file.Write(buffer[:read]); err != nil {
				file.Close()
				return fail(err)
			}
			progress.Add(int64(read))
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			file.Close()
			return fail(readErr)
		}
	}
	if err := file.Close(); err != nil {
		return fail(err)
	}
	payload := filepath.Join(staging, updatePayload)
	if err := os.MkdirAll(payload, 0o755); err != nil {
		return fail(err)
	}
	if err := extractZip(filepath.Join(staging, "update.zip"), payload); err != nil {
		return fail(err)
	}
	return staging, nil
}

// extractZip writes the archive's files under destination and refuses any path that would leave it.
func extractZip(archive, destination string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	root, err := os.OpenRoot(destination)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, entry := range reader.File {
		name := filepath.ToSlash(entry.Name)
		if entry.FileInfo().IsDir() {
			if err := root.MkdirAll(name, 0o755); err != nil {
				return err
			}
			continue
		}
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("unsupported entry %q", name)
		}
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
		}
		source, err := entry.Open()
		if err != nil {
			return err
		}
		mode := entry.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		target, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
		if err != nil {
			source.Close()
			return err
		}
		_, err = io.Copy(target, source)
		source.Close()
		if closeErr := target.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// swapPayload replaces the files in dir with the ones in payload. Each file is copied next to its target first, because the staging folder can be on another volume. Files it could not replace are put back.
func swapPayload(payload, dir string) error {
	var names []string
	err := filepath.WalkDir(payload, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			name, err := filepath.Rel(payload, current)
			if err != nil {
				return err
			}
			names = append(names, name)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("the update has no files")
	}
	var replaced []string
	restore := func() {
		for _, name := range replaced {
			os.Remove(filepath.Join(dir, name))
			os.Rename(filepath.Join(dir, name+oldSuffix), filepath.Join(dir, name))
		}
		for _, name := range names {
			os.Remove(filepath.Join(dir, name+newSuffix))
		}
	}
	for _, name := range names {
		target := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			restore()
			return err
		}
		if err := copyFile(filepath.Join(payload, name), target+newSuffix); err != nil {
			restore()
			return err
		}
	}
	for _, name := range names {
		target := filepath.Join(dir, name)
		// A running program's file can be renamed but not overwritten, so the old one moves aside.
		if _, err := os.Lstat(target); err == nil {
			os.Remove(target + oldSuffix)
			if err := os.Rename(target, target+oldSuffix); err != nil {
				restore()
				return err
			}
			replaced = append(replaced, name)
		}
		if err := os.Rename(target+newSuffix, target); err != nil {
			restore()
			return err
		}
	}
	return nil
}

func copyFile(source, target string) error {
	from, err := os.Open(source)
	if err != nil {
		return err
	}
	defer from.Close()
	info, err := from.Stat()
	if err != nil {
		return err
	}
	to, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(to, from); err != nil {
		to.Close()
		return err
	}
	return to.Close()
}

// swapAndRelaunch puts the staged update in place and starts the new program, which waits for this one to exit.
func swapAndRelaunch(staging string) error {
	executable, err := executablePath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(executable)
	if err := swapPayload(filepath.Join(staging, updatePayload), dir); err != nil {
		return err
	}
	command := exec.Command(executable, relaunchFlag, staging)
	command.Dir = dir
	if err := command.Start(); err != nil {
		return err
	}
	exitApp(0)
	return nil
}

// relaunched reports whether the updater started this process, and the staging folder it should remove.
func relaunched() (string, bool) {
	if len(os.Args) < 3 || os.Args[1] != relaunchFlag {
		return "", false
	}
	staging := os.Args[2]
	if filepath.Dir(staging) != filepath.Clean(os.TempDir()) || !strings.HasPrefix(filepath.Base(staging), updatePrefix) {
		return "", false
	}
	return staging, true
}

// acquireLock takes the single-instance lock, waiting out the copy that is exiting after an update.
func acquireLock(relaunch bool) error {
	for attempt := 0; ; attempt++ {
		err := acquireInstanceLock()
		if err == nil || !relaunch || attempt == 100 {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func executablePath() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	return executable, nil
}

var retiredFiles = []string{
	"Pakvals.exe",
	"Pakvals.dll",
	"Pakvals.deps.json",
	"Pakvals.runtimeconfig.json",
	"Pakvals-LICENSE",
	"Pakvals-NOTICE.md",
}

// removeRetiredFiles deletes known obsolete worker files left beside cratebug.exe.
// It returns how many regular files could not be removed yet.
func removeRetiredFiles(dir string) int {
	left := 0
	for _, name := range retiredFiles {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if os.Remove(path) != nil {
			left++
		}
	}
	return left
}

// removeOldFiles deletes the files the updater replaced and retired worker files, once any process holding them exits.
func removeOldFiles() {
	executable, err := executablePath()
	if err != nil {
		return
	}
	dir := filepath.Dir(executable)
	for attempt := 0; attempt < 10; attempt++ {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		left := removeRetiredFiles(dir)
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), oldSuffix) {
				if os.Remove(filepath.Join(dir, entry.Name())) != nil {
					left++
				}
			}
		}
		if left == 0 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}
