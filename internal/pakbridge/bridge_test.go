package pakbridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorker(t *testing.T) {
	mode := os.Getenv("PAKBRIDGE_TEST_WORKER")
	if mode == "" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request struct {
			ID        string `json:"id"`
			Operation string `json:"operation"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			os.Exit(2)
		}
		if request.Operation == "version" {
			version := 2
			if mode == "bad-version" {
				version = 3
			}
			fmt.Printf("{\"id\":%q,\"type\":\"result\",\"worker_version\":\"v-test\",\"protocol_version\":%d}\n", request.ID, version)
			if mode == "blocked-write" {
				time.Sleep(time.Minute)
			}
			continue
		}
		switch mode {
		case "hang":
			time.Sleep(time.Minute)
		case "bad-id":
			fmt.Println(`{"id":"wrong","type":"result"}`)
		case "bad-json":
			fmt.Println(`{bad`)
		case "missing":
			fmt.Printf("{\"id\":%q,\"type\":\"result\",\"bundles\":[]}\n", request.ID)
		case "reject":
			fmt.Printf("{\"id\":%q,\"type\":\"error\",\"code\":\"invalid_request\",\"message\":\"no\"}\n", request.ID)
		default:
			fmt.Printf(`{"id":%q,"type":"result","bundles":[{"name":"mod","folder":"x","format":"iostore","format_evidence":"files","status":"incomplete","files":{"pak":[],"utoc":[],"ucas":[]},"pak_paths":[],"io_store_paths":null,"io_store_encrypted":false,"issues":[],"category":"Unknown","primary":"mod.pak","enabled":false}],"rejected_files":[]}`+"\n", request.ID)
		}
	}
	os.Exit(0)
}

func worker(t *testing.T, mode string) *Bridge {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestWorker$")
	cmd.Env = append(os.Environ(), "PAKBRIDGE_TEST_WORKER="+mode)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	bridge, err := StartCommand(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := bridge.Close(); err != nil {
			t.Error(err)
		}
	})
	return bridge
}

func TestInspect(t *testing.T) {
	bridge := worker(t, "ok")
	if bridge.WorkerVersion() != "v-test" {
		t.Fatal("wrong worker version")
	}
	for range 2 {
		report, err := bridge.Inspect(context.Background(), []string{"file"})
		if err != nil {
			t.Fatal(err)
		}
		bundle := report.Bundles[0]
		if bundle.PakPaths == nil || len(bundle.PakPaths) != 0 || bundle.IoStorePaths != nil || bundle.IoStoreEncrypted == nil || *bundle.IoStoreEncrypted {
			t.Fatalf("lost optional values: %+v", bundle)
		}
	}
	if err := bridge.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.Inspect(context.Background(), nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("after close: %v", err)
	}
}

func TestFailures(t *testing.T) {
	for _, mode := range []string{"bad-id", "bad-json", "missing"} {
		t.Run(mode, func(t *testing.T) {
			bridge := worker(t, mode)
			if _, err := bridge.Inspect(context.Background(), nil); err == nil {
				t.Fatal("expected error")
			}
			if _, err := bridge.Inspect(context.Background(), nil); !errors.Is(err, ErrClosed) {
				t.Fatalf("session not closed: %v", err)
			}
		})
	}
	t.Run("reject", func(t *testing.T) {
		bridge := worker(t, "reject")
		for range 2 {
			_, err := bridge.Inspect(context.Background(), nil)
			var rejected *RequestError
			if !errors.As(err, &rejected) || rejected.Code != "invalid_request" {
				t.Fatalf("got %v", err)
			}
		}
	})
	t.Run("version", func(t *testing.T) {
		cmd := exec.Command(os.Args[0], "-test.run=^TestWorker$")
		cmd.Env = append(os.Environ(), "PAKBRIDGE_TEST_WORKER=bad-version")
		if _, err := StartCommand(context.Background(), cmd); err == nil {
			t.Fatal("expected version error")
		}
	})
}

func TestTimeoutClosesWorker(t *testing.T) {
	for _, mode := range []string{"hang", "blocked-write"} {
		t.Run(mode, func(t *testing.T) {
			bridge := worker(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			files := []string{"file"}
			if mode == "blocked-write" {
				files = []string{strings.Repeat("x", 2<<20)}
			}
			if _, err := bridge.Inspect(ctx, files); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("got %v", err)
			}
			if _, err := bridge.Inspect(context.Background(), nil); !errors.Is(err, ErrClosed) {
				t.Fatalf("session not closed: %v", err)
			}
		})
	}
}

func TestPakvalsIntegration(t *testing.T) {
	executable, fixtures := os.Getenv("PAKVALS_EXE"), os.Getenv("PAKVALS_FIXTURES")
	if executable == "" || fixtures == "" {
		t.Skip("set PAKVALS_EXE and PAKVALS_FIXTURES")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	bridge, err := Start(ctx, executable)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := bridge.Close(); err != nil {
			t.Error(err)
		}
	})
	var files []string
	for _, name := range []string{"01-complete", "02-missing-ucas", "09-classic", "10-encrypted"} {
		entries, err := os.ReadDir(filepath.Join(fixtures, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !e.IsDir() {
				switch strings.ToLower(filepath.Ext(e.Name())) {
				case ".pak", ".ucas", ".utoc":
					files = append(files, filepath.Join(fixtures, name, e.Name()))
				}
			}
		}
	}
	report, err := bridge.Inspect(ctx, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Bundles) != 4 {
		t.Fatalf("got %d bundles", len(report.Bundles))
	}
	byFolder := map[string]Bundle{}
	for _, bundle := range report.Bundles {
		byFolder[filepath.Base(bundle.Folder)] = bundle
	}
	complete, encrypted, missing, classic := byFolder["01-complete"], byFolder["10-encrypted"], byFolder["02-missing-ucas"], byFolder["09-classic"]
	if len(complete.IoStorePaths) == 0 || encrypted.IoStoreEncrypted == nil || !*encrypted.IoStoreEncrypted || strings.Join(complete.IoStorePaths, "\n") != strings.Join(encrypted.IoStorePaths, "\n") {
		t.Fatal("encrypted listing differs")
	}
	if missing.Status != StatusIncomplete || missing.IoStorePaths != nil || len(classic.PakPaths) == 0 {
		t.Fatal("incorrect incomplete or classic listing")
	}
}
