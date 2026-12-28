package cmd

import (
	"errors"
	"fmt"
	"os"

	"runbook/internal/config"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// ExitError propagates a child process exit code without printing an extra error.
type ExitError struct{ Code int }

func (e ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

// version is injected at build time via -ldflags "-X cmd.version=<ver>".
var version = "1.0.0"

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:     "runbook",
		Short:   viper.GetString("app.description"),
		Version: version,
		Run: func(cmd *cobra.Command, args []string) {
			if banner := viper.GetString("app.banner"); banner != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "%s\n", banner)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "🌈 %s!\n\n", viper.GetString("app.welcome"))
			_ = cmd.Help()
		},
	}
	root.SetVersionTemplate("{{with .Name}}{{printf \"%s \" .}}{{end}}{{printf \"version %s\" .Version}}\n")
	root.PersistentFlags().StringP("cwd", "c", ".", viper.GetString("flags.cwd"))
	root.PersistentFlags().BoolP("verbose", "V", false, viper.GetString("flags.verbose"))
	root.AddCommand(newBumpCmd())
	root.AddCommand(newStartCmd())
	root.AddCommand(newDownCmd())
	root.AddCommand(newDevCmd())
	return root
}

var rootCmd *cobra.Command

// Execute runs the root command. It is called by main.main().
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		var ee ExitError
		if errors.As(err, &ee) {
			os.Exit(ee.Code)
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	if err := config.InitConfig(); err != nil {
		fmt.Fprintln(os.Stderr, "Error reading config:", err)
		os.Exit(1)
	}
	rootCmd = newRootCmd()
}
