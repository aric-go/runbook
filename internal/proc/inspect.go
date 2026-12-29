package proc

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// Status describes the process recorded in a PID file.
type Status struct {
	PID     int
	Alive   bool
	Since   time.Time // PID file mtime: when the daemon was (last) written
	PidFile string
}

// Inspect reads pidFile and reports whether the recorded process is alive. A
// missing file yields the zero Status (PID 0); an unreadable or malformed file
// is an error, so callers can tell "never started" from "garbage in the file".
func Inspect(pidFile string) (Status, error) {
	st := Status{PidFile: pidFile}
	pid, err := ReadPID(pidFile)
	if err != nil {
		return st, err
	}
	if pid == 0 {
		return st, nil
	}
	st.PID = pid
	st.Alive = Alive(pid)
	if info, err := os.Stat(pidFile); err == nil {
		st.Since = info.ModTime()
	}
	return st, nil
}

// ProcessInfo is best-effort detail about a running PID (see Describe).
type ProcessInfo struct {
	OK      bool
	Uptime  time.Duration
	Command string
}

// FreePort asks the kernel for a free TCP port on the loopback interface and
// releases it right away. A tiny TOCTOU window remains before the caller binds
// it; failed starts print the chosen port so a conflict is easy to spot.
func FreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("pick free port: %w", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if err := l.Close(); err != nil {
		return 0, fmt.Errorf("release free port: %w", err)
	}
	return port, nil
}

// PortInUse reports whether something is listening on port. The dial probes
// come first because a bind alone cannot settle it: on macOS a listener on
// 127.0.0.1:p does not block binding 0.0.0.0:p (SO_REUSEADDR semantics), while
// a wildcard listener does not always answer on loopback. A failed wildcard
// bind therefore only counts when both dial probes came back empty.
func PortInUse(port int) bool {
	if dialable(fmt.Sprintf("127.0.0.1:%d", port)) || dialable(fmt.Sprintf("[::1]:%d", port)) {
		return true
	}
	l, err := net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", port))
	if err == nil {
		_ = l.Close()
		return false
	}
	if os.IsPermission(err) {
		// Cannot bind a privileged port as a non-root user; trust the dials.
		return false
	}
	return true
}

func dialable(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// ParseEtime parses the elapsed-time formats ps(1) prints: [[dd-]hh:]mm:ss.
func ParseEtime(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty etime")
	}
	days := 0
	if i := strings.Index(s, "-"); i > 0 {
		d, err := strconv.Atoi(s[:i])
		if err != nil {
			return 0, fmt.Errorf("parse etime %q: %w", s, err)
		}
		days, s = d, s[i+1:]
	}
	parts := strings.Split(s, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, fmt.Errorf("parse etime %q: expected [[dd-]hh:]mm:ss", s)
	}
	nums := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return 0, fmt.Errorf("parse etime %q: %w", s, err)
		}
		nums[i] = n
	}
	h, m, sec := 0, nums[0], nums[1]
	if len(nums) == 3 {
		h, m, sec = nums[0], nums[1], nums[2]
	}
	if sec >= 60 || m >= 60 {
		return 0, fmt.Errorf("parse etime %q: out of range", s)
	}
	return time.Duration(days)*24*time.Hour +
		time.Duration(h)*time.Hour +
		time.Duration(m)*time.Minute +
		time.Duration(sec)*time.Second, nil
}

// FormatUptime renders a duration the way ps(1) prints elapsed time.
func FormatUptime(d time.Duration) string {
	if d < time.Second {
		return "0s"
	}
	days := int(d / (24 * time.Hour))
	d -= time.Duration(days) * 24 * time.Hour
	h := int(d / time.Hour)
	m := int(d%time.Hour) / int(time.Minute)
	s := int(d%time.Minute) / int(time.Second)
	switch {
	case days > 0:
		return fmt.Sprintf("%dd%02dh", days, h)
	case h > 0:
		return fmt.Sprintf("%dh%02dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm%02ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

// parseLsofFields parses `lsof -Fpc` output ("p<pid>" / "c<command>" lines) into
// the first listener it describes.
func parseLsofFields(out string) (int, string, bool) {
	pid, name := 0, ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if len(line) < 2 {
			continue
		}
		switch line[0] {
		case 'p':
			n, err := strconv.Atoi(line[1:])
			if err == nil && n > 0 && pid == 0 {
				pid = n
			}
		case 'c':
			if name == "" {
				name = line[1:]
			}
		}
	}
	return pid, name, pid > 0
}
