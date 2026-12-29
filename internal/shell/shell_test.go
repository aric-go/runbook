package shell

import (
	"bytes"
	"strings"
	"testing"
)

func TestEachStopsAtFirstFailure(t *testing.T) {
	var out, errOut bytes.Buffer
	err := Each(&out, &errOut, t.TempDir(), []string{"echo one", "exit 4", "echo three"}, false)
	if err == nil {
		t.Fatal("Each should fail on a non-zero exit")
	}
	if got := out.String(); got != "one\n" {
		t.Fatalf("output after the failure should stop at the failing command, got %q", got)
	}
	if !strings.Contains(err.Error(), "2/3") || !strings.Contains(err.Error(), "exit 4") {
		t.Fatalf("error should name position and command, got %v", err)
	}
}

func TestEachRunsSingleCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := Each(&out, &errOut, t.TempDir(), []string{"printf '%s' ok"}, false); err != nil {
		t.Fatalf("Each: %v", err)
	}
	if out.String() != "ok" {
		t.Fatalf("output = %q", out.String())
	}
}

func TestEachRunsInDir(t *testing.T) {
	dir := t.TempDir()
	var out, errOut bytes.Buffer
	if err := Each(&out, &errOut, dir, []string{"pwd"}, false); err != nil {
		t.Fatalf("Each: %v", err)
	}
	if !strings.Contains(out.String(), dir) {
		t.Fatalf("command should run in %q, got %q", dir, out.String())
	}
}
