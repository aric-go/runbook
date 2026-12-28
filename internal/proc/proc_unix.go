//go:build !windows

package proc

import (
	"errors"
	"os/exec"
	"syscall"
)

// Alive reports whether a process with the given PID exists.
func Alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func setDetached(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return nil
}

func killForce(pid int) error {
	return syscall.Kill(pid, syscall.SIGKILL)
}
