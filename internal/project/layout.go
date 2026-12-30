package project

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Layout kinds. "workspace" is the historical Bun workspace convention
// (package.json + apps/web/package.json + apps/server/); "single" is a plain
// single-package project whose runbook.yml describes where things live.
const (
	LayoutWorkspace = "workspace"
	LayoutSingle    = "single"
)

// Layout describes where the server entry and the runtime files live. Paths are
// relative to the project root unless stated otherwise.
type Layout struct {
	Kind       string
	StartDir   string // working directory of the server process ("." for single)
	Entry      string // server entry, relative to StartDir
	Port       int    // default port for start/deploy
	HealthPath string // default health check path
	PidFile    string // relative to root
	LogFile    string // relative to root
	EnvFile    string // relative to root; empty means no requirement
}

// DefaultLayout is the zero-config workspace convention.
func DefaultLayout() Layout {
	return Layout{
		Kind:       LayoutWorkspace,
		StartDir:   ServerDir,
		Entry:      ServerEntry,
		Port:       3300,
		HealthPath: "/health",
		PidFile:    filepath.Join(RunDir, PIDName),
		LogFile:    filepath.Join(RunDir, LogName),
		EnvFile:    filepath.Join(ServerDir, ".env.production"),
	}
}

// DefaultSingleLayout is the baseline for `project.layout: single`. It makes no
// assumption about an apps/ tree and does not require an env file.
func DefaultSingleLayout() Layout {
	return Layout{
		Kind:       LayoutSingle,
		StartDir:   ".",
		Entry:      ServerEntry,
		Port:       3300,
		HealthPath: "/health",
		PidFile:    filepath.Join(RunDir, PIDName),
		LogFile:    filepath.Join(RunDir, LogName),
	}
}

// VersionFile is the package.json that bump/deploy increment: the repo root for a
// single-package project, apps/server for a workspace. It is derived, never
// configured — the layout already knows where the server lives.
func (l Layout) VersionFile() string {
	if l.Kind == LayoutSingle {
		return PackageJSON
	}
	return filepath.Join(ServerDir, PackageJSON)
}

// VersionFileAt resolves the package.json to increment from the directory alone:
// the server package inside a workspace tree, the root package.json otherwise.
// It mirrors Layout.VersionFile for callers that never load runbook.yml (bump).
func VersionFileAt(root string) string {
	if hasWorkspaceLayout(root) {
		return filepath.Join(ServerDir, PackageJSON)
	}
	return PackageJSON
}

// Normalize fills empty fields with the defaults of the layout kind, so a
// partially specified runbook.yml section is always usable.
func (l Layout) Normalize() Layout {
	def := DefaultLayout()
	if l.Kind == LayoutSingle {
		def = DefaultSingleLayout()
	} else {
		l.Kind = LayoutWorkspace
	}
	if l.StartDir == "" {
		l.StartDir = def.StartDir
	}
	if l.Entry == "" {
		l.Entry = def.Entry
	}
	if l.Port == 0 {
		l.Port = def.Port
	}
	if l.HealthPath == "" {
		l.HealthPath = def.HealthPath
	}
	if l.PidFile == "" {
		l.PidFile = def.PidFile
	}
	if l.LogFile == "" {
		l.LogFile = def.LogFile
	}
	if !strings.HasPrefix(l.HealthPath, "/") {
		l.HealthPath = "/" + l.HealthPath
	}
	return l
}

// StartAbs is the absolute working directory of the server process.
func (l Layout) StartAbs(root string) string { return filepath.Join(root, l.StartDir) }

// PidAbs / LogAbs / EnvAbs resolve the runtime files against the project root.
func (l Layout) PidAbs(root string) string { return filepath.Join(root, l.PidFile) }
func (l Layout) LogAbs(root string) string { return filepath.Join(root, l.LogFile) }
func (l Layout) EnvAbs(root string) string { return filepath.Join(root, l.EnvFile) }

// LayoutResolver reports the layout declared by <root>/runbook.yml. ok is false
// when the file does not exist, in which case the walk-up falls back to the
// zero-config workspace convention.
type LayoutResolver func(root string) (layout Layout, ok bool, err error)

// FindRoot walks up from dir until it finds a project root and returns the
// layout to use. A root is either a directory whose runbook.yml declares
// project.layout (single: package.json must exist; workspace: the apps/ tree
// must exist), or — when no runbook.yml is present — a directory with the
// historical Bun workspace layout.
func FindRoot(dir string, resolve LayoutResolver) (string, Layout, error) {
	abs, err := Dir(dir)
	if err != nil {
		return "", Layout{}, err
	}
	for {
		layout, ok := Layout{}, false
		if resolve != nil {
			layout, ok, err = resolve(abs)
			if err != nil {
				return "", Layout{}, err
			}
		}
		if ok {
			layout = layout.Normalize()
			if layout.Kind == LayoutSingle {
				if isFile(filepath.Join(abs, PackageJSON)) {
					return abs, layout, nil
				}
				return "", Layout{}, fmt.Errorf(
					"%s declares project.layout: single but %s is missing in %s",
					ProjectFile, PackageJSON, abs)
			}
			if hasWorkspaceLayout(abs) {
				return abs, layout, nil
			}
			return "", Layout{}, fmt.Errorf(
				"%s declares project.layout: workspace but %s + %s/ are missing in %s (use project.layout: single for a single-package project)",
				ProjectFile, WebPackageJSON, ServerDir, abs)
		} else if hasWorkspaceLayout(abs) {
			return abs, DefaultLayout(), nil
		}

		parent := filepath.Dir(abs)
		if parent == abs {
			return "", Layout{}, fmt.Errorf(
				"project root not found from %q (expected %s + %s/ + %s/, or %s with project.layout: single)",
				dir, PackageJSON, WebPackageJSON, ServerDir, ProjectFile)
		}
		abs = parent
	}
}

func hasWorkspaceLayout(dir string) bool {
	return isFile(filepath.Join(dir, PackageJSON)) &&
		isFile(filepath.Join(dir, WebPackageJSON)) &&
		isDir(filepath.Join(dir, ServerDir))
}
