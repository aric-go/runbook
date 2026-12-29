package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"runbook/internal/config"
	"runbook/internal/proc"
	"runbook/internal/project"
	"runbook/internal/shell"
	ver "runbook/internal/version"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func newDeployCmd() *cobra.Command {
	var dryRun, push, hard bool
	c := &cobra.Command{
		Use:     "deploy [level]",
		Aliases: []string{"dp"},
		Short:   viper.GetString("commands.deploy.short"),
		Long:    viper.GetString("commands.deploy.long"),
		Args:    cobra.MaximumNArgs(1),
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
				loaded.Deploy.Level = args[0]
			}
			cfg, err := loaded.ValidateDeploy(root, layout)
			if err != nil {
				return err
			}

			deps := []string{"git"}
			switch cfg.Mode {
			case "local":
				deps = append(deps, "bun")
			case "remote":
				deps = append(deps, "ssh")
				if cfg.Remote.PublicURL != "" {
					deps = append(deps, "curl")
				}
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
				push:     push,
				hard:     hard,
				verbose:  verbose,
				out:      cmd.OutOrStdout(),
				errOut:   cmd.ErrOrStderr(),
				programs: programs,
			}
			return r.execute()
		},
	}
	c.Flags().BoolVarP(&dryRun, "dry-run", "n", false, viper.GetString("commands.deploy.dry_run"))
	c.Flags().BoolVar(&push, "push", false, viper.GetString("commands.deploy.push"))
	c.Flags().BoolVar(&hard, "hard", false, viper.GetString("commands.deploy.hard"))
	return c
}

type deployRunner struct {
	cmd      *cobra.Command
	cfg      config.DeployConfig
	layout   project.Layout
	root     string
	dryRun   bool
	push     bool
	hard     bool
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

func (r *deployRunner) printSSH(host, script string) {
	if strings.Contains(script, "\n") {
		fmt.Fprintf(r.out, "  $ ssh %s <<'EOF'\n", host)
		for _, line := range strings.Split(strings.TrimRight(script, "\n"), "\n") {
			fmt.Fprintf(r.out, "    %s\n", line)
		}
		fmt.Fprintln(r.out, "  EOF")
		return
	}
	fmt.Fprintf(r.out, "  $ ssh %s %s\n", host, strconv.Quote(script))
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

// git runs git for its exit code only (used by the release commit).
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

// gitOut runs git and returns its trimmed stdout.
func (r *deployRunner) gitOut(args ...string) (string, error) {
	c := exec.Command(r.programs["git"], args...)
	c.Dir = r.root
	var out, errb bytes.Buffer
	c.Stdout = &out
	c.Stderr = &errb
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

func (r *deployRunner) sshArgs(host, script string) []string {
	return []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=10", host, script}
}

// sshRun runs a remote command, streaming its output.
func (r *deployRunner) sshRun(host, script string) error {
	if r.dryRun {
		r.printSSH(host, script)
		return nil
	}
	if r.verbose {
		fmt.Fprintf(r.errOut, "[deploy] ssh %s %s\n", host, script)
	}
	c := exec.Command(r.programs["ssh"], r.sshArgs(host, script)...)
	c.Stdout = r.out
	c.Stderr = r.errOut
	if err := c.Run(); err != nil {
		return fmt.Errorf("ssh %s: %w", host, err)
	}
	return nil
}

// sshOut runs a remote command and returns its trimmed stdout.
func (r *deployRunner) sshOut(host, script string) (string, error) {
	if r.dryRun {
		r.printSSH(host, script)
		return "", nil
	}
	var out bytes.Buffer
	c := exec.Command(r.programs["ssh"], r.sshArgs(host, script)...)
	c.Stdout = &out
	c.Stderr = r.errOut
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("ssh %s: %w", host, err)
	}
	return strings.TrimSpace(out.String()), nil
}

// sshQuiet runs a remote command for its exit status only (health polling).
func (r *deployRunner) sshQuiet(host, script string) error {
	c := exec.Command(r.programs["ssh"], r.sshArgs(host, script)...)
	c.Stdout = io.Discard
	c.Stderr = io.Discard
	return c.Run()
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
	if len(r.cfg.Run) > 0 {
		r.step("run local preflight commands")
		if err := r.runCommands(r.cfg.Run); err != nil {
			return err
		}
	}
	switch r.cfg.Mode {
	case "local":
		if err := r.deployLocal(); err != nil {
			return err
		}
	case "remote":
		if err := r.deployRemote(); err != nil {
			return err
		}
	}
	r.ok("deploy complete: mode=%s", r.cfg.Mode)
	return nil
}

// runCommands executes deploy.run through the platform shell, or prints the
// commands in dry-run mode. They are trusted project configuration (checked into
// git), unlike the remote ssh parameters that are validated field by field.
func (r *deployRunner) runCommands(commands []string) error {
	if r.dryRun {
		for _, command := range commands {
			fmt.Fprintf(r.out, "  $ %s\n", command)
		}
		return nil
	}
	if err := shell.Each(r.out, r.errOut, r.root, commands, r.verbose); err != nil {
		return fmt.Errorf("deploy.run %w", err)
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

	r.step("restart backend (production, port %d)", l.APIPort)
	if r.dryRun {
		r.printCommand("runbook", "down")
		r.printCommand("runbook", "start", "-p", strconv.Itoa(l.APIPort), "--prod", "-H", l.HealthPath, "-t", l.HealthTimeout.String())
		return nil
	}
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

// deployRemote updates the existing git clone in deploy.remote.app_dir and
// restarts the service. Nothing is uploaded: the server pulls commits this
// machine has already published.
func (r *deployRunner) deployRemote() error {
	rm := r.cfg.Remote
	branch := rm.Branch
	if branch == "" {
		b, err := r.localBranch()
		if err != nil {
			return err
		}
		branch = b
	} else if local, err := r.localBranch(); err != nil {
		return err
	} else if local != branch {
		// The push check reads @{u} of the checked-out branch, so pinning another
		// branch in runbook.yml would silently deploy something else.
		return fmt.Errorf("deploy.remote.branch is %q but %q is checked out; check out %q or leave branch empty to follow the current branch", branch, local, branch)
	}
	r.step("deploy %s -> %s:%s", branch, rm.Host, rm.AppDir)

	r.step("check local %s is pushed", branch)
	if err := r.checkPushed(branch); err != nil {
		if !r.dryRun {
			return err
		}
		r.warn("would stop here: %v", err)
	}

	if r.push {
		r.step("push %s to origin", branch)
		if err := r.run("git", "push", "origin", "HEAD:"+branch); err != nil {
			return err
		}
	}

	if err := r.preflightRemote(rm); err != nil {
		return err
	}

	r.step("pull on %s:%s", rm.Host, rm.AppDir)
	oldHead, err := r.remoteHead(rm)
	if err != nil {
		return err
	}
	if oldHead != "" {
		fmt.Fprintf(r.out, "  old %s\n", shortSHA(oldHead))
	}
	sync := "git merge --ff-only origin/" + branch
	if r.hard {
		sync = "git reset --hard origin/" + branch
	}
	pullScript := "cd " + rm.AppDir + " && git fetch --prune origin && " + sync
	if err := r.sshRun(rm.Host, pullScript); err != nil {
		_ = r.sshRun(rm.Host, "cd "+rm.AppDir+" && git status --porcelain")
		if r.hard {
			return err
		}
		return fmt.Errorf("pull failed on %s: the server clone has local changes or diverged (see git status above); rerun with --hard to reset it to origin/%s", rm.Host, branch)
	}

	newHead, err := r.remoteHead(rm)
	if err != nil {
		return err
	}
	if newHead != "" {
		fmt.Fprintf(r.out, "  new %s\n", shortSHA(newHead))
	}
	if !r.dryRun {
		localHead, err := r.gitOut("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		if newHead != localHead {
			return fmt.Errorf("server HEAD %s does not match local HEAD %s; the server did not get what you committed (branch %s?)", shortSHA(newHead), shortSHA(localHead), branch)
		}
		r.ok("server checked out %s", shortSHA(newHead))
	}

	if rm.InstallArgs != "" {
		r.step("install remote dependencies")
		script := bunOnPath() + "cd " + rm.AppDir + " && bun install " + rm.InstallArgs + " --registry=" + rm.BunRegistry
		if err := r.sshRun(rm.Host, script); err != nil {
			return err
		}
		if !r.dryRun {
			r.ok("remote dependencies ready")
		}
	}

	if len(rm.Run) > 0 {
		r.step("run deploy.remote.run on %s", rm.Host)
		if err := r.sshRun(rm.Host, remoteScript(rm.AppDir, rm.Run)); err != nil {
			return err
		}
		if !r.dryRun {
			r.ok("remote commands done")
		}
	}

	if rm.DBFile != "" {
		if err := r.backupRemoteDB(rm); err != nil {
			return err
		}
	}
	if len(rm.Migrate) > 0 {
		r.step("run deploy.remote.migrate")
		commands := rm.Migrate
		if rm.DBFile != "" {
			prefix := "DATABASE_FILE=" + rm.DBFile + " "
			commands = make([]string, len(rm.Migrate))
			for i, command := range rm.Migrate {
				commands[i] = prefix + command
			}
		}
		if err := r.sshRun(rm.Host, remoteScript(rm.AppDir, commands)); err != nil {
			return err
		}
		if !r.dryRun {
			r.ok("migrations applied")
		}
	}

	r.step("restart service %s", rm.Service)
	if err := r.sshRun(rm.Host, "systemctl restart "+rm.Service); err != nil {
		return err
	}
	if err := r.waitRemoteHealth(rm); err != nil {
		if !r.dryRun {
			_ = r.sshRun(rm.Host, "journalctl -u "+rm.Service+" -n 50 --no-pager")
		}
		return err
	}
	if !r.dryRun {
		r.ok("remote backend healthy")
	}

	if rm.PublicURL != "" {
		r.step("verify public endpoint %s%s", rm.PublicURL, rm.HealthPath)
		r.runAllowFail("curl", "-fsS", "-m", "6", rm.PublicURL+rm.HealthPath)
	}

	if !r.dryRun && newHead != "" {
		r.ok("deployed %s (%s) on %s", shortSHA(newHead), branch, rm.Host)
		if oldHead != "" && oldHead != newHead {
			r.ok("rollback: ssh %s 'cd %s && git reset --hard %s && systemctl restart %s'", rm.Host, rm.AppDir, shortSHA(oldHead), rm.Service)
		}
	}
	return nil
}

// preflightRemote makes sure app_dir is already a clone and that the tools the
// pipeline needs are installed. Deployment never bootstraps the server.
func (r *deployRunner) preflightRemote(rm config.RemoteConfig) error {
	r.step("preflight %s:%s", rm.Host, rm.AppDir)
	if err := r.sshRun(rm.Host, "test -d "+rm.AppDir+"/.git"); err != nil {
		if r.dryRun {
			return nil
		}
		return fmt.Errorf("deploy.remote.app_dir %s is not a git clone on %s; clone it once, e.g. ssh %s 'git clone <repo-url> %s', then add the gitignored .env.production and the systemd unit %s",
			rm.AppDir, rm.Host, rm.Host, rm.AppDir, rm.Service)
	}
	bins := []string{"git", "curl"}
	if rm.InstallArgs != "" || len(rm.Run) > 0 {
		bins = append(bins, "bun")
	}
	if rm.DBFile != "" {
		bins = append(bins, "sqlite3")
	}
	var script strings.Builder
	for _, b := range bins {
		fmt.Fprintf(&script, "command -v %s >/dev/null || { echo 'missing on server: %s' >&2; exit 1; }; ", b, b)
	}
	if err := r.sshRun(rm.Host, script.String()); err != nil {
		return err
	}
	r.ok("remote clone and tools ready")
	return nil
}

func (r *deployRunner) remoteHead(rm config.RemoteConfig) (string, error) {
	script := "cd " + rm.AppDir + " && git rev-parse HEAD"
	if r.dryRun {
		r.printSSH(rm.Host, script)
		return "", nil
	}
	return r.sshOut(rm.Host, script)
}

func (r *deployRunner) localBranch() (string, error) {
	b, err := r.gitOut("rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	if b == "HEAD" {
		return "", errors.New("HEAD is detached; check out the branch you want to deploy")
	}
	return b, nil
}

// checkPushed verifies the server will pull exactly what this machine committed:
// upstream configured, nothing unmerged, and no local-only commits unless --push.
func (r *deployRunner) checkPushed(branch string) error {
	upstream, err := r.gitOut("rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if err != nil {
		return fmt.Errorf("branch %s has no upstream; push it once with 'git push -u origin %s'", branch, branch)
	}
	ahead, err := r.countCommits(upstream + "..HEAD")
	if err != nil {
		return err
	}
	behind, err := r.countCommits("HEAD.." + upstream)
	if err != nil {
		return err
	}
	if behind > 0 {
		return fmt.Errorf("local %s is %d commits behind %s; pull before deploying", branch, behind, upstream)
	}
	if ahead > 0 {
		if r.push {
			r.step("local %s is %d commits ahead of %s, --push publishes them", branch, ahead, upstream)
			return nil
		}
		return fmt.Errorf("local %s is %d commits ahead of %s; push them or rerun with --push", branch, ahead, upstream)
	}
	r.ok("local %s is in sync with %s", branch, upstream)
	return nil
}

func (r *deployRunner) countCommits(revRange string) (int, error) {
	out, err := r.gitOut("rev-list", "--count", revRange)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(out)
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
	if err := r.sshRun(rm.Host, script); err != nil {
		return err
	}
	if !r.dryRun {
		r.ok("database backed up")
	}
	return nil
}

func (r *deployRunner) waitRemoteHealth(rm config.RemoteConfig) error {
	url := fmt.Sprintf("http://localhost:%d%s", rm.APIPort, rm.HealthPath)
	script := "curl -fsS -m 2 " + url
	r.step("health check %s", url)
	if r.dryRun {
		r.printSSH(rm.Host, script)
		return nil
	}
	deadline := time.Now().Add(rm.HealthTimeout)
	var lastErr error
	for {
		lastErr = r.sshQuiet(rm.Host, script)
		if lastErr == nil {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("remote health check failed after %s: %w", rm.HealthTimeout, lastErr)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// bunOnPath guards commands against non-login ssh sessions where /usr/local/bin
// is missing from PATH.
func bunOnPath() string {
	return `{ command -v bun >/dev/null || export PATH="/usr/local/bin:$PATH"; } && `
}

// remoteScript builds the multi-line script run over ssh for deploy.remote.run
// and deploy.remote.migrate: fail fast, make bun reachable for non-interactive
// ssh shells, change into app_dir once, then run each command on its own line so
// && and pipes inside an entry keep working.
func remoteScript(appDir string, commands []string) string {
	var b strings.Builder
	b.WriteString("set -eu\n")
	b.WriteString("command -v bun >/dev/null || export PATH=\"/usr/local/bin:$PATH\"\n")
	b.WriteString("cd " + appDir + "\n")
	for _, command := range commands {
		b.WriteString(command)
		b.WriteString("\n")
	}
	return b.String()
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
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
