//go:build linux

package gamerun

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// 15-character truncated process name assigned by Wine to marvel-win64-shipping.exe.
const wineTruncatedComm = "marvel-win64-sh"

func platformGameRunning() (bool, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !isNumericPID(entry.Name()) {
			continue
		}
		pidDir := filepath.Join("/proc", entry.Name())
		commBytes, err := os.ReadFile(filepath.Join(pidDir, "comm"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		comm := strings.TrimSpace(string(commBytes))
		cmdlineBytes, err := os.ReadFile(filepath.Join(pidDir, "cmdline"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		if isMarvelRivalsLinuxProcess(comm, cmdlineBytes) {
			return true, nil
		}
	}
	return false, nil
}

func isNumericPID(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isMarvelRivalsLinuxProcess(comm string, cmdlineBytes []byte) bool {
	isCommMatch := strings.EqualFold(comm, wineTruncatedComm) || isMarvelRivalsProcess(comm)

	var tokens []string
	for _, token := range bytes.Split(cmdlineBytes, []byte{0}) {
		cleaned := strings.Trim(strings.TrimSpace(string(token)), `"`)
		cleaned = strings.Trim(cleaned, "'")
		if cleaned != "" {
			tokens = append(tokens, cleaned)
		}
	}
	if len(tokens) == 0 {
		return isCommMatch
	}
	if isMarvelRivalsPath(tokens[0]) {
		return true
	}
	if isWineLoader(tokens[0]) {
		for _, arg := range tokens[1:] {
			if strings.HasPrefix(arg, "-") || (strings.HasPrefix(arg, "/") && !strings.Contains(arg, `\`) && !strings.Contains(arg, ".exe")) {
				continue
			}
			if isMarvelRivalsPath(arg) {
				return true
			}
		}
	}
	if isCommMatch {
		for _, arg := range tokens {
			if isMarvelRivalsPath(arg) {
				return true
			}
		}
		return true
	}
	return false
}
