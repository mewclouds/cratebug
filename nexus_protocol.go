package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cratebug-viva/internal/secret"
	"cratebug-viva/internal/urlscheme"

	"github.com/vivaui/viva/app/singleinstance"
)

const (
	singleInstanceID     = "dev.mewclouds.cratebug-viva"
	uninstallCleanupFlag = "--uninstall-cleanup"
)

// nexusProtocolState is the per-user nxm:// handler state shown in Settings.
type nexusProtocolState struct {
	Ownership   string
	OwnerName   string
	OwnerPath   string
	UserChoice  bool
	MachineWide bool
	Available   bool
	Enabled     bool
}

// nexusProtocolStatus reports who owns nxm:// without writing the registry.
func (a *app) nexusProtocolStatus() (nexusProtocolState, error) {
	a.nexusMu.Lock()
	registrar := a.nexusProtocol
	a.nexusMu.Unlock()
	if registrar == nil {
		return nexusProtocolState{}, nil
	}
	status, err := registrar.Status()
	if err != nil {
		return nexusProtocolState{Available: true}, err
	}
	return a.protocolState(status), nil
}

func (a *app) protocolState(status urlscheme.Status) nexusProtocolState {
	ownerName := ""
	if status.OwnerPath != "" {
		ownerName = filepath.Base(status.OwnerPath)
	}
	return nexusProtocolState{
		Ownership:   string(status.Ownership),
		OwnerName:   ownerName,
		OwnerPath:   status.OwnerPath,
		UserChoice:  status.UserChoice,
		MachineWide: status.MachineWide,
		Available:   true,
		Enabled:     status.Ownership == urlscheme.OwnershipSelf,
	}
}

func (a *app) refreshProtocolState() {
	state, err := a.nexusProtocolStatus()
	// A status read failure leaves the last known state in place; the
	// register and unregister paths surface their own errors.
	_ = err
	a.nexusMu.Lock()
	a.nexusProto = state
	a.nexusMu.Unlock()
}

// registerNexusProtocol registers Cratebug as the per-user nxm:// handler.
// Turning it on in Settings always registers, including in dev builds, so
// the handler can be tested without an installed build. Automatic
// registration at startup is separately gated by nexusAllowAuto.
func (a *app) registerNexusProtocol(takeOver bool) error {
	registrar, err := a.protocolRegistrar()
	if err != nil {
		return err
	}
	displaced, err := registrar.Register(takeOver)
	if err != nil {
		return err
	}
	if err := a.persistHandlerEnabled(displaced); err != nil {
		if !displaced.Empty() {
			if rollbackErr := registrar.Unregister(displaced); rollbackErr != nil {
				return fmt.Errorf("record previous nxm handler: %w (restore previous owner: %v)", err, rollbackErr)
			}
		}
		return fmt.Errorf("record nxm handler: %w", err)
	}
	a.refreshProtocolState()
	return nil
}

// unregisterNexusProtocol restores the previous nxm:// handler when we own
// the scheme.
func (a *app) unregisterNexusProtocol() error {
	registrar, err := a.protocolRegistrar()
	if err != nil {
		return err
	}
	// Persist opt-out before touching the registry so a crash cannot
	// silently reclaim nxm:// on the next launch.
	if err := a.persistProtocolOptOut(true); err != nil {
		return err
	}
	a.nexusMu.Lock()
	previous := a.nexusDisplaced
	a.nexusMu.Unlock()
	if err := registrar.Unregister(previous); err != nil {
		return err
	}
	if err := a.persistProtocolSnapshot(urlscheme.Snapshot{}); err != nil {
		return err
	}
	a.refreshProtocolState()
	return nil
}

// ensureNexusProtocol claims nxm:// when the setting defaults on and nothing
// else owns it. Takeover of another app stays behind the Settings prompt.
func (a *app) ensureNexusProtocol() {
	if !a.nexusAllowAuto {
		return
	}
	a.nexusMu.Lock()
	optOut := a.nexusOptOut
	registrar := a.nexusProtocol
	a.nexusMu.Unlock()
	if optOut || registrar == nil {
		return
	}
	status, err := registrar.Status()
	if err != nil {
		return
	}
	switch status.Ownership {
	case urlscheme.OwnershipNone, urlscheme.OwnershipSelf, urlscheme.OwnershipSelfStale:
		_ = a.registerNexusProtocol(false)
	}
}

// claimInstance takes the single-instance claim. A second launch hands its
// arguments to the running copy and reports forwarded, so the caller exits
// without opening a window — the running copy receives an nxm:// link the
// same way it does from its own command line. Headless runs skip the claim:
// the driver owns its process and isolates settings by folder.
func claimInstance(relaunch bool, onLaunch func([]string)) (*singleinstance.Instance, bool, error) {
	if os.Getenv("VIVA_HEADLESS") != "" {
		return nil, false, nil
	}
	for attempt := 0; ; attempt++ {
		claim, primary, err := singleinstance.SingleInstanceWithOptions(
			singleInstanceID, os.Args[1:], onLaunch,
			singleinstance.Options{AllowForeground: true})
		if err == nil && primary {
			return claim, false, nil
		}
		if err == nil && !primary {
			if relaunch && attempt < 100 {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return nil, true, nil
		}
		if relaunch && attempt < 100 {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		return nil, false, err
	}
}

// startupNexus refreshes the cached handler state and claims nxm:// when
// automatic registration is allowed and nothing else owns it.
func (a *app) startupNexus() {
	a.refreshProtocolState()
	a.ensureNexusProtocol()
}

func (a *app) protocolRegistrar() (*urlscheme.Registrar, error) {
	a.nexusMu.Lock()
	defer a.nexusMu.Unlock()
	if a.nexusProtocol == nil {
		return nil, errors.New("the nxm:// handler is not available on this system")
	}
	return a.nexusProtocol, nil
}

func (a *app) persistProtocolSnapshot(snapshot urlscheme.Snapshot) error {
	settings, err := loadSettings()
	if err != nil {
		return err
	}
	if snapshot.Empty() {
		settings.NexusProtocol = nil
	} else {
		settings.NexusProtocol = &savedNexusProtocol{
			Command:     snapshot.Command,
			Icon:        snapshot.Icon,
			Description: snapshot.Description,
			DesktopFile: snapshot.DesktopFile,
		}
	}
	if err := saveSettings(settings); err != nil {
		return err
	}
	a.nexusMu.Lock()
	a.nexusDisplaced = snapshot
	a.nexusMu.Unlock()
	return nil
}

func (a *app) persistProtocolOptOut(optOut bool) error {
	settings, err := loadSettings()
	if err != nil {
		return err
	}
	settings.NexusProtocolOptOut = optOut
	if err := saveSettings(settings); err != nil {
		return err
	}
	a.nexusMu.Lock()
	a.nexusOptOut = optOut
	a.nexusMu.Unlock()
	return nil
}

func (a *app) persistHandlerEnabled(displaced urlscheme.Snapshot) error {
	settings, err := loadSettings()
	if err != nil {
		return err
	}
	if !displaced.Empty() {
		settings.NexusProtocol = &savedNexusProtocol{
			Command:     displaced.Command,
			Icon:        displaced.Icon,
			Description: displaced.Description,
			DesktopFile: displaced.DesktopFile,
		}
	}
	settings.NexusProtocolOptOut = false
	if err := saveSettings(settings); err != nil {
		return err
	}
	a.nexusMu.Lock()
	if !displaced.Empty() {
		a.nexusDisplaced = displaced
	}
	a.nexusOptOut = false
	a.nexusMu.Unlock()
	return nil
}

// nexusAutoRegisterAllowed reports whether startup may claim nxm://
// without asking. Normal launches claim it automatically, dev builds
// included, unless the user turned it off. Test binaries and headless
// driver runs never register: they would point the handler at a temporary
// executable in the user's real registry.
func nexusAutoRegisterAllowed() bool {
	exe, _ := executablePath()
	return autoRegisterAllowed(os.Getenv("VIVA_HEADLESS") != "", exe)
}

func autoRegisterAllowed(headless bool, exe string) bool {
	if headless || exe == "" || isTestBinaryPath(exe) {
		return false
	}
	if dir := os.TempDir(); dir != "" {
		if absDir, absErr := filepath.Abs(dir); absErr == nil && pathWithin(exe, absDir) {
			return false
		}
	}
	return true
}

func isTestBinaryPath(path string) bool {
	return strings.Contains(filepath.Base(path), ".test")
}

func pathWithin(path, dir string) bool {
	cleanDir := filepath.Clean(dir)
	cleanPath := filepath.Clean(path)
	if absPath, err := filepath.Abs(cleanPath); err == nil {
		cleanPath = absPath
	}
	rel, err := filepath.Rel(cleanDir, cleanPath)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func newProtocolRegistrar() *urlscheme.Registrar {
	exe, err := executablePath()
	if err != nil {
		return nil
	}
	return urlscheme.New(urlscheme.SchemeNXM, exe)
}

// runUninstallCleanup restores the previous nxm:// handler and removes the
// stored Nexus API key. The installer runs it before deleting the program.
func runUninstallCleanup() error {
	exe, err := executablePath()
	if err != nil {
		return fmt.Errorf("resolve executable for uninstall cleanup: %w", err)
	}
	var previous urlscheme.Snapshot
	if settings, settingsErr := loadSettings(); settingsErr == nil && settings.NexusProtocol != nil {
		saved := settings.NexusProtocol
		previous = urlscheme.Snapshot{
			Command:     saved.Command,
			Icon:        saved.Icon,
			Description: saved.Description,
			DesktopFile: saved.DesktopFile,
		}
	}
	var failures []error
	if err := urlscheme.New(urlscheme.SchemeNXM, exe).Unregister(previous); err != nil {
		failures = append(failures, fmt.Errorf("restore nxm handler: %w", err))
	}
	paths := map[string]bool{}
	if path, pathErr := nexusKeyPath(); pathErr == nil {
		paths[path] = true
	}
	if path, pathErr := secret.DefaultNexusKeyPath(); pathErr == nil {
		paths[path] = true
	}
	for path := range paths {
		if err := secret.NewStore(path, nexusKeyEntropy).Clear(); err != nil {
			failures = append(failures, fmt.Errorf("clear nexus API key: %w", err))
		}
	}
	return errors.Join(failures...)
}
