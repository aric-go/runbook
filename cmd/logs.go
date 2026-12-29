package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"runbook/internal/config"
	"runbook/internal/proc"
	"runbook/internal/project"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func newLogsCmd() *cobra.Command {
	var lines int

	c := &cobra.Command{
		Use:     "logs",
		Aliases: []string{"l"},
		Short:   viper.GetString("commands.logs.short"),
		Long:    viper.GetString("commands.logs.long"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if lines < 0 {
				return fmt.Errorf("--lines must be >= 0")
			}
			dir, err := cmd.Flags().GetString("cwd")
			if err != nil {
				return err
			}
			root, layout, err := project.FindRoot(dir, config.ResolveLayout)
			if err != nil {
				return err
			}
			logFile := layout.LogAbs(root)
			if _, err := os.Stat(logFile); err != nil {
				return fmt.Errorf("log file %s: %w (start the server first)", logFile, err)
			}

			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return proc.Follow(proc.FollowOptions{
				Path:  logFile,
				Lines: lines,
				Out:   cmd.OutOrStdout(),
				Ctx:   ctx,
			})
		},
	}
	c.Flags().IntVarP(&lines, "lines", "n", 100, viper.GetString("commands.logs.lines"))
	return c
}
