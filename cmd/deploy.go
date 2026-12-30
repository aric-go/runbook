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
	var dryRun, allowDirty bool
	c := &cobra.Command{
		Use:     "deploy [bump]",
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
				loaded.Deploy.Bump = args[0]
			}
			cfg, err := loaded.ValidateDeploy(layout)
			if err != nil {
				return err
			}

			deps := []string{"git"}
			switch cfg.Target {
			case "local":
				deps = append(deps, "bun")
			case "remote":
				deps = append(deps, "ssh", "rsync")
			}
			programs, err := lookPathAll(deps)
			if err != nil {
				return err
			}
			verbose, _ := cmd.Flags().GetBool("verbose")
			r := &deployRunner{
				cmd:        cmd,
				cfg:        cfg,
				layout:     layout,
				root:       root,
				dryRun:     dryRun,
				allowDirty: allowDirty,
				verbose:    verbose,
				out:        cmd.OutOrStdout(),
				errOut:     cmd.ErrOrStderr(),
				programs:   programs,
			}
			return r.execute()
		},
	}
	c.Flags().BoolVarP(&dryRun, "dry-run", "n", false, viper.GetString("commands.deploy.dry_run"))
	c.Flags().BoolVar(&allowDirty, "allow-dirty", false, viper.GetString("commands.deploy.allow_dirty"))
	return c
}

type deployRunner struct {
	cmd        *cobra.Command
	cfg        config.DeployConfig
	layout     project.Layout
	root       string
	dryRun     bool
	allowDirty bool
	verbose    bool
	out        io.Writer
	errOut     io.Writer
	programs   map[string]string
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
	if err := r.checkCleanTree(); err != nil {
		return err
	}
	if len(r.cfg.Run) > 0 {
		r.step("build on this machine (deploy.run)")
		if err := r.runCommands(r.cfg.Run); err != nil {
			return err
		}
	}
	if r.cfg.Bump != "none" {
		if err := r.bumpVersion(); err != nil {
			return err
		}
	}
	switch r.cfg.Target {
	case "local":
		if err := r.deployLocal(); err != nil {
			return err
		}
	case "remote":
		if err := r.deployRemote(); err != nil {
			return err
		}
	}
	r.ok("deploy complete: target=%s", r.cfg.Target)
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
	file := filepath.ToSlash(r.layout.VersionFile())
	r.step("bump version in %s (%s)", file, r.cfg.Bump)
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
	next, err := ver.Next(cur, r.cfg.Bump, "")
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
	port, healthPath := r.layout.Port, r.layout.HealthPath
	const healthTimeout = 10 * time.Second
	pidFile := r.layout.PidAbs(r.root)
	logFile := r.layout.LogAbs(r.root)
	healthURL := fmt.Sprintf("http://localhost:%d%s", port, healthPath)

	r.step("restart backend (production, port %d)", port)
	if r.dryRun {
		r.printCommand("runbook", "down")
		r.printCommand("runbook", "start", "-m", "production", "-p", strconv.Itoa(port), "-H", healthPath, "-t", healthTimeout.String())
		return nil
	}
	if _, err := proc.Stop(proc.StopOptions{PidFile: pidFile, Grace: 500 * time.Millisecond, Diag: r.errOut}); err != nil {
		return err
	}
	pid, err := proc.Start(proc.StartOptions{
		Dir:       r.layout.StartAbs(r.root),
		Program:   r.programs["bun"],
		Args:      []string{r.layout.Entry},
		Env:       append(os.Environ(), "PORT="+strconv.Itoa(port), "NODE_ENV=production"),
		PidFile:   pidFile,
		LogFile:   logFile,
		HealthURL: healthURL,
		Timeout:   healthTimeout,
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

// deployRemote overwrites the directory on the server with this working tree.
// The server keeps no git clone: nothing is pulled, the tree is rsynced, runtime
// data (storage/, .env*, .run/) is excluded, and the service is restarted.
func (r *deployRunner) deployRemote() error {
	rm := *r.cfg.Remote
	rev, dirty := r.revision()
	r.step("deploy %s%s -> %s:%s", rev, dirtyLabel(dirty), rm.Host, rm.AppDir)

	if err := r.preflightRemote(rm); err != nil {
		return err
	}

	old := r.remoteRevision(rm)
	if old != "" {
		fmt.Fprintf(r.out, "  old %s\n", old)
	}

	r.step("sync %s -> %s:%s", r.root, rm.Host, rm.AppDir)
	if err := r.syncTree(rm); err != nil {
		return err
	}
	newRev := rev
	if dirty {
		newRev += "+dirty"
	}
	if err := r.writeRemoteRevision(rm, newRev); err != nil {
		return err
	}
	if !r.dryRun {
		r.ok("tree synced (built on this machine, %s builds nothing)", rm.Host)
	}

	r.step("install remote dependencies")
	if err := r.sshRun(rm.Host, bunOnPath()+"cd "+rm.AppDir+" && bun install --frozen-lockfile"); err != nil {
		return err
	}
	if !r.dryRun {
		r.ok("remote dependencies ready")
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
		r.ok("deployed %s on %s", newRev, rm.Host)
		if old != "" && old != newRev {
			r.ok("rollback: git checkout the old commit locally and run deploy again (server keeps no git; was %s)", old)
		}
	}
	return nil
}

// fixedExcludes are rsync excludes nobody configures: the server's runtime data
// and this machine's local caches. A synced tree must never touch the database,
// uploads or the production dotenv, and --delete must never remove them.
var fixedExcludes = []string{
	".git/",
	"node_modules/",
	"storage/",
	".run/",
	"tmp/",
	".env*",
	".DS_Store",
}

// syncTree mirrors the whole working tree onto app_dir. exclude adds project
// specific patterns on top of fixedExcludes.
func (r *deployRunner) syncTree(rm config.RemoteConfig) error {
	args := []string{"-az", "--delete", "--itemize-changes"}
	for _, pattern := range fixedExcludes {
		args = append(args, "--exclude="+pattern)
	}
	for _, pattern := range rm.Exclude {
		args = append(args, "--exclude="+pattern)
	}
	args = append(args, r.root+"/", rm.Host+":"+rm.AppDir+"/")
	return r.run("rsync", args...)
}

// remoteRevision reads the revision marker written by the previous deploy, so the
// output can say what the server was running before this one.
func (r *deployRunner) remoteRevision(rm config.RemoteConfig) string {
	out, err := r.sshOut(rm.Host, "cat "+rm.AppDir+"/.deploy-revision 2>/dev/null")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// writeRemoteRevision records what the server now runs. With no git clone on the
// server this file is the only answer to "which version is live here?".
func (r *deployRunner) writeRemoteRevision(rm config.RemoteConfig, rev string) error {
	line := rev + " " + time.Now().Format(time.RFC3339)
	script := "cd " + rm.AppDir + " && printf '%s\\n' " + strconv.Quote(line) + " > .deploy-revision"
	return r.sshRun(rm.Host, script)
}

// revision returns the local commit and whether tracked files are dirty.
func (r *deployRunner) revision() (string, bool) {
	sha := "unknown"
	if out, err := r.gitOut("rev-parse", "--short", "HEAD"); err == nil {
		sha = out
	}
	out, err := r.gitOut("status", "--porcelain", "--untracked-files=no")
	return sha, err == nil && strings.TrimSpace(out) != ""
}

func dirtyLabel(dirty bool) string {
	if dirty {
		return " (dirty)"
	}
	return ""
}

// checkCleanTree refuses to ship uncommitted work: the server gets this exact
// tree, so what runs there must be what a commit says. Build output is ignored by
// git and therefore never blocks a deploy.
func (r *deployRunner) checkCleanTree() error {
	out, err := r.gitOut("status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) == "" || r.allowDirty {
		if r.allowDirty && strings.TrimSpace(out) != "" {
			r.warn("deploying uncommitted changes (--allow-dirty)")
		}
		return nil
	}
	return fmt.Errorf("working tree has uncommitted changes:\n%s\ncommit them first (the server runs exactly this tree), or rerun with --allow-dirty", strings.TrimSpace(out))
}

// preflightRemote makes sure the target directory exists and that the server has
// the tools the pipeline needs. There is no git on the server: app_dir is just a
// directory that gets overwritten.
func (r *deployRunner) preflightRemote(rm config.RemoteConfig) error {
	r.step("preflight %s:%s", rm.Host, rm.AppDir)
	if err := r.sshRun(rm.Host, "mkdir -p "+rm.AppDir); err != nil {
		return err
	}
	bins := []string{"bun", "curl", "rsync"}
	var script strings.Builder
	for _, b := range bins {
		fmt.Fprintf(&script, "command -v %s >/dev/null || { echo 'missing on server: %s' >&2; exit 1; }; ", b, b)
	}
	if err := r.sshRun(rm.Host, script.String()); err != nil {
		return err
	}
	r.ok("target directory and tools ready")
	return nil
}

func (r *deployRunner) waitRemoteHealth(rm config.RemoteConfig) error {
	const timeout = 30 * time.Second
	url := fmt.Sprintf("http://localhost:%d%s", r.layout.Port, r.layout.HealthPath)
	script := "curl -fsS -m 2 " + url
	r.step("health check %s", url)
	if r.dryRun {
		r.printSSH(rm.Host, script)
		return nil
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		lastErr = r.sshQuiet(rm.Host, script)
		if lastErr == nil {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("remote health check failed after %s: %w", timeout, lastErr)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// bunOnPath guards commands against non-login ssh sessions where /usr/local/bin
// is missing from PATH.
func bunOnPath() string {
	return `{ command -v bun >/dev/null || export PATH="/usr/local/bin:$PATH"; } && `
}

// remoteScript builds the multi-line script run over ssh for deploy.remote.run:
// fail fast, make bun reachable for non-interactive ssh shells, change into
// app_dir once, then run each command on its own line so && and pipes inside an
// entry keep working.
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
