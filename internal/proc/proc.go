package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	RunDir  = ".run"
	PIDName = "server.pid"
	LogName = "server.log"
)

// ErrAlreadyRunning is returned when a live process already owns the PID file.
var ErrAlreadyRunning = errors.New("server already running")

// StartOptions configures a detached backend process with health checking.
type StartOptions struct {
	Dir       string // working directory of the child process
	Program   string // executable (resolved via PATH)
	Args      []string
	Env       []string
	PidFile   string
	LogFile   string        // empty means the child writes to Out instead of a file
	Out       io.Writer     // where child stdout/stderr go when LogFile is empty
	HealthURL string        // empty skips the health check
	Timeout   time.Duration // total health check budget
	Interval  time.Duration // health check poll interval
	Diag      io.Writer     // diagnostics, usually stderr
}

// Start launches the process detached from the terminal and waits until the
// health endpoint responds. On failure it kills the child, removes the PID file
// and prints the tail of the log to Diag.
func Start(opts StartOptions) (int, error) {
	diag := opts.Diag
	if diag == nil {
		diag = io.Discard
	}

	if pid, err := ReadPID(opts.PidFile); err != nil {
		return 0, err
	} else if pid > 0 {
		if Alive(pid) {
			return pid, fmt.Errorf("%w, pid %d", ErrAlreadyRunning, pid)
		}
		fmt.Fprintf(diag, "[start] stale pid %d removed\n", pid)
		if err := RemovePID(opts.PidFile); err != nil {
			return 0, err
		}
	}

	if err := os.MkdirAll(filepath.Dir(opts.PidFile), 0755); err != nil {
		return 0, err
	}
	// A long-running daemon needs a log file; a throwaway process (check smoke)
	// is better served by streaming straight to the terminal.
	var logFile *os.File
	if opts.LogFile != "" {
		if err := os.MkdirAll(filepath.Dir(opts.LogFile), 0755); err != nil {
			return 0, err
		}
		f, err := os.OpenFile(opts.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			return 0, fmt.Errorf("open log %s: %w", opts.LogFile, err)
		}
		logFile = f
	}

	cmd := exec.Command(opts.Program, opts.Args...)
	cmd.Dir = opts.Dir
	cmd.Env = opts.Env
	switch {
	case logFile != nil:
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	case opts.Out != nil:
		cmd.Stdout = opts.Out
		cmd.Stderr = opts.Out
	}
	if err := setDetached(cmd); err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return 0, fmt.Errorf("start %s: %w", opts.Program, err)
	}
	if logFile != nil {
		logFile.Close()
	}

	pid := cmd.Process.Pid
	// Reap the child when it exits. Without this, a command that starts and
	// stops a server in the same process (`runbook check`) would see the child
	// as a zombie, where kill(pid, 0) still succeeds, so Stop's grace period
	// would always run out and fall through to SIGKILL. Detached daemons
	// outlive this process; the goroutine simply ends with it.
	go func() { _ = cmd.Wait() }()
	if err := WritePID(opts.PidFile, pid); err != nil {
		_ = killForce(pid)
		_ = RemovePID(opts.PidFile)
		return 0, fmt.Errorf("write pid: %w", err)
	}

	if opts.HealthURL != "" {
		if err := WaitHealth(opts.HealthURL, opts.Timeout, opts.Interval); err != nil {
			_ = killForce(pid)
			_ = RemovePID(opts.PidFile)
			if opts.LogFile != "" {
				PrintLogTail(diag, opts.LogFile, 20)
			}
			return 0, err
		}
	}
	return pid, nil
}

// StopOptions configures graceful termination of a daemon via its PID file.
type StopOptions struct {
	PidFile string
	Grace   time.Duration // wait after SIGTERM before SIGKILL
	Diag    io.Writer
}

// Stop terminates the daemon recorded in PidFile. It returns 0 when no PID
// file exists; a stale PID file is removed and reported as a clean stop.
func Stop(opts StopOptions) (int, error) {
	diag := opts.Diag
	if diag == nil {
		diag = io.Discard
	}
	if opts.Grace <= 0 {
		opts.Grace = 500 * time.Millisecond
	}

	pid, err := ReadPID(opts.PidFile)
	if err != nil {
		return 0, err
	}
	if pid == 0 {
		return 0, nil
	}
	if !Alive(pid) {
		fmt.Fprintf(diag, "[down] stale pid %d removed\n", pid)
		return pid, RemovePID(opts.PidFile)
	}

	if err := TerminateGraceful(pid); err != nil {
		return pid, fmt.Errorf("signal pid %d: %w", pid, err)
	}
	if !waitExit(pid, opts.Grace) {
		fmt.Fprintf(diag, "[down] pid %d did not exit within %s, forcing kill\n", pid, opts.Grace)
		if err := TerminateForce(pid); err != nil {
			return pid, fmt.Errorf("force kill pid %d: %w", pid, err)
		}
		waitExit(pid, 500*time.Millisecond)
	}
	if err := RemovePID(opts.PidFile); err != nil {
		return pid, err
	}
	return pid, nil
}

func waitExit(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for Alive(pid) {
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(25 * time.Millisecond)
	}
	return true
}

// ReadPID returns 0 when the PID file does not exist.
func ReadPID(path string) (int, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	s := strings.TrimSpace(string(data))
	pid, err := strconv.Atoi(s)
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("invalid pid file %q: %q", path, s)
	}
	return pid, nil
}

// WritePID writes the PID atomically via a temporary file and rename.
func WritePID(path string, pid int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(pid)+"\n"), 0644); err != nil {
		return err
	}
	_ = os.Remove(path) // Windows: rename cannot overwrite an existing file
	return os.Rename(tmp, path)
}

func RemovePID(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// WaitHealth polls url until a 2xx/3xx response or the timeout expires.
func WaitHealth(url string, timeout, interval time.Duration) error {
	if interval <= 0 {
		interval = 250 * time.Millisecond
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	client := &http.Client{Timeout: min(timeout, 2*time.Second)}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var lastErr error
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 400 {
				return nil
			}
			lastErr = fmt.Errorf("health check %s returned %s", url, resp.Status)
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("health check failed after %s: %w", timeout, lastErr)
		case <-time.After(interval):
		}
	}
}

// TailLines returns the last n lines of path.
func TailLines(path string, n int) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, nil
	}
	lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	if n > 0 && len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

// PrintLogTail writes the last n lines of path to w for failure diagnostics.
func PrintLogTail(w io.Writer, path string, n int) {
	lines, err := TailLines(path, n)
	if err != nil || len(lines) == 0 {
		return
	}
	fmt.Fprintln(w, "recent log output:")
	for _, line := range lines {
		fmt.Fprintln(w, "  "+line)
	}
}
