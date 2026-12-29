package proc

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseEtime(t *testing.T) {
	cases := []struct {
		in   string
		want time.Duration
	}{
		{"00:01", time.Second},
		{"12:34", 12*time.Minute + 34*time.Second},
		{"01:02:03", time.Hour + 2*time.Minute + 3*time.Second},
		{"2-03:04:05", 2*24*time.Hour + 3*time.Hour + 4*time.Minute + 5*time.Second},
		{" 42:07 ", 42*time.Minute + 7*time.Second},
	}
	for _, c := range cases {
		got, err := ParseEtime(c.in)
		if err != nil {
			t.Fatalf("ParseEtime(%q): %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("ParseEtime(%q) = %s, want %s", c.in, got, c.want)
		}
	}
	for _, bad := range []string{"", "abc", "1:2:3:4", "00:75", ":5"} {
		if _, err := ParseEtime(bad); err == nil {
			t.Errorf("ParseEtime(%q) should fail", bad)
		}
	}
}

func TestFormatUptime(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want string
	}{
		{0, "0s"},
		{5 * time.Second, "5s"},
		{63 * time.Second, "1m03s"},
		{3725 * time.Second, "1h02m"},
		{90000 * time.Second, "1d01h"},
	}
	for _, c := range cases {
		if got := FormatUptime(c.in); got != c.want {
			t.Errorf("FormatUptime(%s) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestInspectMissingPidFile(t *testing.T) {
	st, err := Inspect(filepath.Join(t.TempDir(), "server.pid"))
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if st.PID != 0 || st.Alive {
		t.Fatalf("missing pid file should be zero status, got %+v", st)
	}
}

func TestInspectMalformedPidFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.pid")
	if err := os.WriteFile(path, []byte("not-a-pid\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(path); err == nil {
		t.Fatal("Inspect should reject a malformed pid file")
	}
}

func TestInspectLiveAndStale(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, "live.pid")
	if err := os.WriteFile(live, []byte(strconv.Itoa(os.Getpid())+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	st, err := Inspect(live)
	if err != nil {
		t.Fatalf("Inspect(live): %v", err)
	}
	if st.PID != os.Getpid() || !st.Alive {
		t.Fatalf("live pid not reported as running: %+v", st)
	}
	if st.Since.IsZero() {
		t.Fatal("Since should come from the pid file mtime")
	}

	stale := filepath.Join(dir, "stale.pid")
	if err := os.WriteFile(stale, []byte("999999\n"), 0644); err != nil {
		t.Fatal(err)
	}
	st, err = Inspect(stale)
	if err != nil {
		t.Fatalf("Inspect(stale): %v", err)
	}
	if st.PID != 999999 || st.Alive {
		t.Fatalf("stale pid should not be alive: %+v", st)
	}
}

func TestFreePortIsUsable(t *testing.T) {
	port, err := FreePort()
	if err != nil {
		t.Fatalf("FreePort: %v", err)
	}
	if port <= 0 || port > 65535 {
		t.Fatalf("FreePort returned %d", port)
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("the port FreePort returned is not bindable: %v", err)
	}
	_ = l.Close()
}

func TestPortInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if !PortInUse(port) {
		t.Fatalf("port %d should be reported in use while a listener holds it", port)
	}
	_ = l.Close()
	if PortInUse(port) {
		t.Fatalf("port %d should be free after the listener closed", port)
	}
}

func TestParseLsofFields(t *testing.T) {
	pid, name, ok := parseLsofFields("p123\ncnode\n")
	if !ok || pid != 123 || name != "node" {
		t.Fatalf("unexpected parse: %d %q %v", pid, name, ok)
	}
	if _, _, ok := parseLsofFields(strings.Repeat("\n", 3)); ok {
		t.Fatal("empty output should not report an owner")
	}
}
