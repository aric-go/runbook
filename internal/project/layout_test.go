package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func workspaceRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "package.json"), `{"name":"ws"}`)
	writeFile(t, filepath.Join(root, "apps/web/package.json"), `{"name":"web"}`)
	if err := os.MkdirAll(filepath.Join(root, "apps/server"), 0755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestFindRootWorkspaceZeroConfig(t *testing.T) {
	root := workspaceRoot(t)
	got, layout, err := FindRoot(filepath.Join(root, "apps/web"), nil)
	if err != nil {
		t.Fatalf("FindRoot: %v", err)
	}
	if got != root {
		t.Fatalf("root = %q, want %q", got, root)
	}
	if layout.Kind != LayoutWorkspace || layout.Entry != ServerEntry || layout.Port != 3300 {
		t.Fatalf("unexpected default layout: %+v", layout)
	}
}

func TestFindRootSingleFromRunbookYml(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "package.json"), `{"name":"single"}`)
	resolver := func(dir string) (Layout, bool, error) {
		if dir == root {
			return Layout{Kind: LayoutSingle, Entry: "app/server.tsx", Port: 3210}, true, nil
		}
		return Layout{}, false, nil
	}
	sub := filepath.Join(root, "docs")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	got, layout, err := FindRoot(sub, resolver)
	if err != nil {
		t.Fatalf("FindRoot: %v", err)
	}
	if got != root {
		t.Fatalf("root = %q, want %q", got, root)
	}
	if layout.Kind != LayoutSingle || layout.Entry != "app/server.tsx" || layout.Port != 3210 {
		t.Fatalf("unexpected layout: %+v", layout)
	}
	if layout.StartDir != "." || layout.PidFile != filepath.Join(RunDir, PIDName) {
		t.Fatalf("single defaults not applied: %+v", layout)
	}
}

func TestFindRootSingleWithoutPackageJSON(t *testing.T) {
	root := t.TempDir()
	resolver := func(dir string) (Layout, bool, error) {
		if dir == root {
			return Layout{Kind: LayoutSingle}, true, nil
		}
		return Layout{}, false, nil
	}
	_, _, err := FindRoot(root, resolver)
	if err == nil || !strings.Contains(err.Error(), "project.layout: single") {
		t.Fatalf("want single-layout error, got %v", err)
	}
}

func TestFindRootWorkspaceDeclaredButMissingApps(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "package.json"), `{"name":"x"}`)
	resolver := func(dir string) (Layout, bool, error) {
		if dir == root {
			return Layout{Kind: LayoutWorkspace}, true, nil
		}
		return Layout{}, false, nil
	}
	_, _, err := FindRoot(root, resolver)
	if err == nil || !strings.Contains(err.Error(), "project.layout: workspace") {
		t.Fatalf("want workspace-layout error, got %v", err)
	}
}

func TestNormalizeHealthPath(t *testing.T) {
	l := Layout{Kind: LayoutSingle, HealthPath: "api/health"}.Normalize()
	if l.HealthPath != "/api/health" {
		t.Fatalf("health path = %q", l.HealthPath)
	}
	if l.Entry != ServerEntry {
		t.Fatalf("defaults not applied: %+v", l)
	}
}

func TestLayoutVersionFile(t *testing.T) {
	if got := DefaultLayout().VersionFile(); got != filepath.Join(ServerDir, PackageJSON) {
		t.Fatalf("workspace version file = %q", got)
	}
	if got := DefaultSingleLayout().VersionFile(); got != PackageJSON {
		t.Fatalf("single version file = %q", got)
	}
}

func TestVersionFileAt(t *testing.T) {
	plain := t.TempDir()
	writeFile(t, filepath.Join(plain, PackageJSON), `{"name":"x"}`)
	if got := VersionFileAt(plain); got != PackageJSON {
		t.Fatalf("plain package version file = %q", got)
	}

	ws := t.TempDir()
	writeFile(t, filepath.Join(ws, PackageJSON), `{"name":"x"}`)
	writeFile(t, filepath.Join(ws, WebPackageJSON), `{"name":"web"}`)
	if err := os.MkdirAll(filepath.Join(ws, ServerDir), 0755); err != nil {
		t.Fatal(err)
	}
	if got := VersionFileAt(ws); got != filepath.Join(ServerDir, PackageJSON) {
		t.Fatalf("workspace version file = %q", got)
	}
}
