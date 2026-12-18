package nexus

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	// Protocol-handler arguments and pasted site URLs should be short;
	// anything huge is a paste error or an injection payload.
	maxRawURLBytes = 2048

	redactedQuery     = "?<redacted>"
	unparseableURL    = "<unparseable URL>"
	nxmScheme         = "nxm"
	oauthHost         = "oauth"
	premiumHost       = "premium"
	collectionsMarker = "/collections"
)

// Matches /mods/<id>/files/<id> with optional trailing slash. Case-insensitive
// because some handlers rewrite path case.
var nxmModFilePath = regexp.MustCompile(`(?i)^/mods/(\d+)/files/(\d+)/?$`)

// Parses an nxm:// download link. Premium is false when key or expires is
// present and true when both are absent. Signing parameters are returned
// separately so they never sit on DownloadRequest.
func ParseDownloadURL(raw string) (DownloadRequest, DownloadSecrets, error) {
	if err := checkRawURL(raw); err != nil {
		return DownloadRequest{}, DownloadSecrets{}, err
	}

	u, err := url.Parse(raw)
	if err != nil {
		return DownloadRequest{}, DownloadSecrets{}, fmt.Errorf("nexus: invalid download URL")
	}
	if u.Scheme != nxmScheme {
		return DownloadRequest{}, DownloadSecrets{}, fmt.Errorf("nexus: unsupported URL scheme %q", u.Scheme)
	}
	if u.User != nil {
		return DownloadRequest{}, DownloadSecrets{}, fmt.Errorf("nexus: download URL must not include userinfo")
	}

	if err := unsupportedNXM(u); err != nil {
		return DownloadRequest{}, DownloadSecrets{}, err
	}

	host := strings.ToLower(u.Hostname())
	if host != GameDomain {
		return DownloadRequest{}, DownloadSecrets{}, fmt.Errorf("%w (%s)", ErrWrongGame, host)
	}

	parts := nxmModFilePath.FindStringSubmatch(u.Path)
	if parts == nil {
		return DownloadRequest{}, DownloadSecrets{}, fmt.Errorf("nexus: download URL is missing mod or file id")
	}

	modID, err := strconv.Atoi(parts[1])
	if err != nil || modID <= 0 {
		return DownloadRequest{}, DownloadSecrets{}, fmt.Errorf("nexus: invalid mod id")
	}
	fileID, err := strconv.Atoi(parts[2])
	if err != nil || fileID <= 0 {
		return DownloadRequest{}, DownloadSecrets{}, fmt.Errorf("nexus: invalid file id")
	}

	query := u.Query()
	secrets := DownloadSecrets{
		Key:     query.Get("key"),
		Expires: query.Get("expires"),
	}
	return DownloadRequest{
		Game:    GameDomain,
		ModID:   modID,
		FileID:  fileID,
		Premium: secrets.Key == "" && secrets.Expires == "",
	}, secrets, nil
}

// Returns the first os.Args-style element that parses as an nxm:// download
// link. Junk, Windows paths, and flags are skipped rather than reported.
func FirstDownloadURL(args []string) string {
	for _, raw := range args {
		if _, _, err := ParseDownloadURL(raw); err == nil {
			return raw
		}
	}
	return ""
}

// Rewrites a URL for error text. On parse failure the literal placeholder
// is returned so raw input — which may carry signing secrets — is never
// echoed. A query string is replaced by structure, not by parameter name.
func redactURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return unparseableURL
	}
	out := u.Scheme + "://" + u.Host + u.Path
	if u.RawQuery != "" {
		out += redactedQuery
	}
	return out
}

func checkRawURL(raw string) error {
	if raw == "" {
		return fmt.Errorf("nexus: empty URL")
	}
	if len(raw) > maxRawURLBytes {
		return fmt.Errorf("nexus: URL exceeds %d characters", maxRawURLBytes)
	}
	// A quote would break out of the protocol handler's "%1" argument.
	if strings.Contains(raw, `"`) {
		return fmt.Errorf("nexus: URL contains an unsafe character")
	}
	return nil
}

func unsupportedNXM(u *url.URL) error {
	host := strings.ToLower(u.Hostname())
	path := strings.ToLower(u.EscapedPath())
	if host == oauthHost {
		return fmt.Errorf("nexus: OAuth callback links are not supported")
	}
	if host == premiumHost {
		return fmt.Errorf("nexus: premium links are not supported")
	}
	if strings.Contains(path, collectionsMarker) {
		return fmt.Errorf("nexus: collection links are not supported")
	}
	return nil
}
