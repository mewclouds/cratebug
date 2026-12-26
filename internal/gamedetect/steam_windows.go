package gamedetect

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

func steamRoots() ([]string, error) {
	var roots []string
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE)
	if err == nil {
		value, _, readErr := key.GetStringValue("SteamPath")
		if closeErr := key.Close(); closeErr != nil {
			return nil, closeErr
		}
		if readErr != nil && !errors.Is(readErr, registry.ErrNotExist) {
			return nil, readErr
		}
		if filepath.IsAbs(value) {
			roots = append(roots, filepath.FromSlash(value))
		}
	} else if !errors.Is(err, registry.ErrNotExist) {
		return nil, err
	}
	for _, variable := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if prefix := os.Getenv(variable); filepath.IsAbs(prefix) {
			roots = append(roots, filepath.Join(prefix, "Steam"))
		}
	}
	return roots, nil
}
