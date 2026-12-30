# Build Cratebug

Install Go 1.26 or later.

## Run locally

Cratebug inspects PAK and IoStore bundles directly in Go with no external worker or .NET runtime.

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

Set `CRATEBUG_SCALE_FIXTURES` to the 1,000-mod library to run the scale tests. The 100-mod test needs about 1.5 GB of temporary space.

See [AGENTS.md](AGENTS.md) for headless UI checks and [portrait credits](assets/CREDITS.md) to update the images.

## Build for Windows

```sh
go tool viva build --target windows --arch amd64
```

The packaging script builds the installer and portable ZIP from the single Windows binary.

## Build on Linux

```sh
go build -o cratebug .
go build -tags vivagtk -o cratebug-gtk .
```

The first build uses X11. The second uses GTK 3 for Wayland or X11. `GOFLAGS=-tags=vivagtk go run .` runs the GTK build while testing. `go tool viva dev .` always uses X11.
