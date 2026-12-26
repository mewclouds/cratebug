package gamedetect

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Launcher string

const (
	Steam Launcher = "Steam"
	Epic  Launcher = "Epic"
)

func Find(launcher Launcher) (string, error) {
	switch launcher {
	case Steam:
		roots, err := steamRoots()
		if err != nil {
			return "", err
		}
		return findSteam(roots)
	case Epic:
		data := os.Getenv("ProgramData")
		if data == "" {
			return "", errors.New("the Epic Games launcher manifest folder is unavailable")
		}
		return findEpic(filepath.Join(data, "Epic", "EpicGamesLauncher", "Data", "Manifests"))
	default:
		return "", errors.New("choose Steam or Epic")
	}
}

func steamLibraries(vdf string) []string {
	var roots []string
	for line := range strings.SplitSeq(vdf, "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), `"path"`)
		if ok {
			path := strings.ReplaceAll(strings.Trim(strings.TrimSpace(value), `"`), `\\`, `\`)
			if filepath.IsAbs(path) {
				roots = append(roots, path)
			}
		}
	}
	return roots
}

func findSteam(roots []string) (string, error) {
	libraries := append([]string(nil), roots...)
	for _, root := range roots {
		data, err := os.ReadFile(filepath.Join(root, "steamapps", "libraryfolders.vdf"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("read Steam library folders: %w", err)
		}
		libraries = append(libraries, steamLibraries(string(data))...)
	}
	var installs []string
	for _, root := range libraries {
		if filepath.IsAbs(root) {
			installs = append(installs, filepath.Join(root, "steamapps", "common", "MarvelRivals"))
		}
	}
	return findMods(Steam, installs)
}

func findEpic(dir string) (string, error) {
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read Epic launcher manifests: %w", err)
	}
	var installs []string
	for _, file := range files {
		if !file.Type().IsRegular() || !strings.EqualFold(filepath.Ext(file.Name()), ".item") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("read Epic launcher manifest: %w", err)
		}
		var item struct {
			DisplayName, InstallLocation, CatalogNamespace, MainGameAppName string
			Incomplete                                                      bool `json:"bIsIncompleteInstall"`
		}
		if json.Unmarshal(data, &item) != nil || item.Incomplete || item.MainGameAppName != "" || !filepath.IsAbs(item.InstallLocation) {
			continue
		}
		if strings.EqualFold(item.DisplayName, "Marvel Rivals") || item.CatalogNamespace == "38e211ced4e448a5a653a8d1e13fef18" {
			installs = append(installs, item.InstallLocation)
		}
	}
	return findMods(Epic, installs)
}

func findMods(launcher Launcher, installs []string) (string, error) {
	var missing string
	for _, install := range installs {
		paks := filepath.Join(install, "MarvelGame", "Marvel", "Content", "Paks")
		info, err := os.Stat(paks)
		if errors.Is(err, os.ErrNotExist) || (err == nil && !info.IsDir()) {
			continue
		}
		if err != nil {
			return "", err
		}
		path := filepath.Join(paks, "~mods")
		info, err = os.Stat(path)
		switch {
		case err == nil && info.IsDir():
			return path, nil
		case err == nil:
			return "", fmt.Errorf("%s is a file, not a folder", path)
		case !errors.Is(err, os.ErrNotExist):
			return "", err
		}
		missing = path
	}
	if missing != "" {
		return "", fmt.Errorf("found Marvel Rivals through %s, but %s does not exist", launcher, missing)
	}
	return "", fmt.Errorf("could not find Marvel Rivals through %s", launcher)
}
