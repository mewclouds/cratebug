package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"cratebug-viva/internal/nexus"
	"cratebug-viva/internal/secret"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var nexusKeyEntropy = []byte("Cratebug/nexus-api-key/v1")

const nexusAPIKeyPageURL = "https://www.nexusmods.com/users/myaccount?tab=api"

// nexusLink is a resolved nxm:// link with no signing secrets.
type nexusLink struct {
	Present      bool
	Game         string
	ModID        int
	FileID       int
	ModName      string
	Author       string
	FileName     string
	Version      string
	SizeKB       int
	Premium      bool
	NeedsWebsite bool
	NeedsAccount bool
}

type nexusAccountState struct {
	Configured      bool
	Verified        bool
	Name            string
	IsPremium       bool
	HourlyRemaining int
	DailyRemaining  int
	HourlyLimit     int
	DailyLimit      int
	HourlyReset     time.Time
	DailyReset      time.Time
}

type nexusDialogState struct {
	open         bool
	link         nexusLink
	failure      string
	adultBlocked bool
	resolving    bool
	downloading  bool
	received     atomic.Int64
	total        atomic.Int64
}

type nexusTaskKind int

const (
	nexusTaskResolve nexusTaskKind = iota
	nexusTaskDownload
)

type nexusTask struct {
	kind     nexusTaskKind
	serial   int
	req      nexus.DownloadRequest
	secrets  nexus.DownloadSecrets
	progress *nexusDialogState
}

type nexusResult struct {
	link    nexusLink
	path    string
	cleanup func()
}

type nexusAccountTaskKind int

const (
	nexusAccountRefresh nexusAccountTaskKind = iota
	nexusAccountConnect
	nexusAccountDisconnect
)

type nexusAccountTask struct {
	kind   nexusAccountTaskKind
	serial int
	key    string
}

// nexusKeyPath is where the DPAPI-protected Nexus API key lives, beside
// settings.json in Cratebug's config folder.
func nexusKeyPath() (string, error) {
	settings, err := settingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(settings), "nexus.key"), nil
}

func newNexusSecretStore() secret.Store {
	path, err := nexusKeyPath()
	if err != nil {
		return secret.Store{}
	}
	return secret.NewStore(path, nexusKeyEntropy)
}

func nexusModPageURL(modID, fileID int) string {
	base := fmt.Sprintf("https://www.nexusmods.com/marvelrivals/mods/%d?tab=files", modID)
	if fileID > 0 {
		base += fmt.Sprintf("&file_id=%d", fileID)
	}
	return base
}

func nexusErrorText(err error) string {
	switch {
	case errors.Is(err, nexus.ErrAdultContentBlocked):
		return "This mod is marked adult on Nexus Mods, and the connected account has adult content hidden. Change that on Nexus."
	case errors.Is(err, nexus.ErrNoAPIKey):
		return "Connect a Nexus Mods API key in Settings first."
	case errors.Is(err, nexus.ErrInvalidKey):
		return "That API key was rejected. Paste a new key in Settings."
	case errors.Is(err, nexus.ErrRateLimited):
		return "Nexus Mods rate limit reached. Try again later."
	case errors.Is(err, nexus.ErrLinkExpired):
		return "That download link has expired. Click Mod Manager Download again."
	case errors.Is(err, nexus.ErrPremiumRequired):
		return "A Premium account is required to download this file from the API. Click Mod Manager Download on the Nexus page instead."
	case errors.Is(err, nexus.ErrWrongGame):
		return "Cratebug only installs Marvel Rivals mods."
	case errors.Is(err, nexus.ErrNotFound):
		return "Nexus Mods could not find that mod or file."
	default:
		return err.Error()
	}
}

// receiveNexusURL stores a launch link. Safe from any goroutine: the signed
// parameters stay in the secrets map and never reach the dialog state.
func (a *app) receiveNexusURL(raw string) {
	req, secrets, err := nexus.ParseDownloadURL(raw)
	if err != nil {
		return
	}
	a.nexusMu.Lock()
	if a.nexusPending != nil {
		delete(a.nexusSecrets, nexusLinkKey(a.nexusPending.ModID, a.nexusPending.FileID))
	}
	pending := req
	a.nexusPending = &pending
	if a.nexusSecrets == nil {
		a.nexusSecrets = map[string]nexus.DownloadSecrets{}
	}
	if secrets.Key != "" || secrets.Expires != "" {
		a.nexusSecrets[nexusLinkKey(req.ModID, req.FileID)] = secrets
	}
	a.nexusMu.Unlock()

	a.invalidator.Post(func() {
		a.raiseWindow()
		if a.nexusDlg != nil && a.nexusDlg.downloading {
			return
		}
		if a.op != nil {
			return
		}
		a.beginNexusLink()
	})
}

func (a *app) raiseWindow() {
	window := a.window.Load()
	if window == nil {
		return
	}
	window.Show()
	raiseWindowForeground()
	// Bringing the window forward is best-effort: Windows decides whether
	// a background launch may take focus, and there is nobody to report
	// a refusal to.
	_ = window.RequestAttention()
}

func nexusLinkKey(modID, fileID int) string {
	return strconv.Itoa(modID) + "/" + strconv.Itoa(fileID)
}

func (a *app) peekLinkSecrets(modID, fileID int) (nexus.DownloadSecrets, bool) {
	a.nexusMu.Lock()
	defer a.nexusMu.Unlock()
	secrets, ok := a.nexusSecrets[nexusLinkKey(modID, fileID)]
	return secrets, ok
}

func (a *app) dropLinkSecrets(modID, fileID int) {
	a.nexusMu.Lock()
	defer a.nexusMu.Unlock()
	delete(a.nexusSecrets, nexusLinkKey(modID, fileID))
}

// takeLinkSecrets removes and returns the signed parameters for one pair.
func (a *app) takeLinkSecrets(modID, fileID int) nexus.DownloadSecrets {
	a.nexusMu.Lock()
	defer a.nexusMu.Unlock()
	key := nexusLinkKey(modID, fileID)
	secrets := a.nexusSecrets[key]
	delete(a.nexusSecrets, key)
	return secrets
}

func (a *app) discardNexusLink() {
	a.nexusMu.Lock()
	if a.nexusPending != nil {
		delete(a.nexusSecrets, nexusLinkKey(a.nexusPending.ModID, a.nexusPending.FileID))
		a.nexusPending = nil
	}
	a.nexusMu.Unlock()
	a.nexusDlg = nil
	a.nexusTask = nil
}

// beginNexusLink starts resolving the pending link, if any. UI thread only.
func (a *app) beginNexusLink() {
	if a.nexusTask != nil || a.op != nil {
		return
	}
	a.nexusMu.Lock()
	req := a.nexusPending
	a.nexusMu.Unlock()
	if req == nil {
		return
	}
	a.nexusSerial++
	a.nexusDlg = &nexusDialogState{
		open:      true,
		resolving: true,
		link: nexusLink{
			Present: true,
			Game:    req.Game,
			ModID:   req.ModID,
			FileID:  req.FileID,
			Premium: req.Premium,
		},
	}
	a.drawer = false
	a.nexusTask = &nexusTask{kind: nexusTaskResolve, serial: a.nexusSerial, req: *req}
}

func (a *app) requireNexusClient() (*nexus.Client, error) {
	key, err := a.nexusSecret.Get()
	if errors.Is(err, secret.ErrNotConfigured) {
		return nil, nexus.ErrNoAPIKey
	}
	if err != nil {
		return nil, fmt.Errorf("read nexus API key: %w", err)
	}
	if err := nexus.CheckAPIKey(key); err != nil {
		return nil, err
	}
	return a.nexusClientForKey(key), nil
}

func (a *app) nexusClientForKey(key string) *nexus.Client {
	a.nexusMu.Lock()
	defer a.nexusMu.Unlock()
	if a.nexusClient != nil && a.nexusClient.APIKey == key {
		return a.nexusClient
	}
	client := nexus.NewClient(key, appVersion)
	if a.nexusBaseURL != "" {
		client.BaseURL = a.nexusBaseURL
	}
	a.nexusClient = client
	return client
}

func (a *app) clearNexusClient() {
	a.nexusMu.Lock()
	a.nexusClient = nil
	a.nexusMu.Unlock()
}

func accountStateFromUser(user nexus.User, limits nexus.RateLimit) nexusAccountState {
	return nexusAccountState{
		Configured:      true,
		Verified:        true,
		Name:            user.Name,
		IsPremium:       user.IsPremium,
		HourlyRemaining: limits.HourlyRemaining,
		DailyRemaining:  limits.DailyRemaining,
		HourlyLimit:     limits.HourlyLimit,
		DailyLimit:      limits.DailyLimit,
		HourlyReset:     limits.HourlyReset,
		DailyReset:      limits.DailyReset,
	}
}

func (a *app) refreshNexusAccount(ctx context.Context) (nexusAccountState, error) {
	if !a.nexusSecret.Configured() {
		return nexusAccountState{}, nil
	}
	client, err := a.requireNexusClient()
	if err != nil {
		if errors.Is(err, nexus.ErrNoAPIKey) {
			return nexusAccountState{}, nil
		}
		return nexusAccountState{Configured: true}, nil
	}
	user, err := client.Validate(ctx)
	if err != nil {
		return nexusAccountState{Configured: true}, nil
	}
	return accountStateFromUser(user, client.RateLimit()), nil
}

func (a *app) connectNexusKey(ctx context.Context, key string) (nexusAccountState, error) {
	if err := nexus.CheckAPIKey(key); err != nil {
		return nexusAccountState{}, err
	}
	client := a.nexusClientForKey(key)
	user, err := client.Validate(ctx)
	if err != nil {
		a.clearNexusClient()
		return nexusAccountState{}, err
	}
	if err := a.nexusSecret.Set(key); err != nil {
		return nexusAccountState{Configured: a.nexusSecret.Configured()}, err
	}
	return accountStateFromUser(user, client.RateLimit()), nil
}

func (a *app) disconnectNexusKey() (nexusAccountState, error) {
	if err := a.nexusSecret.Clear(); err != nil {
		return nexusAccountState{Configured: a.nexusSecret.Configured()}, err
	}
	a.clearNexusClient()
	return nexusAccountState{}, nil
}

func (a *app) runNexusAccountTask(ctx context.Context, task *nexusAccountTask) (nexusAccountState, error) {
	switch task.kind {
	case nexusAccountConnect:
		return a.connectNexusKey(ctx, task.key)
	case nexusAccountDisconnect:
		return a.disconnectNexusKey()
	default:
		return a.refreshNexusAccount(ctx)
	}
}

func (a *app) runNexusTask(ctx context.Context, task *nexusTask) (nexusResult, error) {
	if task.kind == nexusTaskDownload {
		return a.runNexusDownload(ctx, task)
	}
	return a.resolveNexusLink(ctx, task.req)
}

func (a *app) resolveNexusLink(ctx context.Context, req nexus.DownloadRequest) (nexusResult, error) {
	link := nexusLink{
		Present: true,
		Game:    req.Game,
		ModID:   req.ModID,
		FileID:  req.FileID,
		Premium: req.Premium,
	}
	client, err := a.requireNexusClient()
	if err != nil {
		if errors.Is(err, nexus.ErrNoAPIKey) {
			link.NeedsAccount = true
			return nexusResult{link: link}, nil
		}
		return nexusResult{}, err
	}
	mod, err := client.Mod(ctx, req.ModID)
	if err != nil {
		return nexusResult{}, err
	}
	if err := client.CheckAdultContent(ctx, mod); err != nil {
		a.dropLinkSecrets(req.ModID, req.FileID)
		return nexusResult{}, err
	}
	link.ModName = mod.Name
	link.Author = mod.Author
	link.Version = mod.Version

	file, err := client.File(ctx, req.ModID, req.FileID)
	if err != nil {
		return nexusResult{}, err
	}
	link.FileName = file.Name
	link.SizeKB = file.SizeKB
	if link.SizeKB <= 0 {
		link.SizeKB = int(file.Size)
	}
	if file.ModVersion != "" {
		link.Version = file.ModVersion
	} else if file.Version != "" {
		link.Version = file.Version
	}

	if user, userErr := client.Validate(ctx); userErr == nil {
		_, hasSecrets := a.peekLinkSecrets(req.ModID, req.FileID)
		link.NeedsWebsite = !user.IsPremium && !hasSecrets
	}
	return nexusResult{link: link}, nil
}

func (a *app) runNexusDownload(ctx context.Context, task *nexusTask) (nexusResult, error) {
	client, err := a.requireNexusClient()
	if err != nil {
		return nexusResult{}, err
	}
	mod, err := client.Mod(ctx, task.req.ModID)
	if err != nil {
		return nexusResult{}, err
	}
	if err := client.CheckAdultContent(ctx, mod); err != nil {
		return nexusResult{}, err
	}
	file, err := client.File(ctx, task.req.ModID, task.req.FileID)
	if err != nil {
		return nexusResult{}, err
	}
	links, err := client.DownloadLinks(ctx, task.req.ModID, task.req.FileID, task.secrets)
	if err != nil {
		return nexusResult{}, err
	}
	if len(links) == 0 {
		return nexusResult{}, fmt.Errorf("nexus: no download links")
	}
	onProgress := func(p nexus.Progress) {
		if task.progress != nil {
			task.progress.received.Store(p.Received)
			task.progress.total.Store(p.Total)
		}
	}
	path, cleanup, err := nexus.Download(ctx, links[0], file, a.nexusHTTPClient, onProgress)
	if err != nil {
		return nexusResult{}, err
	}
	if ctx.Err() != nil {
		cleanup()
		return nexusResult{}, ctx.Err()
	}
	return nexusResult{path: path, cleanup: cleanup}, nil
}

// nexusWork drives the resolve/download effect and the pending-link retry.
func (a *app) nexusWork(c ui.C) {
	if a.nexusPending != nil && a.nexusDlg == nil && a.nexusTask == nil && a.op == nil && a.page != PageSettings {
		a.beginNexusLink()
	}
	task := a.nexusTask
	if task == nil {
		return
	}
	ui.Effect(c, a.nexusEffect, task)
	result, err, done := a.nexusEffect.Take()
	if !done {
		if task.kind == nexusTaskDownload {
			c.Canvas().RequestFrameIn(50 * time.Millisecond)
		}
		return
	}
	a.nexusTask = nil
	dlg := a.nexusDlg
	if dlg == nil {
		return
	}
	if task.kind == nexusTaskResolve {
		dlg.resolving = false
		if err != nil {
			dlg.failure = nexusErrorText(err)
			dlg.adultBlocked = errors.Is(err, nexus.ErrAdultContentBlocked)
			return
		}
		dlg.link = result.link
		return
	}
	// Download finished.
	a.nexusDlg = nil
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		a.showError("Could not download from Nexus Mods", errors.New(nexusErrorText(err)))
		return
	}
	a.prepareInstall([]string{result.path})
	if a.op != nil {
		a.op.nexusCleanup = result.cleanup
	} else {
		result.cleanup()
		a.showError("Could not start the install", errors.New("your mod library is not ready yet"))
	}
}

// nexusAccountWork drives the Settings account effect.
func (a *app) nexusAccountWork(c ui.C) {
	task := a.nexusAccountTask
	if task == nil {
		return
	}
	ui.Effect(c, a.nexusAccountEffect, task)
	state, err, done := a.nexusAccountEffect.Take()
	if !done {
		return
	}
	wasConnect := task.kind == nexusAccountConnect
	a.nexusAccountTask = nil
	a.nexusAccountLoaded = true
	if err != nil {
		a.nexusAccountError = nexusErrorText(err)
		if wasConnect {
			a.nexusAccount = nexusAccountState{Configured: a.nexusSecret.Configured()}
		}
	} else {
		a.nexusAccountError = ""
		a.nexusAccount = state
	}
	a.refreshProtocolState()
	if wasConnect && err == nil && a.nexusPending != nil {
		a.beginNexusLink()
	}
}

func (a *app) startNexusDownload() {
	dlg := a.nexusDlg
	if dlg == nil || !a.canEdit() {
		return
	}
	a.nexusMu.Lock()
	req := a.nexusPending
	a.nexusMu.Unlock()
	if req == nil {
		return
	}
	secrets := a.takeLinkSecrets(req.ModID, req.FileID)
	a.nexusMu.Lock()
	a.nexusPending = nil
	a.nexusMu.Unlock()
	a.nexusSerial++
	dlg.downloading = true
	dlg.failure = ""
	dlg.received.Store(0)
	dlg.total.Store(0)
	a.nexusTask = &nexusTask{
		kind:     nexusTaskDownload,
		serial:   a.nexusSerial,
		req:      *req,
		secrets:  secrets,
		progress: dlg,
	}
}

func (a *app) openExternal(url string) {
	if err := vapp.OpenURL(url); err != nil {
		a.showError("Could not open the link", err)
	}
}

func formatNexusSize(sizeKB int) string {
	if sizeKB <= 0 {
		return ""
	}
	bytes := int64(sizeKB) * 1024
	switch {
	case bytes >= 1<<20:
		return fmt.Sprintf("%d MB", bytes>>20)
	case bytes >= 1<<10:
		return fmt.Sprintf("%d KB", bytes>>10)
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

func (a *app) nexusDialog(c ui.C) {
	dlg := a.nexusDlg
	if dlg == nil {
		return
	}
	a.modal(c, &dlg.open, "Nexus Mods", ui.ModalSpec{Width: 520}, func() {
		switch {
		case dlg.downloading:
			received, total := dlg.received.Load(), dlg.total.Load()
			label := "Downloading from Nexus Mods…"
			if total > 0 {
				label = fmt.Sprintf("Downloading from Nexus Mods… %d%%", min(100, received*100/total))
			}
			a.outcome(c, busy, label, func() {
				if total > 0 {
					ui.Progress(c, float32(received)/float32(total)).FillWidth()
				}
			})
		case dlg.resolving:
			a.outcome(c, busy, "Loading from Nexus Mods…", nil)
		case dlg.failure != "":
			a.outcome(c, worried, "Could not install this mod", func() {
				ui.Wrap(c, dlg.failure).MaxWidth(380).FontSize(secondarySize).Color(a.p.MutedForeground).TextCenter()
			})
		default:
			a.nexusLinkBody(c, dlg)
		}
	}, func() { a.nexusDialogFooter(c, dlg) })
	if !dlg.open {
		if dlg.downloading {
			a.discardNexusLink()
			return
		}
		a.nexusDlg = nil
		if a.nexusTask != nil && a.nexusTask.kind == nexusTaskResolve {
			a.discardNexusLink()
		}
	}
}

func (a *app) nexusLinkBody(c ui.C, dlg *nexusDialogState) {
	link := dlg.link
	title := link.ModName
	if title == "" {
		title = fmt.Sprintf("Mod %d", link.ModID)
	}
	var details []string
	for _, part := range []string{link.FileName, link.Version, formatNexusSize(link.SizeKB), link.Author} {
		if part != "" {
			details = append(details, part)
		}
	}
	ui.Column(c).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(titleSize).Weight(gfx.WeightMedium)
		if len(details) > 0 {
			ui.Wrap(c, strings.Join(details, " · ")).FontSize(secondarySize).Color(a.p.MutedForeground)
		}
		switch {
		case link.NeedsAccount:
			a.muted(c, "Connect a Nexus Mods API key in Settings to confirm this download.")
		case link.NeedsWebsite:
			a.muted(c, "This link still needs a Mod Manager Download click on the Nexus website.")
		case !a.canEdit():
			if a.location.Path == "" {
				a.muted(c, "Set a mod library folder before installing.")
			} else {
				a.muted(c, "Your mod library is not ready yet.")
			}
		}
	})
}

func (a *app) nexusDialogFooter(c ui.C, dlg *nexusDialogState) {
	if dlg.downloading {
		if a.button(c, "Cancel download").Clicked() {
			a.discardNexusLink()
		}
		return
	}
	if dlg.resolving {
		if a.button(c, "Cancel").Clicked() {
			a.discardNexusLink()
		}
		return
	}
	if dlg.failure != "" {
		if dlg.adultBlocked {
			if a.button(c, "Open content blocking settings").Clicked() {
				c.After(func() { a.openExternal(nexus.ContentBlockingURL) })
			}
		}
		if ui.Button(c, "Done").Radius(a.p.ButtonRadius).Clicked() {
			a.discardNexusLink()
		}
		return
	}
	link := dlg.link
	if a.button(c, "Cancel").Clicked() {
		a.discardNexusLink()
		return
	}
	if link.NeedsAccount {
		if ui.Button(c, "Open Settings").Radius(a.p.ButtonRadius).Clicked() {
			a.page = PageSettings
			a.settingsTab = settingsNexus
			a.nexusDlg = nil
			// Keep the pending link: connecting the key reopens this
			// dialog. The pending retry in nexusWork skips Settings.
		}
		return
	}
	if link.NeedsWebsite {
		if a.button(c, "Open Nexus page").Clicked() {
			url := nexusModPageURL(link.ModID, link.FileID)
			c.After(func() { a.openExternal(url) })
		}
		return
	}
	canInstall := a.canEdit() && link.FileID > 0
	if ui.Button(c, "Download & install").Radius(a.p.ButtonRadius).Disabled(!canInstall).Clicked() {
		a.startNexusDownload()
	}
}
