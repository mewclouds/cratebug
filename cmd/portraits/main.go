// Command portraits downloads Marvel Rivals hero avatars and skin icons from
// Rivalskins and writes them as WebP files named after their IDs.
//
//	go run ./cmd/portraits            # fetch what is missing
//	go run ./cmd/portraits -force     # fetch and re-encode everything
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/image/webp"

	"cratebug-viva/internal/modtype"
)

const (
	avatarTemplate = "https://rivalskins.com/wp-content/uploads/marvel-assets/ui/heroes/avatar/%s_avatar.png"
	heroTemplate   = "https://rivalskins.com/hero/%s/"
	userAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64)"
)

// costumeIcon captures the icon URL and its alt text, which repeats the skin name.
var costumeIcon = regexp.MustCompile(`<img[^>]+src="(https://rivalskins\.com/wp-content/uploads/marvel-assets/items/costume/[^"]+/img_icon_[^"]+\.png)"[^>]*alt="([^"]+)"`)

type skin struct {
	id     string
	name   string
	clean  string
	tokens string
}

type hero struct {
	id    string
	name  string
	slugs []string
	skins []skin
}

type job struct {
	kind string
	file string
	urls []string
}

func main() {
	out := flag.String("out", "assets", "directory for the generated WebP files")
	force := flag.Bool("force", false, "re-download and re-encode files that already exist")
	workers := flag.Int("jobs", runtime.NumCPU(), "concurrent downloads")
	size := flag.Int("size", 128, "portrait size in pixels")
	quality := flag.Int("quality", 82, "WebP quality")
	cache := flag.String("cache", "", "character table cache file")
	flag.Parse()
	if err := run(context.Background(), *out, *force, *workers, *size, *quality, *cache); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, out string, force bool, workers, size, quality int, cache string) error {
	if workers < 1 {
		return errors.New("-jobs must be at least 1")
	}
	magick, err := findMagick()
	if err != nil {
		return err
	}
	if cache == "" {
		cache, err = defaultCache()
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		return err
	}
	table, err := modtype.LoadCharacterTable(ctx, cache)
	if err != nil {
		return fmt.Errorf("load character table: %w", err)
	}
	heroes := playable(table)
	if len(heroes) == 0 {
		return errors.New("the character table listed no playable heroes")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}

	var avatars, pages []job
	missing := map[string]map[string]bool{}
	skipped := 0
	for _, each := range heroes {
		if force || !exists(filepath.Join(out, each.id+".webp")) {
			avatars = append(avatars, job{kind: "hero", file: each.id + ".webp", urls: avatarURLs(each)})
		} else {
			skipped++
		}
		wanted := map[string]bool{}
		for _, eachSkin := range each.skins {
			if !force && exists(filepath.Join(out, eachSkin.id+".webp")) {
				skipped++
				continue
			}
			wanted[eachSkin.id] = true
		}
		if len(wanted) > 0 {
			pages = append(pages, job{kind: each.id})
			missing[each.id] = wanted
		}
	}
	fmt.Printf("table: %d heroes, %d skins; %d files already present; %d heroes need a page\n", len(heroes), countSkins(heroes), skipped, len(pages))

	client := &http.Client{Timeout: 45 * time.Second}
	icons := fetchPages(ctx, client, heroes, pages, missing, min(workers, 8))
	downloads := append(avatars, icons...)
	if len(downloads) == 0 {
		fmt.Println("nothing to download")
		return nil
	}
	ok, failures := download(ctx, client, downloads, out, workers, magick, size, quality)
	fmt.Printf("downloaded %d of %d; %d files already present\n", ok, len(downloads), skipped)
	if len(failures) > 0 {
		return fmt.Errorf("%d download(s) failed:\n%s", len(failures), strings.Join(failures, "\n"))
	}
	return nil
}

func countSkins(heroes []hero) int {
	total := 0
	for _, each := range heroes {
		total += len(each.skins)
	}
	return total
}

func playable(table modtype.CharacterTable) []hero {
	byHero := map[string][]skin{}
	for id, reference := range table.Skins {
		byHero[reference.CharacterID] = append(byHero[reference.CharacterID], skin{id: id, name: reference.SkinName, clean: clean(reference.SkinName), tokens: tokens(reference.SkinName)})
	}
	var heroes []hero
	for id, name := range table.CharacterNames {
		number, err := strconv.Atoi(id)
		if err != nil || number < 1011 || number > 1066 {
			continue
		}
		if strings.Contains(name, "(Old)") || strings.Contains(name, "(For Dev)") || strings.Contains(name, "Proxy") || strings.Contains(name, "Upcoming") {
			continue
		}
		skins := byHero[id]
		sort.Slice(skins, func(i, j int) bool { return skins[i].id < skins[j].id })
		heroes = append(heroes, hero{id: id, name: name, slugs: slugs(name), skins: skins})
	}
	sort.Slice(heroes, func(i, j int) bool { return heroes[i].id < heroes[j].id })
	return heroes
}

func defaultCache() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "cratebug", "character-ids.json"), nil
}

func fetchPages(ctx context.Context, client *http.Client, heroes []hero, pages []job, missing map[string]map[string]bool, workers int) []job {
	byID := map[string]hero{}
	for _, each := range heroes {
		byID[each.id] = each
	}
	var mu sync.Mutex
	var icons []job
	var wg sync.WaitGroup
	queue := make(chan job)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for page := range queue {
				each := byID[page.kind]
				urls := make([]string, len(each.slugs))
				for index, eachSlug := range each.slugs {
					urls[index] = fmt.Sprintf(heroTemplate, eachSlug)
				}
				body, err := fetchFirst(ctx, client, urls)
				if err != nil {
					fmt.Printf("  page %s: %v\n", each.name, err)
					continue
				}
				found := matchIcons(body, each, missing[each.id])
				mu.Lock()
				icons = append(icons, found...)
				mu.Unlock()
			}
		}()
	}
	for _, page := range pages {
		queue <- page
	}
	close(queue)
	wg.Wait()
	return dedupe(icons)
}

// matchIcons pairs costume icons on a hero page with skin IDs by name. An exact
// match wins; then the longest name contained in the alt text; then the closest
// spelling, because the community table misspells some skins.
func matchIcons(body []byte, each hero, wanted map[string]bool) []job {
	var found []job
	seen := map[string]bool{}
	for _, match := range costumeIcon.FindAllSubmatch(body, -1) {
		url, alt := string(match[1]), html.UnescapeString(string(match[2]))
		id := bestSkin(each.skins, clean(alt), tokens(alt))
		if id == "" || seen[id] || !wanted[id] {
			continue
		}
		seen[id] = true
		found = append(found, job{kind: "skin", file: id + ".webp", urls: []string{url}})
	}
	return found
}

func bestSkin(skins []skin, alt, altTokens string) string {
	for _, candidate := range skins {
		if candidate.clean == alt {
			return candidate.id
		}
	}
	longest, matched := 0, ""
	for _, candidate := range skins {
		if len(candidate.clean) <= longest || candidate.clean == "" {
			continue
		}
		if strings.Contains(alt, candidate.clean) || strings.Contains(candidate.clean, alt) {
			longest, matched = len(candidate.clean), candidate.id
		}
	}
	if matched != "" {
		return matched
	}
	// Names are sometimes reordered between the table and the site, as in
	// "2099: SPIDER-PUNK" against "Spider-Punk 2099".
	for _, candidate := range skins {
		if candidate.tokens != "" && candidate.tokens == altTokens {
			return candidate.id
		}
	}
	closest, distance := "", 3
	for _, candidate := range skins {
		if value := edits(alt, candidate.clean, distance); value < distance {
			closest, distance = candidate.id, value
		}
	}
	return closest
}

// tokens sorts the digit runs and words in name, so word order stops mattering.
func tokens(name string) string {
	var words []string
	var word strings.Builder
	for _, character := range name {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') {
			word.WriteRune(character)
			continue
		}
		if word.Len() > 0 {
			words = append(words, word.String())
			word.Reset()
		}
	}
	if word.Len() > 0 {
		words = append(words, word.String())
	}
	sort.Strings(words)
	return strings.Join(words, " ")
}

// edits returns the Levenshtein distance between a and b, or limit when it is
// at least limit.
func edits(a, b string, limit int) int {
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a)-len(b) >= limit {
		return limit
	}
	previous := make([]int, len(b)+1)
	current := make([]int, len(b)+1)
	for index := range previous {
		previous[index] = index
	}
	for i := 1; i <= len(a); i++ {
		current[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			current[j] = min(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
		}
		previous, current = current, previous
	}
	return previous[len(b)]
}

func download(ctx context.Context, client *http.Client, jobs []job, out string, workers int, magick string, size, quality int) (int, []string) {
	var ok atomic.Int64
	var mu sync.Mutex
	var failures []string
	var wg sync.WaitGroup
	queue := make(chan job)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range queue {
				if err := fetchOne(ctx, client, item, out, magick, size, quality); err != nil {
					mu.Lock()
					failures = append(failures, fmt.Sprintf("  %s: %v", item.file, err))
					mu.Unlock()
					continue
				}
				ok.Add(1)
			}
		}()
	}
	for _, item := range jobs {
		queue <- item
	}
	close(queue)
	wg.Wait()
	sort.Strings(failures)
	return int(ok.Load()), failures
}

func fetchOne(ctx context.Context, client *http.Client, item job, out, magick string, size, quality int) error {
	body, err := fetchFirst(ctx, client, item.urls)
	if err != nil {
		return err
	}
	source, err := os.CreateTemp("", "portrait-*.png")
	if err != nil {
		return err
	}
	defer os.Remove(source.Name())
	if _, err := source.Write(body); err != nil {
		return errors.Join(err, source.Close())
	}
	if err := source.Close(); err != nil {
		return err
	}
	target, err := os.CreateTemp(out, ".portrait-*.webp")
	if err != nil {
		return err
	}
	name := target.Name()
	if err := target.Close(); err != nil {
		return errors.Join(err, os.Remove(name))
	}
	// "128x128>" shrinks only, so the smaller source avatars keep their quality.
	command := exec.CommandContext(ctx, magick, source.Name(), "-strip",
		"-resize", fmt.Sprintf("%dx%d>", size, size),
		"-quality", strconv.Itoa(quality), "-define", "webp:method=6", name)
	if output, err := command.CombinedOutput(); err != nil {
		return errors.Join(fmt.Errorf("magick: %w: %s", err, strings.TrimSpace(string(output))), os.Remove(name))
	}
	if err := verify(name); err != nil {
		return errors.Join(err, os.Remove(name))
	}
	if err := os.Rename(name, filepath.Join(out, item.file)); err != nil {
		return errors.Join(err, os.Remove(name))
	}
	return nil
}

func verify(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	config, err := webp.DecodeConfig(file)
	if err != nil {
		return fmt.Errorf("%s is not a WebP image: %w", filepath.Base(path), err)
	}
	if config.Width == 0 || config.Height == 0 {
		return fmt.Errorf("%s is empty", filepath.Base(path))
	}
	return nil
}

func fetchFirst(ctx context.Context, client *http.Client, urls []string) ([]byte, error) {
	var err error
	for _, url := range urls {
		var body []byte
		body, err = get(ctx, client, url)
		if err == nil {
			return body, nil
		}
		if !errors.Is(err, errNotFound) {
			return nil, err
		}
	}
	return nil, err
}

// errNotFound marks a URL that does not exist, as opposed to a transient failure.
var errNotFound = errors.New("not found")

func get(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	delay := time.Second
	var last error
	for attempt := range 3 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
			delay *= 2
		}
		body, err := getOnce(ctx, client, url)
		if err == nil {
			return body, nil
		}
		last = err
		if errors.Is(err, errNotFound) && attempt > 0 {
			break
		}
	}
	return nil, last
}

func getOnce(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%s: %w", url, errNotFound)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %s", url, response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if len(body) < 100 {
		return nil, fmt.Errorf("%s: the response was too small to be an image", url)
	}
	return body, nil
}

// findMagick also looks in the usual Windows install folders, because a fresh
// winget install is not on PATH until the terminal restarts. Windows' own
// convert.exe is rejected by the version check.
func findMagick() (string, error) {
	var candidates []string
	for _, name := range []string{"magick", "magick.exe", "convert"} {
		if path, err := exec.LookPath(name); err == nil {
			candidates = append(candidates, path)
		}
	}
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		if root == "" {
			continue
		}
		matches, _ := filepath.Glob(filepath.Join(root, "ImageMagick*", "magick.exe"))
		candidates = append(candidates, matches...)
	}
	for _, path := range candidates {
		if output, err := exec.Command(path, "-version").Output(); err == nil && strings.Contains(string(output), "ImageMagick") {
			return path, nil
		}
	}
	return "", errors.New("ImageMagick not found: run 'winget install -e --id ImageMagick.ImageMagick' and reopen the terminal")
}

// slugs returns the page and avatar names to try, most specific first. Some hero
// pages use underscores (elsa_bloodstone), and a name with a parenthetical, such
// as "Iron Fist (Lin Lie)", also tries the short form.
func slugs(name string) []string {
	var list []string
	add := func(value string) {
		if value == "" {
			return
		}
		for _, existing := range list {
			if existing == value {
				return
			}
		}
		list = append(list, value)
	}
	base := slug(name)
	add(base)
	if strings.Contains(base, "-") {
		add(strings.ReplaceAll(base, "-", "_"))
	}
	if index := strings.Index(name, " ("); index > 0 {
		short := slug(name[:index])
		add(short)
		if strings.Contains(short, "-") {
			add(strings.ReplaceAll(short, "-", "_"))
		}
	}
	return list
}

func avatarURLs(each hero) []string {
	urls := make([]string, len(each.slugs))
	for index, eachSlug := range each.slugs {
		urls[index] = fmt.Sprintf(avatarTemplate, eachSlug)
	}
	return urls
}

func slug(name string) string {
	normalized := strings.ToLower(strings.TrimSpace(name))
	special := map[string]string{
		"cloak & dagger":   "cloak-and-dagger",
		"mister fantastic": "mister-fantastic",
		"mr fantastic":     "mister-fantastic",
		"mr. fantastic":    "mister-fantastic",
		"the punisher":     "the-punisher",
		"punisher":         "the-punisher",
	}
	if value, ok := special[normalized]; ok {
		return value
	}
	if strings.HasPrefix(normalized, "jeff the land") {
		return "jeff-the-land-shark"
	}
	var builder strings.Builder
	lastDash := true
	for _, character := range normalized {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') {
			builder.WriteRune(character)
			lastDash = false
			continue
		}
		if !lastDash {
			builder.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(builder.String(), "-")
}

func clean(name string) string {
	var builder strings.Builder
	for _, character := range strings.ToLower(name) {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') {
			builder.WriteRune(character)
		}
	}
	return builder.String()
}

func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Size() > 0
}

func dedupe(jobs []job) []job {
	seen := map[string]bool{}
	var unique []job
	for index := len(jobs) - 1; index >= 0; index-- {
		if seen[jobs[index].file] {
			continue
		}
		seen[jobs[index].file] = true
		unique = append(unique, jobs[index])
	}
	for i, j := 0, len(unique)-1; i < j; i, j = i+1, j-1 {
		unique[i], unique[j] = unique[j], unique[i]
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i].file < unique[j].file })
	return unique
}
