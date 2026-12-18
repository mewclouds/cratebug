package nexus

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type nexusTestServer struct {
	server        *httptest.Server
	validateCode  int
	downloadCode  int
	sawAPIKey     string
	sawKeyQuery   string
	redirectHits  int
	rateRemaining string
	modCalls      int
}

func newNexusTestServer(t *testing.T) *nexusTestServer {
	t.Helper()
	s := &nexusTestServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.sawAPIKey = r.Header.Get("apikey")
		if s.rateRemaining != "" {
			w.Header().Set("X-RL-Hourly-Limit", "100")
			w.Header().Set("X-RL-Hourly-Remaining", s.rateRemaining)
			w.Header().Set("X-RL-Hourly-Reset", fmt.Sprint(time.Now().Add(time.Hour).Unix()))
			w.Header().Set("X-RL-Daily-Limit", "1000")
			w.Header().Set("X-RL-Daily-Remaining", "999")
			w.Header().Set("X-RL-Daily-Reset", fmt.Sprint(time.Now().Add(24*time.Hour).Unix()))
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/users/validate.json"):
			if s.validateCode != 0 {
				w.WriteHeader(s.validateCode)
				return
			}
			fmt.Fprint(w, `{"user_id":7,"name":"TestUser","is_premium":true,"key":"must-not-leak"}`)
		case strings.HasSuffix(r.URL.Path, "/download_link.json"):
			s.sawKeyQuery = r.URL.Query().Get("key")
			if s.downloadCode != 0 {
				w.WriteHeader(s.downloadCode)
				return
			}
			fmt.Fprint(w, `[{"URI":"https://cdn.example/mod.zip","name":"cdn","short_name":"cdn"}]`)
		case strings.Contains(r.URL.Path, "/files/"):
			fmt.Fprint(w, `{"file_id":34,"name":"Cool Mod","file_name":"cool-mod.zip","version":"1.2","mod_version":"2.0","size":10,"size_kb":10,"category_name":"MAIN","is_primary":true}`)
		case strings.Contains(r.URL.Path, "/mods/"):
			s.modCalls++
			fmt.Fprint(w, `{"name":"Cool Mod","summary":"s","version":"2.0","author":"Author","mod_id":12,"contains_adult_content":false}`)
		case r.URL.Path == "/v2/graphql":
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), "preferences") {
				fmt.Fprint(w, `{"data":{"preferences":{"adult":true,"isBlockingContent":false}}}`)
			} else {
				fmt.Fprint(w, `{"data":{"legacyModsByDomain":{"nodes":[{"modId":12,"adult":false,"adultContent":false}]}}}`)
			}
		default:
			w.WriteHeader(404)
		}
	})
	s.server = httptest.NewServer(mux)
	t.Cleanup(s.server.Close)
	return s
}

func testClient(server *nexusTestServer, key string) *Client {
	client := NewClient(key, "test")
	client.BaseURL = server.server.URL
	return client
}

func TestClientValidateSendsAPIKey(t *testing.T) {
	server := newNexusTestServer(t)
	user, err := testClient(server, "valid-key").Validate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if user.Name != "TestUser" || !user.IsPremium {
		t.Fatalf("user = %+v", user)
	}
	if server.sawAPIKey != "valid-key" {
		t.Fatalf("apikey header = %q", server.sawAPIKey)
	}
}

func TestClientRejectsBadKeysLocally(t *testing.T) {
	server := newNexusTestServer(t)
	for _, key := range []string{"", "has space", "line\nbreak", strings.Repeat("x", 513)} {
		if _, err := testClient(server, key).Validate(context.Background()); err == nil {
			t.Errorf("Validate with key %q succeeded", key)
		}
	}
}

func TestClientErrorMapping(t *testing.T) {
	server := newNexusTestServer(t)
	ctx := context.Background()

	server.validateCode = http.StatusUnauthorized
	if _, err := testClient(server, "k").Validate(ctx); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("401 error = %v, want ErrInvalidKey", err)
	}

	server.downloadCode = http.StatusForbidden
	if _, err := testClient(server, "k").DownloadLinks(ctx, 12, 34, DownloadSecrets{}); !errors.Is(err, ErrPremiumRequired) {
		t.Fatalf("keyless 403 error = %v, want ErrPremiumRequired", err)
	}
	if _, err := testClient(server, "k").DownloadLinks(ctx, 12, 34, DownloadSecrets{Key: "signed", Expires: "1"}); !errors.Is(err, ErrLinkExpired) {
		t.Fatalf("keyed 403 error = %v, want ErrLinkExpired", err)
	}
	if server.sawKeyQuery != "signed" {
		t.Fatalf("download_link key query = %q, want signed", server.sawKeyQuery)
	}

	server.downloadCode = http.StatusTooManyRequests
	if _, err := testClient(server, "k").DownloadLinks(ctx, 12, 34, DownloadSecrets{}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("429 error = %v, want ErrRateLimited", err)
	}
}

func TestClientRateLimitBlocksWhenExhausted(t *testing.T) {
	server := newNexusTestServer(t)
	server.rateRemaining = "0"
	client := testClient(server, "k")
	if _, err := client.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Mod(context.Background(), 12); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("exhausted error = %v, want ErrRateLimited", err)
	}
}

func TestClientModCacheAndFile(t *testing.T) {
	server := newNexusTestServer(t)
	client := testClient(server, "k")
	ctx := context.Background()
	if _, err := client.Mod(ctx, 12); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Mod(ctx, 12); err != nil {
		t.Fatal(err)
	}
	if server.modCalls != 1 {
		t.Fatalf("mod endpoint called %d times, want 1 (cached)", server.modCalls)
	}
	file, err := client.File(ctx, 12, 34)
	if err != nil {
		t.Fatal(err)
	}
	if file.FileName != "cool-mod.zip" || file.ModVersion != "2.0" {
		t.Fatalf("file = %+v", file)
	}
}

func TestClientRefusesRedirects(t *testing.T) {
	var sawAPIKeyOnRedirect string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAPIKeyOnRedirect = r.Header.Get("apikey")
		fmt.Fprint(w, `{}`)
	}))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer server.Close()
	client := NewClient("secret-key", "test")
	client.BaseURL = server.URL
	if _, err := client.Validate(context.Background()); err == nil {
		t.Fatal("redirect followed, want refusal")
	}
	if sawAPIKeyOnRedirect != "" {
		t.Fatalf("apikey forwarded to redirect target: %q", sawAPIKeyOnRedirect)
	}
}
