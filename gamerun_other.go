//go:build !windows && !linux

package main

func platformGameRunning() bool {
	return false
}
