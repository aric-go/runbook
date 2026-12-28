//go:build !windows

package proc

import (
	"errors"
	"fmt"
	"os"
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

// SetProcessGroup puts a foreground child in its own process group (keeping the
// controlling terminal) so signals can be forwarded to the entire process tree.
func SetProcessGroup(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return nil
}

// SignalGroup sends sig to every process in the group led by pid.
func SignalGroup(pid int, sig os.Signal) error {
	s, ok := sig.(syscall.Signal)
	if !ok {
		return fmt.Errorf("unsupported signal %v", sig)
	}
	return syscall.Kill(-pid, s)
}

// KillGroup force-kills every process in the group led by pid.
func KillGroup(pid int) error {
	return syscall.Kill(-pid, syscall.SIGKILL)
}

func killForce(pid int) error {
	return syscall.Kill(pid, syscall.SIGKILL)
}

// TerminateGraceful requests a graceful shutdown of the process group led by
// pid (falling back to the single process). An already-gone target is success.
func TerminateGraceful(pid int) error {
	return signalGroupOrPID(pid, syscall.SIGTERM)
}

// TerminateForce force-kills the process group led by pid (falling back to the
// single process). An already-gone target is success.
func TerminateForce(pid int) error {
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if err == nil || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return killForce(pid)
}

func signalGroupOrPID(pid int, sig syscall.Signal) error {
	err := syscall.Kill(-pid, sig)
	if err == nil || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	if err := syscall.Kill(pid, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

// ChildExitCode returns the child's exit code, or 128+signal when terminated
// by a signal, or -1 when err is not an ExitError.
func ChildExitCode(err error) int {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return -1
	}
	if code := ee.ExitCode(); code >= 0 {
		return code
	}
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return 1
}
