//go:build !windows

package pakbridge

import "os/exec"

func hideWindow(cmd *exec.Cmd) {}
