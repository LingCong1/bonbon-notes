//go:build !windows

package completion

import "os/exec"

func hideConsole(cmd *exec.Cmd) {}
