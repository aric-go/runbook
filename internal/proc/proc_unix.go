//go:build !windows

package proc

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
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

// Describe reports the uptime and command line of pid using ps(1). It is
// best-effort: on failure the returned ProcessInfo has OK == false.
func Describe(pid int) ProcessInfo {
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "etime=", "-o", "command=").Output()
	if err != nil {
		return ProcessInfo{}
	}
	line := strings.TrimSpace(string(out))
	if line == "" {
		return ProcessInfo{}
	}
	info := ProcessInfo{OK: true}
	i := strings.IndexAny(line, " \t")
	if i < 0 {
		return info
	}
	info.Command = strings.TrimSpace(line[i:])
	if up, err := ParseEtime(line[:i]); err == nil {
		info.Uptime = up
	}
	return info
}

// PortOwner returns the PID and command name of the listener on port, using
// lsof first and falling back to ss. ok is false when neither tool is present.
func PortOwner(port int) (int, string, bool) {
	if pid, name, ok := ownerFromLsof(port); ok {
		return pid, name, true
	}
	return ownerFromSS(port)
}

func ownerFromLsof(port int) (int, string, bool) {
	lsof, err := exec.LookPath("lsof")
	if err != nil {
		return 0, "", false
	}
	out, err := exec.Command(lsof, "-nP", fmt.Sprintf("-iTCP:%d", port), "-sTCP:LISTEN", "-Fpc").Output()
	if err != nil {
		return 0, "", false
	}
	return parseLsofFields(string(out))
}

func ownerFromSS(port int) (int, string, bool) {
	ss, err := exec.LookPath("ss")
	if err != nil {
		return 0, "", false
	}
	out, err := exec.Command(ss, "-ltnp").Output()
	if err != nil {
		return 0, "", false
	}
	suffix := ":" + strconv.Itoa(port)
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || !strings.HasSuffix(fields[3], suffix) {
			continue
		}
		if m := ssPidRe.FindStringSubmatch(line); m != nil {
			if pid, err := strconv.Atoi(m[1]); err == nil {
				return pid, "", true
			}
		}
	}
	return 0, "", false
}

// ssPidRe extracts pid=NNN from ss -ltnp's users:(("name",pid=NNN,fd=K)) column.
var ssPidRe = regexp.MustCompile(`pid=(\d+)`)
