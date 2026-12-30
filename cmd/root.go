package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"runbook/internal/config"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// ExitError propagates a child process exit code without printing an extra error.
type ExitError struct{ Code int }

func (e ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

// version is injected at build time via -ldflags "-X cmd.version=<ver>".
var version = "1.0.1"

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "runbook",
		Short:         viper.GetString("app.description"),
		Version:       version,
		SilenceErrors: true,
		SilenceUsage:  true,
		Run: func(cmd *cobra.Command, args []string) {
			if banner := viper.GetString("app.banner"); banner != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "%s\n", banner)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "🌈 %s!\n\n", viper.GetString("app.welcome"))
			_ = cmd.Help()
		},
	}
	root.SetVersionTemplate("{{with .Name}}{{printf \"%s \" .}}{{end}}{{printf \"version %s\" .Version}}\n")
	root.SetUsageTemplate(aliasUsageTemplate(root.UsageTemplate()))
	root.PersistentFlags().StringP("cwd", "c", ".", viper.GetString("flags.cwd"))
	root.PersistentFlags().BoolP("verbose", "V", false, viper.GetString("flags.verbose"))
	root.AddCommand(newBumpCmd())
	root.AddCommand(newStartCmd())
	root.AddCommand(newDownCmd())
	root.AddCommand(newDevCmd())
	root.AddCommand(newLogsCmd())
	root.AddCommand(newPsCmd())
	root.AddCommand(newInitCmd())
	root.AddCommand(newDeployCmd())
	return root
}

// rel shortens an absolute path under root for display.
func rel(root, path string) string {
	if r, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return path
}

// aliasUsageTemplate appends "[alias: ...]" to each command line in Cobra's
// default usage template so aliases are visible in "Available Commands".
func aliasUsageTemplate(tmpl string) string {
	const line = "{{rpad .Name .NamePadding }} {{.Short}}"
	const withAlias = `{{rpad .Name .NamePadding }} {{.Short}}{{if .Aliases}} [alias: {{range $i, $a := .Aliases}}{{if $i}}, {{end}}{{$a}}{{end}}]{{end}}`
	return strings.ReplaceAll(tmpl, line, withAlias)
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
