package cmd

import (
	"errors"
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
	ver "runbook/internal/version"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func newDeployCmd() *cobra.Command {
	var dryRun bool
	c := &cobra.Command{
		Use:     "deploy [target] [level]",
		Aliases: []string{"dp"},
		Short:   viper.GetString("commands.deploy.short"),
		Long:    viper.GetString("commands.deploy.long"),
		Args:    cobra.MaximumNArgs(2),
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
			if len(args) >= 1 {
				loaded.Deploy.Target = args[0]
			}
			if len(args) >= 2 {
				loaded.Deploy.Level = args[1]
			}
			cfg, err := loaded.ValidateDeploy(root, layout)
			if err != nil {
				return err
			}
			if legacy := config.LegacyEnv(); len(legacy) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), viper.GetString("commands.deploy.legacy_env")+"\n", strings.Join(legacy, ", "))
			}

			deps := []string{"runbook", "bun", "curl", "git"}
			if cfg.Mode == "remote" {
				deps = append(deps, "ssh", "rsync")
			}
			programs, err := lookPathAll(deps)
			if err != nil {
				return err
			}
			verbose, _ := cmd.Flags().GetBool("verbose")
			r := &deployRunner{
				cmd:      cmd,
				cfg:      cfg,
				layout:   layout,
				root:     root,
				dryRun:   dryRun,
				verbose:  verbose,
				out:      cmd.OutOrStdout(),
				errOut:   cmd.ErrOrStderr(),
				programs: programs,
			}
			return r.execute()
		},
	}
	c.Flags().BoolVarP(&dryRun, "dry-run", "n", false, viper.GetString("commands.deploy.dry_run"))
	return c
}

type deployRunner struct {
	cmd      *cobra.Command
	cfg      config.DeployConfig
	layout   project.Layout
	root     string
	dryRun   bool
	verbose  bool
	out      io.Writer
	errOut   io.Writer
	programs map[string]string
}

func (r *deployRunner) step(format string, args ...any) {
	prefix := "▸ "
	if r.dryRun {
		prefix = "[dry-run] ▸ "
	}
	fmt.Fprintf(r.out, prefix+format+"\n", args...)
}

func (r *deployRunner) ok(format string, args ...any) {
	prefix := "✓ "
	if r.dryRun {
		prefix = "✓ [dry-run] "
	}
	fmt.Fprintf(r.out, prefix+format+"\n", args...)
}

func (r *deployRunner) warn(format string, args ...any) {
	fmt.Fprintf(r.errOut, "! "+format+"\n", args...)
}

func (r *deployRunner) printCommand(name string, args ...string) {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = strconv.Quote(a)
	}
	fmt.Fprintf(r.out, "  $ %s %s\n", name, strings.Join(quoted, " "))
}

// run executes a local command with root as its working directory, or only
// prints it in dry-run mode.
func (r *deployRunner) run(name string, args ...string) error {
	if r.dryRun {
		r.printCommand(name, args...)
		return nil
	}
	if r.verbose {
		fmt.Fprintf(r.errOut, "[deploy] %s %s\n", name, strings.Join(args, " "))
	}
	c := exec.Command(r.programs[name], args...)
	c.Dir = r.root
	c.Stdout = r.out
	c.Stderr = r.errOut
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// runAllowFail runs a local verification command whose failure is only a warning.
func (r *deployRunner) runAllowFail(name string, args ...string) {
	if r.dryRun {
		r.printCommand(name, args...)
		return
	}
	c := exec.Command(r.programs[name], args...)
	c.Dir = r.root
	c.Stdout = r.out
	c.Stderr = r.errOut
	if err := c.Run(); err != nil {
		r.warn("%s check failed: %v", name, err)
	}
}

func (r *deployRunner) git(args ...string) (int, error) {
	c := exec.Command(r.programs["git"], args...)
	c.Dir = r.root
	c.Stdout = io.Discard
	c.Stderr = io.Discard
	err := c.Run()
	if err == nil {
		return 0, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), nil
	}
	return -1, err
}

func (r *deployRunner) ssh(host, script string, allowFail bool) error {
	err := r.sshRaw(host, script, false)
	if err != nil && allowFail {
		r.warn("remote command failed: %v", err)
		return nil
	}
	return err
}

func (r *deployRunner) sshRaw(host, script string, quiet bool) error {
	args := []string{"-o", "BatchMode=yes", host, script}
	if r.dryRun {
		r.printCommand("ssh", args...)
		return nil
	}
	if r.verbose {
		fmt.Fprintf(r.errOut, "[deploy] ssh %s %s\n", host, script)
	}
	c := exec.Command(r.programs["ssh"], args...)
	if quiet {
		c.Stdout = io.Discard
		c.Stderr = io.Discard
	} else {
		c.Stdout = r.out
		c.Stderr = r.errOut
	}
	if err := c.Run(); err != nil {
		return fmt.Errorf("ssh %s: %w", host, err)
	}
	return nil
}

func (r *deployRunner) execute() error {
	if r.dryRun {
		fmt.Fprintln(r.out, viper.GetString("commands.deploy.dry_run_notice"))
	}
	if r.cfg.Bump == nil || *r.cfg.Bump {
		if err := r.bumpVersion(); err != nil {
			return err
		}
	}
	if script := strings.TrimSpace(r.cfg.BuildScript); script != "" {
		r.step("run build script")
		if err := r.runScript(script); err != nil {
			return err
		}
	}
	switch r.cfg.Mode {
	case "local":
		if r.cfg.Target == "api" || r.cfg.Target == "all" {
			if err := r.deployLocal(); err != nil {
				return err
			}
		}
	case "remote":
		if err := r.deployRemote(); err != nil {
			return err
		}
	}
	r.ok("deploy complete: mode=%s target=%s", r.cfg.Mode, r.cfg.Target)
	return nil
}

// runScript executes a user-configured build script from runbook.yml through
// the platform shell, or prints it in dry-run mode. The script is trusted
// project configuration (checked into git), unlike remote ssh parameters.
func (r *deployRunner) runScript(script string) error {
	if r.dryRun {
		fmt.Fprintf(r.out, "  $ %s\n", script)
		return nil
	}
	var name string
	var args []string
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/C", script}
	} else {
		name, args = "sh", []string{"-c", script}
	}
	if r.verbose {
		fmt.Fprintf(r.errOut, "[deploy] %s %s\n", name, strings.Join(args, " "))
	}
	c := exec.Command(name, args...)
	c.Dir = r.root
	c.Stdout = r.out
	c.Stderr = r.errOut
	if err := c.Run(); err != nil {
		return fmt.Errorf("build script %q: %w", script, err)
	}
	return nil
}

func (r *deployRunner) bumpVersion() error {
	file := r.cfg.VersionFile
	r.step("bump version in %s (%s)", file, r.cfg.Level)
	abs := file
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(r.root, file)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("stat %s: %w", file, err)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return fmt.Errorf("read %s: %w", file, err)
	}
	src, cur, err := ver.EnsureVersion(string(data), "0.0.0")
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	next, err := ver.Next(cur, r.cfg.Level, "")
	if err != nil {
		return err
	}
	if r.dryRun {
		fmt.Fprintf(r.out, "  %s: %s -> %s\n", file, cur, next)
		return nil
	}
	updated, err := ver.ReplaceVersion(src, next.String())
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if err := os.WriteFile(abs, []byte(updated), info.Mode().Perm()); err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}
	r.ok("%s -> %s", file, next)

	if code, err := r.git("rev-parse", "--git-dir"); err != nil || code != 0 {
		r.warn("not a git repository, skip release commit")
		return nil
	}
	code, err := r.git("diff", "--quiet", "--", file)
	if err != nil {
		return err
	}
	if code == 0 {
		r.warn("%s unchanged, skip release commit", file)
		return nil
	}
	msg := "chore(release): v" + next.String()
	code, err = r.git("commit", "-q", "-m", msg, "--", file)
	if err != nil {
		return err
	}
	if code != 0 {
		r.warn("release commit failed; deploy continues")
		return nil
	}
	r.ok("committed %s", msg)
	return nil
}

func (r *deployRunner) deployLocal() error {
	l := r.cfg.Local
	pidFile := r.layout.PidAbs(r.root)
	logFile := r.layout.LogAbs(r.root)
	healthURL := fmt.Sprintf("http://localhost:%d%s", l.APIPort, l.HealthPath)

	if r.dryRun {
		r.step("restart backend (production, port %d)", l.APIPort)
		r.printCommand("runbook", "down")
		r.printCommand("runbook", "start", "-p", strconv.Itoa(l.APIPort), "--prod", "-H", l.HealthPath, "-t", l.HealthTimeout.String())
		return nil
	}
	r.step("restart backend (production, port %d)", l.APIPort)
	if _, err := proc.Stop(proc.StopOptions{PidFile: pidFile, Grace: 500 * time.Millisecond, Diag: r.errOut}); err != nil {
		return err
	}
	pid, err := proc.Start(proc.StartOptions{
		Dir:       r.layout.StartAbs(r.root),
		Program:   r.programs["bun"],
		Args:      []string{r.layout.Entry},
		Env:       append(os.Environ(), "PORT="+strconv.Itoa(l.APIPort), "NODE_ENV=production"),
		PidFile:   pidFile,
		LogFile:   logFile,
		HealthURL: healthURL,
		Timeout:   l.HealthTimeout,
		Interval:  250 * time.Millisecond,
		Diag:      r.errOut,
	})
	if errors.Is(err, proc.ErrAlreadyRunning) {
		return fmt.Errorf("server already running, pid %d (stop it first)", pid)
	}
	if err != nil {
		return err
	}
	r.ok("backend up, pid %d -> %s", pid, healthURL)
	return nil
}

func (r *deployRunner) deployRemote() error {
	rm := r.cfg.Remote
	if r.cfg.Target == "web" || r.cfg.Target == "all" {
		if err := r.syncWeb(rm); err != nil {
			return err
		}
	}
	if r.cfg.Target == "api" || r.cfg.Target == "all" {
		if rm.Src != "" {
			if err := r.syncProject(rm); err != nil {
				return err
			}
		} else if err := r.syncWorkspaceServer(rm); err != nil {
			return err
		}
	}

	if rm.PublicURL != "" && r.cfg.Target != "api" {
		r.step("verify public endpoint %s%s", rm.PublicURL, rm.HealthPath)
		r.runAllowFail("curl", "-fsS", "-m", "6", rm.PublicURL+rm.HealthPath)
	}
	return nil
}

// syncWeb uploads the built static assets to web_dir (workspace layout only).
func (r *deployRunner) syncWeb(rm config.RemoteConfig) error {
	dist := r.cfg.WebDist
	r.step("upload static assets -> %s:%s", rm.Host, rm.WebDir)
	if err := r.ssh(rm.Host, "mkdir -p -- "+rm.WebDir, false); err != nil {
		return err
	}
	args := []string{"-az"}
	if rm.RSyncDelete {
		args = append(args, "--delete")
	}
	args = append(args, "--no-owner", "--no-group", strings.TrimSuffix(dist, "/")+"/", rm.Host+":"+rm.WebDir+"/")
	if err := r.run("rsync", args...); err != nil {
		return err
	}
	r.ok("web assets uploaded")
	return nil
}

// syncProject syncs a whole single-package project to app_dir, then installs,
// backs up the SQLite database, runs migrations and restarts the service.
func (r *deployRunner) syncProject(rm config.RemoteConfig) error {
	r.step("upload project -> %s:%s", rm.Host, rm.AppDir)
	if err := r.ssh(rm.Host, "mkdir -p -- "+rm.AppDir, false); err != nil {
		return err
	}
	args := []string{"-az"}
	if rm.RSyncDelete {
		args = append(args, "--delete")
	}
	args = append(args, "--no-owner", "--no-group")
	for _, e := range rm.Excludes {
		args = append(args, "--exclude", e)
	}
	args = append(args, strings.TrimSuffix(rm.Src, "/")+"/", rm.Host+":"+rm.AppDir+"/")
	if err := r.run("rsync", args...); err != nil {
		return err
	}
	r.ok("project synced (remote secrets, .run and *.sqlite3 preserved)")

	r.step("install remote dependencies")
	install := "{ command -v bun >/dev/null || export PATH=\"/usr/local/bin:$PATH\"; } && " +
		"cd " + rm.AppDir + " && bun install --frozen-lockfile --registry=" + rm.BunRegistry
	if err := r.ssh(rm.Host, install, false); err != nil {
		return err
	}
	r.ok("remote dependencies ready")

	if rm.DBFile != "" {
		if err := r.backupRemoteDB(rm); err != nil {
			return err
		}
	}
	if script := strings.TrimSpace(rm.Migrate); script != "" {
		r.step("run remote migrations")
		cmd := "cd " + rm.AppDir + " && "
		if rm.DBFile != "" {
			cmd += "DATABASE_FILE=" + rm.DBFile + " "
		}
		cmd += script
		if err := r.ssh(rm.Host, cmd, false); err != nil {
			return err
		}
		r.ok("migrations applied")
	}

	r.step("restart service %s", rm.Service)
	if err := r.ssh(rm.Host, "systemctl restart "+rm.Service, false); err != nil {
		return err
	}
	if !r.dryRun {
		if err := r.waitRemoteHealth(); err != nil {
			_ = r.ssh(rm.Host, "journalctl -u "+rm.Service+" -n 50 --no-pager", true)
			return err
		}
		r.ok("remote backend healthy")
	}
	return nil
}

// syncWorkspaceServer keeps the historical Bun workspace upload (root package
// files + apps/server) for projects that did not set deploy.remote.src.
func (r *deployRunner) syncWorkspaceServer(rm config.RemoteConfig) error {
	r.step("upload backend -> %s:%s", rm.Host, rm.AppDir)
	if err := r.ssh(rm.Host, "mkdir -p -- "+rm.AppDir+"/"+project.ServerDir, false); err != nil {
		return err
	}
	if err := r.run("rsync", "-az", "package.json", "bun.lock", rm.Host+":"+rm.AppDir+"/"); err != nil {
		return err
	}
	args := []string{"-az"}
	if rm.RSyncDelete {
		args = append(args, "--delete")
	}
	args = append(args,
		"--exclude", "node_modules", "--exclude", "data", "--exclude", ".run",
		"--exclude", "dist", "--exclude", ".env", "--exclude", ".env.production",
		project.ServerDir+"/", rm.Host+":"+rm.AppDir+"/"+project.ServerDir+"/")
	if err := r.run("rsync", args...); err != nil {
		return err
	}
	r.ok("backend code synced (remote .env.production and data/ preserved)")

	r.step("install remote dependencies")
	install := "{ command -v bun >/dev/null || export PATH=\"/usr/local/bin:$PATH\"; } && " +
		"cd " + rm.AppDir + " && bun install --production --filter @starter/server --registry=" + rm.BunRegistry
	if err := r.ssh(rm.Host, install, false); err != nil {
		return err
	}
	r.ok("remote dependencies ready")

	if rm.DBFile != "" {
		if err := r.backupRemoteDB(rm); err != nil {
			return err
		}
	}
	if script := strings.TrimSpace(rm.Migrate); script != "" {
		r.step("run remote migrations")
		cmd := "cd " + rm.AppDir + " && "
		if rm.DBFile != "" {
			cmd += "DATABASE_FILE=" + rm.DBFile + " "
		}
		cmd += script
		if err := r.ssh(rm.Host, cmd, false); err != nil {
			return err
		}
		r.ok("migrations applied")
	}

	r.step("restart service %s", rm.Service)
	if err := r.ssh(rm.Host, "systemctl restart "+rm.Service, false); err != nil {
		return err
	}
	if !r.dryRun {
		if err := r.waitRemoteHealth(); err != nil {
			_ = r.ssh(rm.Host, "journalctl -u "+rm.Service+" -n 30 --no-pager", true)
			return err
		}
		r.ok("remote backend healthy")
	}
	return nil
}

// backupRemoteDB snapshots the server-side SQLite file before migrations run.
// sqlite3's .backup is WAL-safe, unlike a plain cp of the database file.
func (r *deployRunner) backupRemoteDB(rm config.RemoteConfig) error {
	// Relative backup_dir lives under app_dir; an absolute one is used as-is so
	// backups can sit on the same persistent disk as the database.
	backupDir := strings.TrimSuffix(rm.BackupDir, "/")
	if backupDir == "" {
		backupDir = "backups"
	}
	if !strings.HasPrefix(backupDir, "/") {
		backupDir = rm.AppDir + "/" + backupDir
	}
	stamp := time.Now().UTC().Format("20060102-150405")
	dest := backupDir + "/app-" + stamp + ".sqlite3"
	r.step("backup remote database -> %s", dest)
	script := "mkdir -p -- " + backupDir + ` && sqlite3 ` + rm.DBFile + ` ".backup ` + dest + `"`
	if err := r.ssh(rm.Host, script, false); err != nil {
		return err
	}
	r.ok("database backed up")
	return nil
}

func (r *deployRunner) waitRemoteHealth() error {
	rm := r.cfg.Remote
	url := fmt.Sprintf("http://localhost:%d%s", rm.APIPort, rm.HealthPath)
	script := "curl -fsS -m 2 " + url
	deadline := time.Now().Add(rm.HealthTimeout)
	var lastErr error
	for {
		lastErr = r.sshRaw(rm.Host, script, true)
		if lastErr == nil {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("remote health check failed after %s: %w", rm.HealthTimeout, lastErr)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func lookPathAll(names []string) (map[string]string, error) {
	found := make(map[string]string, len(names))
	for _, name := range names {
		p, err := exec.LookPath(name)
		if err != nil {
			return nil, fmt.Errorf("required command %q not found in PATH", name)
		}
		found[name] = p
	}
	return found, nil
}
