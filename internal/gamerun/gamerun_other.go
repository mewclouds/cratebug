//go:build !windows && !linux

package gamerun

func platformGameRunning() (bool, error) {
	return false, nil
}
