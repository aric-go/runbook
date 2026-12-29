package cmd

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitRepo creates a bare origin plus a clone with one pushed commit and returns
// the clone directory. Tests that exercise checkPushed need a real upstream.
func gitRepo(t *testing.T) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not available")
	}
	base := t.TempDir()
	origin := filepath.Join(base, "origin.git")
	work := filepath.Join(base, "work")
	run := func(dir string, args ...string) string {
		c := exec.Command(git, args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s in %s: %v\n%s", strings.Join(args, " "), dir, err, out)
		}
		return string(out)
	}
	run(base, "init", "--bare", "-q", origin)
	run(base, "clone", "-q", origin, work)
	run(work, "config", "user.email", "test@example.com")
	run(work, "config", "user.name", "test")
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("v1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run(work, "add", "README.md")
	run(work, "commit", "-q", "-m", "init")
	branch := strings.TrimSpace(run(work, "rev-parse", "--abbrev-ref", "HEAD"))
	run(work, "push", "-q", "-u", "origin", branch)
	return work
}

func newTestRunner(t *testing.T, root string, push bool) *deployRunner {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not available")
	}
	return &deployRunner{
		root:     root,
		push:     push,
		out:      io.Discard,
		errOut:   io.Discard,
		programs: map[string]string{"git": git},
	}
}

func TestCheckPushedInSync(t *testing.T) {
	root := gitRepo(t)
	r := newTestRunner(t, root, false)
	branch, err := r.localBranch()
	if err != nil {
		t.Fatalf("localBranch: %v", err)
	}
	if err := r.checkPushed(branch); err != nil {
		t.Fatalf("checkPushed on a synced branch: %v", err)
	}
}

func TestCheckPushedAheadWithoutPush(t *testing.T) {
	root := gitRepo(t)
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("v2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "README.md"}, {"commit", "-q", "-m", "second"}} {
		c := exec.Command("git", args...)
		c.Dir = root
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	r := newTestRunner(t, root, false)
	branch, err := r.localBranch()
	if err != nil {
		t.Fatalf("localBranch: %v", err)
	}
	err = r.checkPushed(branch)
	if err == nil || !strings.Contains(err.Error(), "ahead") {
		t.Fatalf("want ahead error, got %v", err)
	}

	withPush := newTestRunner(t, root, true)
	if err := withPush.checkPushed(branch); err != nil {
		t.Fatalf("checkPushed with --push: %v", err)
	}
}

func TestCheckPushedBehind(t *testing.T) {
	root := gitRepo(t)
	other := filepath.Join(filepath.Dir(root), "other")
	c := exec.Command("git", "clone", "-q", filepath.Join(filepath.Dir(root), "origin.git"), other)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	for _, args := range [][]string{
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "test"},
	} {
		c := exec.Command("git", args...)
		c.Dir = other
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(other, "README.md"), []byte("remote\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "README.md"}, {"commit", "-q", "-m", "remote"}, {"push", "-q", "origin", "HEAD"}} {
		c := exec.Command("git", args...)
		c.Dir = other
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	c = exec.Command("git", "fetch", "-q", "origin")
	c.Dir = root
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("fetch: %v\n%s", err, out)
	}

	r := newTestRunner(t, root, true)
	branch, err := r.localBranch()
	if err != nil {
		t.Fatalf("localBranch: %v", err)
	}
	err = r.checkPushed(branch)
	if err == nil || !strings.Contains(err.Error(), "behind") {
		t.Fatalf("want behind error, got %v", err)
	}
}

func TestShortSHA(t *testing.T) {
	if got := shortSHA("0123456789abcdef"); got != "0123456" {
		t.Fatalf("shortSHA = %q", got)
	}
	if got := shortSHA("abc"); got != "abc" {
		t.Fatalf("shortSHA short input = %q", got)
	}
}
