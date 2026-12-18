package nexus

import (
	"errors"
	"strings"
	"testing"
)

func TestParseDownloadURLSignedLink(t *testing.T) {
	req, secrets, err := ParseDownloadURL("nxm://marvelrivals/mods/12/files/34?key=abc&expires=999")
	if err != nil {
		t.Fatal(err)
	}
	if req.Game != "marvelrivals" || req.ModID != 12 || req.FileID != 34 {
		t.Fatalf("request = %+v", req)
	}
	if req.Premium {
		t.Fatal("signed link marked premium")
	}
	if secrets.Key != "abc" || secrets.Expires != "999" {
		t.Fatalf("secrets = %+v", secrets)
	}
}

func TestParseDownloadURLPremiumLinkHasNoSecrets(t *testing.T) {
	req, secrets, err := ParseDownloadURL("nxm://marvelrivals/mods/1/files/2")
	if err != nil {
		t.Fatal(err)
	}
	if !req.Premium || secrets.Key != "" || secrets.Expires != "" {
		t.Fatalf("request = %+v secrets = %+v", req, secrets)
	}
}

func TestParseDownloadURLRejects(t *testing.T) {
	for _, raw := range []string{
		"",
		"https://www.nexusmods.com/marvelrivals/mods/1/files/2",
		"nxm://skyrimspecialedition/mods/1/files/2",
		"nxm://oauth/mods/1/files/2",
		"nxm://premium/mods/1/files/2",
		"nxm://marvelrivals/collections/1/mods/1/files/2",
		"nxm://user@marvelrivals/mods/1/files/2",
		"nxm://marvelrivals/mods/1",
		"nxm://marvelrivals/mods/0/files/2",
		`nxm://marvelrivals/mods/1/files/2?key="x"`,
		"nxm://marvelrivals/mods/1/files/2?" + strings.Repeat("k", 2100),
	} {
		if _, _, err := ParseDownloadURL(raw); err == nil {
			t.Errorf("ParseDownloadURL(%q) succeeded, want an error", raw)
		}
	}
}

func TestParseDownloadURLWrongGameIsTyped(t *testing.T) {
	_, _, err := ParseDownloadURL("nxm://fallout4/mods/1/files/2")
	if !errors.Is(err, ErrWrongGame) {
		t.Fatalf("error = %v, want ErrWrongGame", err)
	}
}

func TestFirstDownloadURLSkipsJunk(t *testing.T) {
	got := FirstDownloadURL([]string{"--updated", `C:\Apps\Cratebug\cratebug.exe`, "nxm://marvelrivals/mods/9/files/8?key=k&expires=1", "nxm://marvelrivals/mods/1/files/1"})
	if got != "nxm://marvelrivals/mods/9/files/8?key=k&expires=1" {
		t.Fatalf("FirstDownloadURL = %q", got)
	}
	if got := FirstDownloadURL([]string{"--updated"}); got != "" {
		t.Fatalf("FirstDownloadURL without a link = %q, want empty", got)
	}
}

func TestRedactURLHidesQuery(t *testing.T) {
	got := redactURL("nxm://marvelrivals/mods/1/files/2?key=SENTINEL&expires=SENTINEL")
	if strings.Contains(got, "SENTINEL") || !strings.Contains(got, "?<redacted>") {
		t.Fatalf("redactURL = %q", got)
	}
	if got := redactURL("://broken"); got != unparseableURL {
		t.Fatalf("redactURL(broken) = %q", got)
	}
}
