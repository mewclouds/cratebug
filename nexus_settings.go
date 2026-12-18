package main

import (
	"fmt"
	"strings"
	"time"

	"cratebug-viva/icons"

	"github.com/vivaui/viva/ui"
)

func (a *app) nexusSettings(c ui.C) {
	if a.nexusAccountTask == nil && !a.nexusAccountLoaded {
		a.nexusSerial++
		a.nexusAccountTask = &nexusAccountTask{kind: nexusAccountRefresh, serial: a.nexusSerial}
	}

	p := &a.p
	ui.Column(c).Gap(14).Children(func() {
		a.settingsCard(c).PadY(14).Gap(12).Children(func() {
			ui.Row(c).Items(ui.Center).Justify(ui.Between).Children(func() {
				a.sectionHeading(c, "Nexus Mods")
				if a.iconButton(c, icons.ExternalLink, "Get an API key on Nexus Mods").Clicked() {
					c.After(func() { a.openExternal(nexusAPIKeyPageURL) })
				}
			})
			a.muted(c, "Paste a personal API key. Cratebug stores it only on this machine.")

			account := a.nexusAccount
			busy := a.nexusAccountTask != nil
			switch {
			case account.Verified:
				kind := "Free account"
				if account.IsPremium {
					kind = "Premium account"
				}
				name := account.Name
				if name == "" {
					name = "Nexus user"
				}
				a.muted(c, fmt.Sprintf("Connected as %s · %s", name, kind))
				if line := nexusRateLimitText(account); line != "" {
					a.muted(c, line)
				}
				if a.button(c, "Disconnect").Disabled(busy).Clicked() {
					a.nexusSerial++
					a.nexusAccountTask = &nexusAccountTask{kind: nexusAccountDisconnect, serial: a.nexusSerial}
					c.Canvas().RequestFrame()
				}
			case account.Configured:
				a.callout(c, icons.TriangleAlert, p.Warning, func() {
					ui.Wrap(c, "The saved API key could not be verified. Paste it again to reconnect.")
				})
				a.nexusKeyField(c, busy)
			default:
				a.nexusKeyField(c, busy)
			}
			if busy {
				a.muted(c, "Working…")
			}
			if a.nexusAccountError != "" {
				a.callout(c, icons.TriangleAlert, p.Warning, func() {
					ui.Wrap(c, a.nexusAccountError)
				})
			}
		})

		a.settingsCard(c).Gap(10).Children(func() {
			a.nexusProtocolSettings(c)
		})
	})
	a.nexusTakeoverDialog(c)
}

func (a *app) nexusKeyField(c ui.C, busy bool) {
	ui.Row(c).Gap(10).Items(ui.Center).Children(func() {
		ui.TextField(c, &a.nexusKeyDraft, "Nexus Mods API key", "API key").
			Grow(1).Shrink(1).Height(controlHeight).Radius(a.p.InputRadius).Background(a.p.Field).Border(1, a.p.FieldBorder).
			Secure().Disabled(busy)
		if ui.Button(c, "Connect").Radius(a.p.ButtonRadius).
			Disabled(busy || strings.TrimSpace(a.nexusKeyDraft) == "").Clicked() {
			key := strings.TrimSpace(a.nexusKeyDraft)
			a.nexusKeyDraft = ""
			a.nexusSerial++
			a.nexusAccountTask = &nexusAccountTask{kind: nexusAccountConnect, serial: a.nexusSerial, key: key}
			c.Canvas().RequestFrame()
		}
	})
}

func nexusRateLimitText(account nexusAccountState) string {
	if account.HourlyLimit <= 0 && account.DailyLimit <= 0 {
		return ""
	}
	line := fmt.Sprintf("%d of %d requests left this hour", account.HourlyRemaining, account.HourlyLimit)
	if !account.HourlyReset.IsZero() {
		line += " · resets " + account.HourlyReset.Format(time.Kitchen)
	}
	if account.DailyLimit > 0 {
		line += fmt.Sprintf(" · %d left today", account.DailyRemaining)
	}
	return line
}

func (a *app) nexusProtocolSettings(c ui.C) {
	p := &a.p
	a.nexusMu.Lock()
	state := a.nexusProto
	a.nexusMu.Unlock()
	enabled := state.Enabled
	a.settingRow(c, "Open Nexus downloads in Cratebug", "Registers Cratebug as the nxm:// handler for Marvel Rivals.", func() {
		if a.toggle(c, &enabled, !state.Available, "Open Nexus downloads in Cratebug", "Open Nexus downloads in Cratebug").Changed() {
			if enabled {
				a.turnOnNexusProtocol(c)
			} else {
				if err := a.unregisterNexusProtocol(); err != nil {
					a.showError("Could not turn off the Nexus handler", err)
				}
			}
		}
	})
	if !state.Available {
		a.muted(c, "The nxm:// handler status is unavailable on this system.")
		return
	}
	switch {
	case state.UserChoice:
		a.callout(c, icons.Info, p.Info, func() {
			ui.Wrap(c, "Windows is set to open nxm:// links in another app. Change that in Windows Settings, then turn this on again.")
		})
	case state.MachineWide:
		a.muted(c, "A machine-wide nxm:// handler is also installed. Registering here adds a per-user handler.")
	}
	if state.Ownership == "other" && state.OwnerName != "" {
		a.muted(c, fmt.Sprintf("%s is currently the nxm:// handler.", state.OwnerName))
	}
}

func (a *app) turnOnNexusProtocol(c ui.C) {
	a.nexusMu.Lock()
	state := a.nexusProto
	a.nexusMu.Unlock()
	if state.Ownership == "other" {
		a.nexusTakeover = true
		c.Canvas().RequestFrame()
		return
	}
	if err := a.registerNexusProtocol(false); err != nil {
		a.showError("Could not register the Nexus handler", err)
	}
}

func (a *app) nexusTakeoverDialog(c ui.C) {
	if !a.nexusTakeover {
		return
	}
	a.nexusMu.Lock()
	owner := a.nexusProto.OwnerName
	a.nexusMu.Unlock()
	if owner == "" {
		owner = "Another app"
	}
	ui.Modal(c, &a.nexusTakeover, "Take over nxm:// links?", ui.ModalSpec{Width: 480}, func() {
		ui.Wrap(c, fmt.Sprintf("%s currently handles nxm:// download links. Take over so Nexus downloads open in Cratebug? Cratebug remembers the old handler and restores it if you turn this off.", owner)).
			FontSize(secondarySize).Color(a.p.MutedForeground)
	}, func() {
		if a.button(c, "Cancel").Clicked() {
			a.nexusTakeover = false
			a.refreshProtocolState()
		}
		if ui.Button(c, "Take over").Radius(a.p.ButtonRadius).Clicked() {
			a.nexusTakeover = false
			if err := a.registerNexusProtocol(true); err != nil {
				a.showError("Could not take over the Nexus handler", err)
			}
		}
	})
	if !a.nexusTakeover {
		a.refreshProtocolState()
	}
}
