//go:build windows

package proc

import (
	"errors"
	"os/exec"
)

// Windows only guarantees compilation; detached daemon lifecycle is Unix-only.
func Alive(pid int) bool { return false }

func setDetached(cmd *exec.Cmd) error {
	return errors.New("background start is not supported on Windows")
}

func killForce(pid int) error {
	return errors.New("process control is not supported on Windows")
}
