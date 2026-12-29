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
	ProjectFile    = "runbook.yml"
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

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
