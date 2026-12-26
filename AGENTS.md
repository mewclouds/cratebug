# Cratebug

Cratebug manages Marvel Rivals mods on Windows. The desktop UI uses Go and [Viva](https://github.com/vivaui/viva), with no web view. See [GETTING_STARTED.md](GETTING_STARTED.md) for setup.

## Protect the mod library

- Keep scans and Pakvals inspections read-only.
- Change only the library the user selected. Require a review before writes. The per-mod enable and disable switch is the only exception.
- Send reviewed deletions to the Windows Recycle Bin. On a platform with no Recycle Bin, save recovery copies before deleting. Never modify installation sources.
- Use fixtures or temporary directories for tests. Never point a test at the user's game folder.

## Check every change

```sh
gofmt -l .
go vet ./...
go tool viva vet
go test ./... -count=1
```

`gofmt -l .` should print nothing. `go tool viva` uses the version in `go.mod`.

### Check the UI without a window

Never automate the real window. Run the headless driver with temporary settings. Check the screen you changed at 1280x840 and 920x620. The example below opens Library settings.

```sh
tmp=$(mktemp -d)
go build -tags vivahead -o "$tmp/cratebug" .
HOME="$tmp" XDG_CONFIG_HOME="$tmp" LOCALAPPDATA="$tmp" VIVA_HEADLESS=1 "$tmp/cratebug" <<EOF
expect named
expect layout clean
click "Library settings"
expect text "Mod folder"
expect named
expect layout clean
shot "$tmp/settings.png"
resize 920 620
expect named
expect layout clean
shot "$tmp/settings-small.png"
EOF
```

`expect named` reports controls with no accessible name. `expect layout clean` reports clipped or overlapping text. Inspect both screenshots. Fix every failure before you open the app. Do not use `go tool viva dev` for visual checks. It can clip medium-weight text.

- `tree` lists controls. `texts` lists visible strings. Use a role to tell apart controls with the same name, as in `click "textfield:Search mods"`.
- `wait MS` advances the clock. `drop X Y PATH...` drops files. `opendirectory PATH` answers the next folder picker. See `Serve` in Viva's `headless/control.go` for the full command list.

### Write tests

Give each new rule a plain Go test. Use a driver test for timing or a sequence of interactions. Assert what the user sees, not pixel positions.

In `main_test.go`, `open(t)` creates an app and driver with isolated settings. `click` presses a control by name. `shows` checks visible text. `advance` moves the clock in 100 ms steps.

## Source files

| Task | Files |
| --- | --- |
| Window, sidebar, shortcuts and app state | `app.go` |
| Mods, folders, filters and sorting | `model.go` |
| Library, mod details and folder tree | `library.go`, `inspector.go`, `folders.go` |
| Review dialogs and file operations | `operations.go`, `workspace.go`, `internal/workspace/` |
| Settings, saved preferences and portrait loading | `settings.go`, `scan.go` |
| Library scans, conflicts and file watching | `scan.go`, `internal/library/`, `watcher.go` |
| Pakvals process and protocol | `internal/pakbridge/` |
| Hero and skin lookup | `internal/modtype/` |
| Shared controls, sizes and colors | `design.go`, `theme.go` |
| Seasonal dates, effects and mascot | `seasonal.go`, `particles.go`, `brand.go` |
| Update check, download and restart | `update.go` |
| Nexus downloads, `nxm://` handler and API key | `nexus.go`, `nexus_protocol.go`, `nexus_settings.go`, `internal/nexus/`, `internal/secret/`, `internal/urlscheme/` |
| Game detection and single-instance lock | `internal/gamerun/`, `lock*.go` |

## State and logic

- Store window state on `app`. `(*app).view` runs on every paint. Keep file access and slow work out of the view. Never start timers in the view.
- Use `ui.Effect` for background work. Do not start goroutines for it. See `newScan` and `loading` in `scan.go`.
- Call `a.touch()` after you change `a.mods`. `a.refresh()` rebuilds `a.visible` and clears selections that no longer appear in the list.
- Keep Viva out of `model.go`. Write filters, sorting, folder changes and operation plans as plain Go functions over `[]Mod` and `Folders`.
- Do not add slices or maps to `Mod`. Plans compare mods with `==` to detect unchanged mods and stale reviews.
- Store settings in `Cratebug/settings.json` under the user's config directory. Use `settingsPath()`.
- Return errors, or show them through `a.toaster`, a callout, or the failed state. Never discard them.
- Use `a` for the app, `c` for the page context, `p` for the palette, and `op` for the open operation. Use full words elsewhere. Add a one-line comment only when the code would otherwise mislead you.

## Viva controls

Reuse the controls in `design.go`. Use `a.button` for neutral actions and `ui.Button` for primary actions. Handle each click where you declare its control.

```go
if a.button(c, "Rescan").Clicked() {
	a.rescan()
}
```

### Layout and rendering

- Give controls and containers in loops a key with `c.KeyInt(item.ID)` or `c.Key(name)`. Pass plain `c` to leaves such as `ui.Text`, `ui.Wrap`, and `ui.Icon`.
- Never store `ui.C` or `ui.Box` past the current paint, even in a callback.
- Use `float32` lengths. `Grow(1)` adds height in a column and width in a row. Give text fields in rows `Grow(1)` or `Width`. Give fixed panes `Shrink(0)`.
- Use sizes from `theme.go` and colors from `a.p`. Use color literals outside `theme.go` only for mascot colors and portrait tints.
- Drive animations with `c.Canvas().Now()` and `c.Canvas().RequestFrame()`. Stop requesting frames when the animation ends. Use `c.Canvas().Animate` for transitions such as the sidebar width.

### Input and focus

- Give every control an accessible name. `ui.Switch` and `ui.Checkbox` show their labels. Use `a.toggle` or `a.check` when a control has no caption. Read the mixed state in `Draw`. `CheckboxBase(...).Mixed(x)` does not set `d.State.Mixed`.
- For `ui.Menu`, `ui.Modal`, and `ui.Drawer`, pass the address of a bool field on `app`. `ui.Menu` identifies the menu by that address. Set the bool when the user clicks the trigger. Row menus share `a.menu.row` and `a.menu.rowFor`.
- Read a bound string after you declare its `ui.TextField`. `c.After(fn)` runs after the paint. It does not ask for another frame. Call `RequestFrame()` when the change needs a repaint.
- Use Viva's `keymap` names for shortcuts. Space is `" "`. Unknown names panic. While a text field has focus, handle shortcuts with no Primary, Ctrl, or Alt modifier in its `OnKey` callback. See `searchKey`.
- Keep `DragSource` and `DropTarget` state on `app`. Use app methods for the accept and drop callbacks. Rebuild `a.folderIDs` on each paint to map `gfx.ID` values to folders.

### API reference

Check the pinned Viva API before you use a symbol. Chained methods belong to `base.Box`.

```sh
go doc github.com/vivaui/viva/ui
go doc github.com/vivaui/viva/ui.Button
go doc -all github.com/vivaui/viva/base Box
VIVA=$(go list -m -f '{{.Dir}}' github.com/vivaui/viva)
```

See `$VIVA/docs/skills/building-with-viva/SKILL.md` and `$VIVA/examples/guides`. `go tool viva init /tmp/viva-guide` writes a longer guide to `/tmp/viva-guide/AGENTS.md`.

## Themes and assets

- Follow [THEMES.md](THEMES.md) for seasonal work. Put date rules in `seasonal.go` and colors in `theme.go`. Follow the user's local calendar, pinned style, "Seasonal surprises", and "Reduce motion".
- Add SVGs to `icons/svg`. Run `go tool viva icons -o icons/icons.go -pkg icons icons/svg`. Never edit `icons/icons.go` by hand.
- Install ImageMagick. Run `go run ./cmd/portraits` to fetch missing portraits from Rivalskins. Never edit `assets/*.webp` by hand. See [portrait credits](assets/CREDITS.md).

## Native windows

- Keep `func init() { runtime.LockOSThread() }` in package `main`. Viva needs the main thread.
- Call native functions outside a paint through package variables such as `systemReduceMotion` and `nativeAppearance`. Replace those variables in `TestMain`. Tests then never block on the window thread.
- Windows uses `WindowTitled`. `go tool viva build --target windows --arch amd64` produces `build/cratebug-windows-amd64.exe` with no C compiler.
- macOS uses `WindowCustomTitlebar` with a 30 px drag area. Install the Xcode command line tools for cgo, Cocoa, and Metal.

## Releases

1. Tag the commit `v<version>` and push the tag, as in `v0.2.0`. The Release workflow stamps that version into the built app and the installer. Do not edit `appVersion` or `viva.toml` for a release.
2. The workflow builds the installer and the portable zip. It writes the release notes from the Conventional Commits since the previous tag. Run `go run ./cmd/changelog -from v0.1.6 -to HEAD` to preview them. It publishes the GitHub release.
3. Keep the zip named `cratebug-windows-amd64.zip`. The updater looks for it by name.
4. To update Pakvals, pin the full commit SHA in `installer/build-pakvals.ps1`. Keep the worker compatible with protocol version 2.

## Commits

Follow [Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/). Use a short subject such as `fix(ui): show missing mod portraits`. Write a body only when it explains why.
