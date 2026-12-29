package cmd

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"runbook/internal/config"
	"runbook/internal/proc"
	"runbook/internal/project"
	"runbook/internal/shell"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func newCheckCmd() *cobra.Command {
	var noSmoke, dryRun bool
	var port int
	var env string
	var timeout time.Duration

	c := &cobra.Command{
		Use:     "check",
		Aliases: []string{"ch"},
		Short:   viper.GetString("commands.check.short"),
		Long:    viper.GetString("commands.check.long"),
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
			loaded, err := config.LoadProject(root)
			if err != nil {
				return err
			}
			cfg, err := loaded.ValidateCheck()
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("port") {
				port = cfg.Smoke.Port
			}
			if !cmd.Flags().Changed("env") {
				env = cfg.Smoke.Env
			}
			if !cmd.Flags().Changed("timeout") {
				timeout = cfg.Smoke.Timeout
			}
			smoke := *cfg.Smoke.Enabled
			if noSmoke {
				smoke = false
			}
			verbose, _ := cmd.Flags().GetBool("verbose")
			out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()

			plan := smokePlan{
				root:    root,
				layout:  layout,
				port:    port,
				env:     env,
				timeout: timeout,
				out:     out,
				errOut:  errOut,
				verbose: verbose,
			}
			pidFile, logFile := plan.files()

			if dryRun {
				fmt.Fprintln(out, viper.GetString("commands.check.dry_run_notice"))
				for i, command := range cfg.Run {
					fmt.Fprintf(out, "  [dry-run] ▸ %d/%d %s\n", i+1, len(cfg.Run), command)
				}
				if !smoke {
					fmt.Fprintln(out, "  [dry-run] ▸ smoke: skipped")
					return nil
				}
				label := "auto"
				if port != 0 {
					label = strconv.Itoa(port)
				}
				fmt.Fprintf(out, "  [dry-run] ▸ smoke: start entry on :%s (NODE_ENV=%s, pid %s, log %s)\n",
					label, env, rel(root, pidFile), rel(root, logFile))
				return nil
			}

			began := time.Now()
			for i, command := range cfg.Run {
				fmt.Fprintf(out, "▸ %d/%d %s\n", i+1, len(cfg.Run), command)
				if err := shell.Run(out, errOut, root, command, verbose); err != nil {
					return fmt.Errorf("check failed at %d/%d: %w", i+1, len(cfg.Run), err)
				}
			}

			summary := fmt.Sprintf("%d commands, smoke skipped", len(cfg.Run))
			if smoke {
				usedPort, err := plan.run()
				if err != nil {
					return fmt.Errorf("check failed at smoke: %w", err)
				}
				summary = fmt.Sprintf("%d commands, smoke ok on :%d", len(cfg.Run), usedPort)
			}
			fmt.Fprintf(out, "✓ check complete in %s (%s)\n", time.Since(began).Round(time.Millisecond), summary)
			return nil
		},
	}
	c.Flags().BoolVar(&noSmoke, "no-smoke", false, viper.GetString("commands.check.no_smoke"))
	c.Flags().IntVarP(&port, "port", "p", 0, viper.GetString("commands.check.port"))
	c.Flags().StringVarP(&env, "env", "e", "", viper.GetString("commands.check.env"))
	c.Flags().DurationVarP(&timeout, "timeout", "t", 0, viper.GetString("commands.check.timeout"))
	c.Flags().BoolVarP(&dryRun, "dry-run", "n", false, viper.GetString("commands.check.dry_run"))
	return c
}

// smokePlan is the throwaway server that `runbook check` starts to prove the
// production entry boots and answers its health path. It uses a dedicated
// pid/log pair and never the configured server pid, so a running dev or
// background server is neither killed nor mistaken for the smoke instance.
type smokePlan struct {
	root    string
	port    int
	layout  project.Layout
	env     string
	timeout time.Duration
	out     io.Writer
	errOut  io.Writer
	verbose bool
}

// files returns the smoke pid/log paths, kept next to the configured runtime
// files but distinct from them.
func (p smokePlan) files() (pidFile, logFile string) {
	runDir := filepath.Dir(p.layout.PidAbs(p.root))
	return filepath.Join(runDir, "check.pid"), filepath.Join(runDir, "check.log")
}

// run starts the entry, waits for health and stops it again. It returns the
// port that was actually used.
func (p smokePlan) run() (int, error) {
	if runtime.GOOS == "windows" {
		return 0, fmt.Errorf("the smoke phase requires a background server, which is Unix-only (use --no-smoke)")
	}
	bun, err := exec.LookPath("bun")
	if err != nil {
		return 0, fmt.Errorf("bun not found in PATH: %w", err)
	}
	port := p.port
	if port == 0 {
		if port, err = proc.FreePort(); err != nil {
			return 0, err
		}
	}
	if p.env == "production" && p.layout.EnvFile != "" {
		if _, err := os.Stat(p.layout.EnvAbs(p.root)); err != nil {
			return 0, fmt.Errorf("missing %s for the smoke phase (use --env development to skip): %w", p.layout.EnvFile, err)
		}
	}
	pidFile, logFile := p.files()

	// A smoke server left behind by an interrupted run must not turn the next
	// start into ErrAlreadyRunning. Stopping check.pid only touches smoke
	// servers, never the configured one.
	if _, err := p.stop(pidFile); err != nil {
		return 0, err
	}

	healthURL := fmt.Sprintf("http://localhost:%d%s", port, p.layout.HealthPath)
	fmt.Fprintf(p.out, "▸ smoke: start entry on :%d (NODE_ENV=%s)\n", port, p.env)
	pid, err := proc.Start(proc.StartOptions{
		Dir:       p.layout.StartAbs(p.root),
		Program:   bun,
		Args:      []string{p.layout.Entry},
		Env:       append(os.Environ(), "PORT="+strconv.Itoa(port), "NODE_ENV="+p.env),
		PidFile:   pidFile,
		LogFile:   logFile,
		HealthURL: healthURL,
		Timeout:   p.timeout,
		Interval:  250 * time.Millisecond,
		Diag:      p.errOut,
	})
	if err != nil {
		fmt.Fprintf(p.errOut, "smoke log: %s\n", rel(p.root, logFile))
		return port, err
	}
	if p.verbose {
		fmt.Fprintf(p.errOut, "[check] smoke pid %d, log %s\n", pid, rel(p.root, logFile))
	}
	fmt.Fprintf(p.out, "✓ smoke up, pid %d -> %s\n", pid, healthURL)

	if _, err := p.stop(pidFile); err != nil {
		return port, fmt.Errorf("stop smoke server: %w", err)
	}
	fmt.Fprintln(p.out, "✓ smoke down")
	return port, nil
}

// stop terminates the smoke server. A freshly booted server can take a moment
// to honour SIGTERM, so the grace is longer than `runbook down`'s default; the
// force-kill note is only shown with -V to keep a passing check quiet.
func (p smokePlan) stop(pidFile string) (int, error) {
	diag := io.Discard
	if p.verbose {
		diag = p.errOut
	}
	return proc.Stop(proc.StopOptions{PidFile: pidFile, Grace: 2 * time.Second, Diag: diag})
}

// rel shortens an absolute path under root for display.
func rel(root, path string) string {
	if r, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return path
}
