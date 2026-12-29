package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"runbook/internal/config"
	"runbook/internal/proc"
	"runbook/internal/project"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func newDevCmd() *cobra.Command {
	c := &cobra.Command{
		Use:           "dev",
		Aliases:       []string{"d"},
		Short:         viper.GetString("commands.dev.short"),
		Long:          viper.GetString("commands.dev.long"),
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := cmd.Flags().GetString("cwd")
			if err != nil {
				return err
			}
			root, layout, err := project.FindRoot(dir, config.ResolveLayout)
			if err != nil {
				return err
			}
			bun, err := exec.LookPath("bun")
			if err != nil {
				return fmt.Errorf("bun not found in PATH: %w", err)
			}

			script := layout.DevScript
			child := exec.Command(bun, "run", script)
			child.Dir = root
			child.Env = os.Environ()
			child.Stdin = cmd.InOrStdin()
			child.Stdout = cmd.OutOrStdout()
			child.Stderr = cmd.ErrOrStderr()
			if err := proc.SetProcessGroup(child); err != nil {
				return err
			}
			if err := child.Start(); err != nil {
				return fmt.Errorf("start bun run %s: %w", script, err)
			}
			pid := child.Process.Pid
			verbose, _ := cmd.Flags().GetBool("verbose")
			if verbose {
				fmt.Fprintf(cmd.ErrOrStderr(), "[dev] pid %d, dir %s, script %s (%s layout)\n", pid, root, script, layout.Kind)
			}

			sigCh := make(chan os.Signal, 2)
			signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
			done := make(chan struct{})
			go func() {
				for {
					select {
					case <-done:
						return
					case sig := <-sigCh:
						_ = proc.SignalGroup(pid, sig)
						select {
						case <-done:
							return
						case <-time.After(2 * time.Second):
							_ = proc.KillGroup(pid)
						}
					}
				}
			}()

			err = child.Wait()
			signal.Stop(sigCh)
			close(done)
			if err == nil {
				return nil
			}
			if code := proc.ChildExitCode(err); code >= 0 {
				return ExitError{Code: code}
			}
			return err
		},
	}
	return c
}
