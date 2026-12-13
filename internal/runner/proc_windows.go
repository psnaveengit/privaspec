//go:build windows

package runner

import (
	"os/exec"
	"syscall"
)

// prepareCmd hides the child console window on Windows (logs are shown in the GUI).
func prepareCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
