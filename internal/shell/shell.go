// Package shell runs configured commands through the platform shell. It is the
// only command executor in runbook: every "run:" entry in runbook.yml ends up
// here, so there is exactly one place that decides how a command string becomes
// a process.
package shell

import (
	"fmt"
	"io"
	"os/exec"
	"runtime"
)

// Cmd builds (but does not start) the process for command in dir.
func Cmd(dir, command string) *exec.Cmd {
	var name string
	var args []string
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/C", command}
	} else {
		name, args = "sh", []string{"-c", command}
	}
	c := exec.Command(name, args...)
	c.Dir = dir
	return c
}

// Run executes command in dir, streaming stdout/stderr to the given writers.
func Run(stdout, stderr io.Writer, dir, command string, verbose bool) error {
	c := Cmd(dir, command)
	c.Stdout = stdout
	c.Stderr = stderr
	if verbose {
		fmt.Fprintf(stderr, "[shell] %s\n", command)
	}
	if err := c.Run(); err != nil {
		return fmt.Errorf("%q: %w", command, err)
	}
	return nil
}

// Each runs commands in order and stops at the first failure, naming the failing
// position so the caller's output stays readable.
func Each(stdout, stderr io.Writer, dir string, commands []string, verbose bool) error {
	for i, command := range commands {
		if err := Run(stdout, stderr, dir, command, verbose); err != nil {
			return fmt.Errorf("%d/%d %w", i+1, len(commands), err)
		}
	}
	return nil
}
