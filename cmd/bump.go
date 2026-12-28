package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"runbook/internal/project"
	ver "runbook/internal/version"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func newBumpCmd() *cobra.Command {
	var level, preid string
	c := &cobra.Command{
		Use:     "bump [level]",
		Aliases: []string{"bv"},
		Short:   viper.GetString("commands.bump.short"),
		Long:    viper.GetString("commands.bump.long"),
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				if cmd.Flags().Changed("level") {
					return fmt.Errorf("specify the release level either as an argument or with --level, not both")
				}
				level = args[0]
			}
			dir, err := cmd.Flags().GetString("dir")
			if err != nil {
				return err
			}
			root, err := project.FindRoot(dir)
			if err != nil {
				return err
			}
			file := filepath.Join(root, project.WebPackageJSON)
			info, err := os.Stat(file)
			if err != nil {
				return fmt.Errorf("stat %s: %w", project.WebPackageJSON, err)
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return fmt.Errorf("read %s: %w", project.WebPackageJSON, err)
			}
			cur, err := ver.Current(string(data))
			if err != nil {
				return fmt.Errorf("%s: %w", project.WebPackageJSON, err)
			}
			next, err := ver.Next(cur, level, preid)
			if err != nil {
				return err
			}
			updated, err := ver.ReplaceVersion(string(data), next.String())
			if err != nil {
				return fmt.Errorf("%s: %w", project.WebPackageJSON, err)
			}
			if err := os.WriteFile(file, []byte(updated), info.Mode().Perm()); err != nil {
				return fmt.Errorf("write %s: %w", project.WebPackageJSON, err)
			}
			verbose, _ := cmd.Flags().GetBool("verbose")
			if verbose {
				fmt.Fprintf(cmd.ErrOrStderr(), "[bump] %s -> %s (%s)\n", cur, next, project.WebPackageJSON)
			}
			fmt.Fprintln(cmd.OutOrStdout(), next.String())
			return nil
		},
	}
	c.Flags().StringVarP(&level, "level", "l", "", viper.GetString("commands.bump.level"))
	c.Flags().StringVarP(&preid, "preid", "p", "", viper.GetString("commands.bump.preid"))
	return c
}
