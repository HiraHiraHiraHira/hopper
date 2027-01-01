//go:build windows

package runner

import (
	"os/exec"
	"syscall"
)

// hideWindow prevents a console window from flashing when the desktop app
// spawns an external runner on Windows.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
