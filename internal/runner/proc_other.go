//go:build !windows

package runner

import "os/exec"

func prepareCmd(cmd *exec.Cmd) {}
