package cmd

import (
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
)

// runShellScript executes script through the platform shell in dir, streaming
// stdout/stderr to the given writers. Scripts come from trusted project
// configuration in runbook.yml (checked into git), not from user input.
func runShellScript(stdout, stderr io.Writer, dir, script string, verbose bool) error {
	var name string
	var args []string
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/C", script}
	} else {
		name, args = "sh", []string{"-c", script}
	}
	if verbose {
		fmt.Fprintf(stderr, "[script] %s %s\n", name, strings.Join(args, " "))
	}
	c := exec.Command(name, args...)
	c.Dir = dir
	c.Stdout = stdout
	c.Stderr = stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("%q: %w", script, err)
	}
	return nil
}
