//go:build windows

package hardware

import (
	"context"
	"os/exec"
	"syscall"
)

// hiddenCommand runs helper tools (nvidia-smi, powershell, tasklist) without
// flashing a console window on Windows.
func hiddenCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd
}
