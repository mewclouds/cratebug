package nexus

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestDownloadStreamsFileWithProgress(t *testing.T) {
	payload := []byte(strings.Repeat("mod-bytes-", 100))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	file := FileInfo{FileName: "cool-mod.zip", SizeInBytes: int64(len(payload))}
	var last Progress
	path, cleanup, err := Download(context.Background(), DownloadLink{URI: server.URL}, file, server.Client(), func(p Progress) {
		last = p
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(payload) {
		t.Fatal("downloaded content differs")
	}
	if last.Received != int64(len(payload)) {
		t.Fatalf("last progress = %+v", last)
	}
	if !strings.HasSuffix(path, "cool-mod.zip") {
		t.Fatalf("path = %q", path)
	}
}

func TestDownloadRejectsNonHTTPS(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("x"))
	}))
	defer server.Close()
	_, _, err := Download(context.Background(), DownloadLink{URI: server.URL}, FileInfo{FileName: "a.zip"}, server.Client(), nil)
	if err == nil {
		t.Fatal("http download succeeded, want HTTPS refusal")
	}
}

func TestDownloadRejectsUnsupportedFileName(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	for _, name := range []string{"", "mod.exe", "mod.rar", ".."} {
		_, _, err := Download(context.Background(), DownloadLink{URI: server.URL}, FileInfo{FileName: name}, server.Client(), nil)
		if err == nil {
			t.Errorf("file name %q accepted", name)
		}
	}
}

func TestDownloadRejectsSizeMismatch(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("tiny"))
	}))
	defer server.Close()
	file := FileInfo{FileName: "a.zip", SizeInBytes: 10 << 20}
	_, _, err := Download(context.Background(), DownloadLink{URI: server.URL}, file, server.Client(), nil)
	if err == nil {
		t.Fatal("size mismatch accepted")
	}
}

func TestDownloadHonoursCancellation(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", 1<<20)))
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := Download(ctx, DownloadLink{URI: server.URL}, FileInfo{FileName: "a.zip"}, server.Client(), nil)
	if err == nil {
		t.Fatal("cancelled download succeeded")
	}
}
