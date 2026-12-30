package cmd

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"runbook/internal/config"
)

// gitRepo creates a repository with one commit, for the tree-state checks.
func gitRepo(t *testing.T) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not available")
	}
	work := t.TempDir()
	run := func(args ...string) string {
		c := exec.Command(git, args...)
		c.Dir = work
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	run("init", "-q")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "test")
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("v1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-q", "-m", "init")
	return work
}

func newTestRunner(t *testing.T, root string, allowDirty bool) *deployRunner {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not available")
	}
	return &deployRunner{
		root:       root,
		allowDirty: allowDirty,
		out:        io.Discard,
		errOut:     io.Discard,
		programs:   map[string]string{"git": git},
	}
}

func TestCheckCleanTreeAcceptsCommittedWork(t *testing.T) {
	root := gitRepo(t)
	// Build output is ignored by git and must never block a deploy.
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("builds/\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitRun := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = root
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	gitRun("add", ".gitignore")
	gitRun("commit", "-q", "-m", "ignore")
	if err := os.MkdirAll(filepath.Join(root, "builds"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "builds", "app.css"), []byte("x\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := newTestRunner(t, root, false).checkCleanTree(); err != nil {
		t.Fatalf("ignored build output must not block deploy: %v", err)
	}
}

func TestCheckCleanTreeRejectsUncommittedChanges(t *testing.T) {
	root := gitRepo(t)
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("v2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	err := newTestRunner(t, root, false).checkCleanTree()
	if err == nil || !strings.Contains(err.Error(), "uncommitted changes") {
		t.Fatalf("want uncommitted-changes error, got %v", err)
	}
	if err := newTestRunner(t, root, true).checkCleanTree(); err != nil {
		t.Fatalf("--allow-dirty must pass: %v", err)
	}
}

func TestRevisionReportsDirty(t *testing.T) {
	root := gitRepo(t)
	rev, dirty := newTestRunner(t, root, false).revision()
	if len(rev) < 7 || dirty {
		t.Fatalf("unexpected revision %q dirty=%v", rev, dirty)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("v2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, dirty := newTestRunner(t, root, false).revision(); !dirty {
		t.Fatal("dirty tree must be reported")
	}
}

// The sync is one rsync of the whole tree: runtime data is excluded by fixed
// rules, project excludes are appended, and nothing is pulled from git.
func TestSyncTreeCommand(t *testing.T) {
	var out bytes.Buffer
	r := &deployRunner{
		root:     "/tmp/proj",
		dryRun:   true,
		out:      &out,
		errOut:   &out,
		programs: map[string]string{"rsync": "rsync"},
	}
	rm := config.RemoteConfig{Host: "aly1", AppDir: "/srv/app", Exclude: config.Commands{"docs/", "*.log"}}
	if err := r.syncTree(rm); err != nil {
		t.Fatalf("syncTree: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"rsync", "-az", "--delete", "--itemize-changes",
		"--exclude=.git/", "--exclude=node_modules/", "--exclude=storage/",
		"--exclude=.run/", "--exclude=tmp/", "--exclude=.env*",
		"--exclude=docs/", "--exclude=*.log",
		"/tmp/proj/", "aly1:/srv/app/",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("sync command misses %q:\n%s", want, got)
		}
	}
}
