package pakbridge

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLocateWorkerFindsWorkingFolder(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	name := "Pakvals"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	want := filepath.Join(root, name)
	if _, err := os.Stat(want); err != nil {
		t.Skip("no Pakvals build in the repo root")
	}
	t.Setenv("PAKVALS_EXE", "")
	t.Chdir(root)
	path, err := LocateWorker()
	if err != nil || path != want {
		t.Fatalf("LocateWorker() = %q, %v; want %q", path, err, want)
	}
}
