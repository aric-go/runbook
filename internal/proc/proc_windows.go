//go:build windows

package proc

import (
	"errors"
	"os"
	"os/exec"
)

// Windows only guarantees compilation; detached daemon lifecycle is Unix-only.
func Alive(pid int) bool { return false }

func setDetached(cmd *exec.Cmd) error {
	return errors.New("background start is not supported on Windows")
}

// SetProcessGroup is a no-op on Windows; process group signals are Unix-only.
func SetProcessGroup(cmd *exec.Cmd) error { return nil }

func SignalGroup(pid int, sig os.Signal) error {
	return errors.New("signal forwarding is not supported on Windows")
}

func KillGroup(pid int) error {
	return errors.New("process group control is not supported on Windows")
}

func killForce(pid int) error {
	return errors.New("process control is not supported on Windows")
}

// TerminateGraceful is unsupported on Windows.
func TerminateGraceful(pid int) error {
	return errors.New("process control is not supported on Windows")
}

// TerminateForce is unsupported on Windows.
func TerminateForce(pid int) error {
	return errors.New("process control is not supported on Windows")
}

// Describe is best-effort on Windows and always unavailable: process detail
// comes from ps(1), which does not exist here.
func Describe(pid int) ProcessInfo { return ProcessInfo{} }

// PortOwner is unavailable on Windows (no lsof / ss).
func PortOwner(port int) (int, string, bool) { return 0, "", false }

func ChildExitCode(err error) int {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return -1
	}
	if code := ee.ExitCode(); code >= 0 {
		return code
	}
	return 1
}
