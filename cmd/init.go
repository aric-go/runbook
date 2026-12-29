package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"runbook/internal/config"
	"runbook/internal/project"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func newInitCmd() *cobra.Command {
	var force bool
	c := &cobra.Command{
		Use:     "init",
		Aliases: []string{"i"},
		Short:   viper.GetString("commands.init.short"),
		Long:    viper.GetString("commands.init.long"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := cmd.Flags().GetString("cwd")
			if err != nil {
				return err
			}
			// A single-package project has no workspace layout to discover yet,
			// so fall back to the working directory when no root is found.
			root, _, err := project.FindRoot(dir, config.ResolveLayout)
			if err != nil {
				root, err = project.Dir(dir)
				if err != nil {
					return err
				}
			}
			target := filepath.Join(root, config.ProjectFileName)
			if !force {
				if _, err := os.Stat(target); err == nil {
					return fmt.Errorf(viper.GetString("commands.init.exists"), target)
				} else if !os.IsNotExist(err) {
					return err
				}
			}
			tpl, err := config.InitTemplate()
			if err != nil {
				return fmt.Errorf("read init template: %w", err)
			}
			if err := os.WriteFile(target, tpl, 0644); err != nil {
				return fmt.Errorf("write %s: %w", target, err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), viper.GetString("commands.init.created")+"\n", target)
			return nil
		},
	}
	c.Flags().BoolVarP(&force, "force", "f", false, viper.GetString("commands.init.force"))
	return c
}
