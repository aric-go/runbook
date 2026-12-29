package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"runbook/internal/config"
)

// testProject writes a single-layout project (package.json + runbook.yml) into
// a temp dir and returns its root.
func testProject(t *testing.T, yml string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"name":"x","version":"0.1.0"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "runbook.yml"), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	return root
}

// runCommand executes the root command with args and returns combined output.
func runCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	if err := config.InitConfig(); err != nil {
		t.Fatalf("InitConfig: %v", err)
	}
	var buf bytes.Buffer
	root := newRootCmd()
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs(args)
	err := root.Execute()
	return buf.String(), err
}

const checkRunYml = `project:
  layout: single
  start:
    entry: app/server.tsx
    port: 3210
    health_path: /api/health
  check:
    run:
      - "echo step-one-ok"
      - "true"
    smoke:
      enabled: false
`

func TestCheckRunsCommands(t *testing.T) {
	root := testProject(t, checkRunYml)
	out, err := runCommand(t, "-c", root, "check")
	if err != nil {
		t.Fatalf("check: %v\n%s", err, out)
	}
	if !strings.Contains(out, "step-one-ok") {
		t.Errorf("step output missing:\n%s", out)
	}
	if !strings.Contains(out, "check complete") || !strings.Contains(out, "smoke skipped") {
		t.Errorf("unexpected summary:\n%s", out)
	}
}

func TestCheckCommandFailureStops(t *testing.T) {
	yml := strings.Replace(checkRunYml, `- "true"`, `- "exit 3"`, 1)
	root := testProject(t, yml)
	out, err := runCommand(t, "-c", root, "check")
	if err == nil {
		t.Fatalf("check should fail when a step exits non-zero:\n%s", out)
	}
	if !strings.Contains(err.Error(), "2/2") {
		t.Errorf("error should name the failing command, got: %v", err)
	}
}

func TestCheckDryRunDoesNotExecute(t *testing.T) {
	root := testProject(t, checkRunYml)
	out, err := runCommand(t, "-c", root, "check", "-n")
	if err != nil {
		t.Fatalf("check -n: %v\n%s", err, out)
	}
	if strings.Contains(out, "check complete") || strings.Contains(out, "\n▸ ") {
		t.Errorf("dry-run must not execute commands:\n%s", out)
	}
	if !strings.Contains(out, "[dry-run]") || !strings.Contains(out, "smoke: skipped") {
		t.Errorf("dry-run plan missing:\n%s", out)
	}
}

func TestPsNoneAndJSON(t *testing.T) {
	root := testProject(t, checkRunYml)
	out, err := runCommand(t, "-c", root, "ps")
	if err != nil {
		t.Fatalf("ps: %v\n%s", err, out)
	}
	if !strings.Contains(out, "server not started") || !strings.Contains(out, "3210") {
		t.Errorf("unexpected ps output:\n%s", out)
	}

	out, err = runCommand(t, "-c", root, "ps", "--json")
	if err != nil {
		t.Fatalf("ps --json: %v\n%s", err, out)
	}
	var rep struct {
		State     string `json:"state"`
		Port      int    `json:"port"`
		PortState string `json:"port_state"`
		PIDFile   string `json:"pid_file"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("ps --json is not valid JSON: %v\n%s", err, out)
	}
	if rep.State != "none" || rep.Port != 3210 {
		t.Errorf("unexpected report: %+v", rep)
	}
	if !strings.HasSuffix(rep.PIDFile, filepath.Join(".run", "server.pid")) {
		t.Errorf("pid file from config not used: %q", rep.PIDFile)
	}
}

func TestPsRunningAndStale(t *testing.T) {
	root := testProject(t, checkRunYml)
	pidFile := filepath.Join(root, ".run", "server.pid")
	if err := os.MkdirAll(filepath.Dir(pidFile), 0755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := runCommand(t, "-c", root, "ps")
	if err != nil {
		t.Fatalf("ps: %v\n%s", err, out)
	}
	if !strings.Contains(out, "running") {
		t.Errorf("live pid should report running:\n%s", out)
	}

	if err := os.WriteFile(pidFile, []byte("999999\n"), 0644); err != nil {
		t.Fatal(err)
	}
	out, err = runCommand(t, "-c", root, "ps")
	if err != nil {
		t.Fatalf("ps: %v\n%s", err, out)
	}
	if !strings.Contains(out, "stale") || !strings.Contains(out, "runbook down") {
		t.Errorf("dead pid should report stale with a hint:\n%s", out)
	}
}

func TestPsMalformedPidFile(t *testing.T) {
	root := testProject(t, checkRunYml)
	pidFile := filepath.Join(root, ".run", "server.pid")
	if err := os.MkdirAll(filepath.Dir(pidFile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pidFile, []byte("garbage\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := runCommand(t, "-c", root, "ps"); err == nil {
		t.Fatal("ps should fail on a malformed pid file")
	}
}
