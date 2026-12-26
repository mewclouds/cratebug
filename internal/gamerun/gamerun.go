package gamerun

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Game-running detection adapted from Kuusouu/Cratebug: Marvel Rivals is
// identified by its shipping executable name, independent of install path.

const marvelRivalsExecutable = "marvel-win64-shipping.exe"

func isMarvelRivalsProcess(processName string) bool {
	return strings.EqualFold(processName, marvelRivalsExecutable)
}

func isMarvelRivalsPath(path string) bool {
	normalized := strings.ReplaceAll(path, `\`, "/")
	return isMarvelRivalsProcess(filepath.Base(normalized))
}

func isWineLoader(path string) bool {
	normalized := strings.ReplaceAll(path, `\`, "/")
	base := strings.ToLower(filepath.Base(normalized))
	base = strings.TrimSuffix(base, ".exe")
	switch base {
	case "wine", "wine64", "wine-preloader", "wine64-preloader", "wineserver", "proton":
		return true
	default:
		return false
	}
}

// Running reports whether Marvel Rivals is running. Tests replace it to
// exercise library operations without inspecting the user's processes.
var Running = platformGameRunning

func Check() error {
	running, err := Running()
	if err != nil {
		return fmt.Errorf("Could not check whether Marvel Rivals is running: %w", err)
	}
	if running {
		return errors.New("Close Marvel Rivals before changing mods.")
	}
	return nil
}
