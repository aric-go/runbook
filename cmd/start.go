package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"runbook/internal/config"
	"runbook/internal/proc"
	"runbook/internal/project"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func newStartCmd() *cobra.Command {
	var prod bool
	var port int
	var env, healthPath string
	var timeout time.Duration

	c := &cobra.Command{
		Use:     "start",
		Aliases: []string{"up"},
		Short:   viper.GetString("commands.start.short"),
		Long:    viper.GetString("commands.start.long"),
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
			if prod {
				if cmd.Flags().Changed("env") && env != "production" {
					return fmt.Errorf("--prod conflicts with --env %q", env)
				}
				env = "production"
			}
			if !cmd.Flags().Changed("port") && layout.Port > 0 {
				port = layout.Port
			}
			if !cmd.Flags().Changed("health-path") && layout.HealthPath != "" {
				healthPath = layout.HealthPath
			}
			if !strings.HasPrefix(healthPath, "/") {
				healthPath = "/" + healthPath
			}

			bun, err := exec.LookPath("bun")
			if err != nil {
				return fmt.Errorf("bun not found in PATH: %w", err)
			}
			// Only layout.EnvFile forces a presence check; empty means the
			// project does not rely on an env file at all.
			if env == "production" && layout.EnvFile != "" {
				envPath := layout.EnvAbs(root)
				if _, err := os.Stat(envPath); err != nil {
					return fmt.Errorf("missing %s (copy from %s.example)", layout.EnvFile, layout.EnvFile)
				}
			}

			pid, err := proc.Start(proc.StartOptions{
				Dir:       layout.StartAbs(root),
				Program:   bun,
				Args:      []string{layout.Entry},
				Env:       append(os.Environ(), "PORT="+strconv.Itoa(port), "NODE_ENV="+env),
				PidFile:   layout.PidAbs(root),
				LogFile:   layout.LogAbs(root),
				HealthURL: fmt.Sprintf("http://localhost:%d%s", port, healthPath),
				Timeout:   timeout,
				Interval:  250 * time.Millisecond,
				Diag:      cmd.ErrOrStderr(),
			})
			if errors.Is(err, proc.ErrAlreadyRunning) {
				fmt.Fprintf(cmd.OutOrStdout(), "server already running, pid %d\n", pid)
				return nil
			}
			if err != nil {
				return err
			}
			verbose, _ := cmd.Flags().GetBool("verbose")
			if verbose {
				fmt.Fprintf(cmd.ErrOrStderr(), "[start] NODE_ENV=%s entry=%s (%s layout)\n",
					env, layout.StartDir+"/"+layout.Entry, layout.Kind)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "server up, pid %d -> http://localhost:%d%s\n", pid, port, healthPath)
			return nil
		},
	}
	c.Flags().BoolVarP(&prod, "prod", "P", false, viper.GetString("commands.start.prod_usage"))
	c.Flags().IntVarP(&port, "port", "p", 3300, viper.GetString("commands.start.port"))
	c.Flags().StringVarP(&env, "env", "e", "development", viper.GetString("commands.start.env"))
	c.Flags().StringVarP(&healthPath, "health-path", "H", "/health", viper.GetString("commands.start.health_path"))
	c.Flags().DurationVarP(&timeout, "timeout", "t", 10*time.Second, viper.GetString("commands.start.timeout"))
	return c
}
