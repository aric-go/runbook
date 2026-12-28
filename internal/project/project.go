package project

import (
	"fmt"
	"os"
	"path/filepath"
)

// Path conventions. bump uses PackageJSON directly in the working directory;
// service commands use FindRoot and the remaining paths relative to that root.
const (
	PackageJSON    = "package.json"
	WebPackageJSON = "apps/web/package.json"
	ServerDir      = "apps/server"
	ServerEntry    = "src/index.ts"
	RunDir         = ".run"
	PIDName        = "server.pid"
	LogName        = "server.log"
)

// Dir resolves the working directory for a command. It does not walk up the
// directory tree: commands act on the directory given by -c/--cwd (default ".").
func Dir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", dir)
	}
	return abs, nil
}

// FindRoot walks up from dir until it finds the fixed Bun workspace layout:
// package.json, apps/web/package.json and apps/server/. Used by service commands only.
func FindRoot(dir string) (string, error) {
	abs, err := Dir(dir)
	if err != nil {
		return "", err
	}
	for {
		if isFile(filepath.Join(abs, PackageJSON)) &&
			isFile(filepath.Join(abs, WebPackageJSON)) &&
			isDir(filepath.Join(abs, ServerDir)) {
			return abs, nil
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return "", fmt.Errorf("project root not found from %q (expected %s, %s, %s/)", dir, PackageJSON, WebPackageJSON, ServerDir)
		}
		abs = parent
	}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
