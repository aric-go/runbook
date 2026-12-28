package project

import (
	"fmt"
	"os"
	"path/filepath"
)

// PackageJSON is the file bump operates on, relative to the working directory.
const PackageJSON = "package.json"

// Dir resolves the working directory for a command. It does not walk up the
// directory tree: commands act on the directory given by -C/--dir (default ".").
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
