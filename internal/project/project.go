package project

import (
	"fmt"
	"os"
	"path/filepath"
)

// Fixed conventions for supported Bun workspace projects (no config file).
const (
	RootPackageJSON = "package.json"
	WebPackageJSON  = "apps/web/package.json"
	ServerDir       = "apps/server"
)

// FindRoot walks up from dir until it finds a directory matching the expected
// Bun workspace layout: package.json, apps/web/package.json and apps/server/.
func FindRoot(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(abs); err == nil && !info.IsDir() {
		abs = filepath.Dir(abs)
	}
	for {
		if isFile(filepath.Join(abs, RootPackageJSON)) &&
			isFile(filepath.Join(abs, WebPackageJSON)) &&
			isDir(filepath.Join(abs, ServerDir)) {
			return abs, nil
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return "", fmt.Errorf("project root not found from %q (expected %s, %s, %s)", dir, RootPackageJSON, WebPackageJSON, ServerDir)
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
