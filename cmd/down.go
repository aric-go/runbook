package cmd

import (
	"fmt"
	"time"

	"runbook/internal/config"
	"runbook/internal/proc"
	"runbook/internal/project"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func newDownCmd() *cobra.Command {
	var grace time.Duration

	c := &cobra.Command{
		Use:     "down",
		Aliases: []string{"dw"},
		Short:   viper.GetString("commands.down.short"),
		Long:    viper.GetString("commands.down.long"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := cmd.Flags().GetString("cwd")
			if err != nil {
				return err
			}
			root, layout, err := project.FindRoot(dir, config.ResolveLayout)
			if err != nil {
				return err
			}

			pid, err := proc.Stop(proc.StopOptions{
				PidFile: layout.PidAbs(root),
				Grace:   grace,
				Diag:    cmd.ErrOrStderr(),
			})
			if err != nil {
				return err
			}
			if pid == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no running server")
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "server down, pid %d\n", pid)
			return nil
		},
	}
	c.Flags().DurationVarP(&grace, "grace", "g", 500*time.Millisecond, viper.GetString("commands.down.grace"))
	return c
}
