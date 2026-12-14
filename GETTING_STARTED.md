# Build Cratebug

Install Go 1.26 or later. On macOS, install the Xcode command line tools with `xcode-select --install`.

## Run locally

Cratebug uses Pakvals protocol version 2 to identify mods and check for conflicts. Install the .NET 10 x64 runtime and set `PAKVALS_EXE` to the full path of the Pakvals executable. Without Pakvals, Cratebug lists mods by filename.

```sh
go run .
```

Use `go tool viva dev .` for hot reload or `go tool viva doctor` to check your setup.

## Run checks

```sh
gofmt -l .
go vet ./...
go tool viva vet
go test ./... -count=1
```

For integration tests, set `PAKVALS_FIXTURES` to the Pakvals `fixtures` directory. Set `PAKVALS_SCALE_FIXTURES` to the 1,000-mod library to run the scale tests. The 100-mod test needs about 1.5 GB of temporary space.

See [AGENTS.md](AGENTS.md) for headless UI checks and [portrait credits](assets/CREDITS.md) to update the images.

## Build for Windows

```sh
go tool viva build --target windows --arch amd64
```

To build [Pakvals](https://github.com/mewclouds/pakvals) beside Cratebug, install Git 2.49 or later and the .NET 10 x64 SDK. Run this in PowerShell from the repository root.

```powershell
.\installer\build-pakvals.ps1
```

The script checks out the pinned commit in a temporary directory, builds the Windows x64 worker and checks protocol version 2. The packaging script runs this step automatically for the installer and portable ZIP.

## Build on Linux

```sh
go build -o cratebug .
go build -tags vivagtk -o cratebug-gtk .
```

The first build uses X11. The second uses GTK 3 for Wayland or X11. `GOFLAGS=-tags=vivagtk go run .` runs the GTK build while testing. `go tool viva dev .` always uses X11.
