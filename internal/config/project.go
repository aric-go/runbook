package config

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"

	"runbook/internal/project"

	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/viper"
)

//go:embed assets/runbook.yml.tpl
var projectAssets embed.FS

// ProjectFileName is the project-level configuration shared by subcommands.
const ProjectFileName = project.ProjectFile

// DefaultDevRun is what `runbook dev` runs when the project has no runbook.yml
// at all. A present runbook.yml must declare project.dev.run itself.
const DefaultDevRun = "bun run dev"

// InitTemplate returns the embedded runbook.yml template used by `runbook init`.
func InitTemplate() ([]byte, error) {
	return projectAssets.ReadFile("assets/runbook.yml.tpl")
}

// Commands is either one command or an ordered list of commands. YAML accepts a
// string or a list of strings; each entry is passed verbatim to the platform
// shell. There is no bare-word lookup, no package.json script resolution and no
// per-field executor: run: means "run this through the shell".
type Commands []string

// commandsDecodeHook normalises "string | list of strings" into Commands. The
// value shape is strict: non-string elements are rejected instead of coerced.
func commandsDecodeHook() mapstructure.DecodeHookFunc {
	commandsType := reflect.TypeOf(Commands(nil))
	return func(_ reflect.Type, to reflect.Type, data any) (any, error) {
		if to != commandsType {
			return data, nil
		}
		switch v := data.(type) {
		case nil:
			return Commands(nil), nil
		case string:
			return Commands{v}, nil
		case []string:
			return Commands(v), nil
		case []any:
			out := make(Commands, 0, len(v))
			for i, item := range v {
				s, ok := item.(string)
				if !ok {
					return nil, fmt.Errorf("command %d is %T, want a string", i+1, item)
				}
				out = append(out, s)
			}
			return out, nil
		}
		return data, nil
	}
}

// keyHints turns a known-removed key into an actionable message instead of a
// bare unknown-key error. There is no compatibility layer: old names are gone.
var keyHints = map[string]string{
	"project.dev.script":           "renamed to project.dev.run",
	"project.check.steps":          "renamed to project.check.run",
	"deploy.build_script":          "renamed to deploy.run",
	"deploy.remote.build_script":   "renamed to deploy.remote.run",
	"deploy.remote.migrate_script": "removed, write it as a deploy.remote.run command",
	"deploy.remote.migrate":        "removed, write it as a deploy.remote.run command",
	"deploy.remote.db_file":        "removed, deploy does not manage databases (write it as a deploy.remote.run command)",
	"deploy.remote.backup_dir":     "removed, deploy does not manage databases (write it as a deploy.remote.run command)",
	"deploy.remote.branch":         "removed, deploy follows the checked-out branch",
	"deploy.remote.public_url":     "removed, deploy only probes the service health path",
	"deploy.remote.api_port":       "removed, taken from project.start.port",
	"deploy.remote.health_path":    "removed, taken from project.start.health_path",
	"deploy.remote.health_timeout": "removed, fixed at 30s",
	"deploy.remote.install_args":   "removed, always bun install --frozen-lockfile",
	"deploy.remote.bun_registry":   "removed, bun install uses the server default registry",
	"deploy.local":                 "removed, taken from project.start",
}

// ProjectConfig mirrors the top-level sections of runbook.yml.
type ProjectConfig struct {
	Project ProjectSection `mapstructure:"project"`
	Deploy  DeployConfig   `mapstructure:"deploy"`
}

// ProjectSection declares the layout and the commands used by dev/check.
// Missing sections keep the layout defaults of the layout kind.
type ProjectSection struct {
	Layout string       `mapstructure:"layout"`
	Dev    DevConfig    `mapstructure:"dev"`
	Start  StartConfig  `mapstructure:"start"`
	Check  *CheckConfig `mapstructure:"check"`
}

type DevConfig struct {
	Run Commands `mapstructure:"run"`
}

type StartConfig struct {
	Dir        string `mapstructure:"dir"`
	Entry      string `mapstructure:"entry"`
	Port       int    `mapstructure:"port"`
	HealthPath string `mapstructure:"health_path"`
	PidFile    string `mapstructure:"pid_file"`
	LogFile    string `mapstructure:"log_file"`
	EnvFile    string `mapstructure:"env_file"`
}

// CheckConfig mirrors the project.check section read by `runbook check`.
type CheckConfig struct {
	Run   Commands     `mapstructure:"run"`
	Smoke *SmokeConfig `mapstructure:"smoke"`
}

// SmokeConfig is the "start the service once and probe its health" step of
// check. Whether it runs is a behaviour switch, so enabled must be written.
type SmokeConfig struct {
	Enabled *bool         `mapstructure:"enabled"`
	Env     string        `mapstructure:"env"`
	Port    int           `mapstructure:"port"`
	Timeout time.Duration `mapstructure:"timeout"`
}

// DevRun returns the single foreground command used by `runbook dev`.
func (c ProjectConfig) DevRun() (string, error) {
	cmds, err := normalizeCommands("project.dev.run", c.Project.Dev.Run)
	if err != nil {
		return "", err
	}
	switch len(cmds) {
	case 0:
		return "", fmt.Errorf("project.dev.run is missing (dev runs one foreground command, e.g. \"bun run dev\")")
	case 1:
		return cmds[0], nil
	}
	return "", fmt.Errorf("project.dev.run has %d commands, dev runs exactly one foreground command", len(cmds))
}

// ValidateCheck returns a check config that is safe to execute.
func (c ProjectConfig) ValidateCheck() (CheckConfig, error) {
	if c.Project.Check == nil {
		return CheckConfig{}, fmt.Errorf("project.check is missing (see the runbook init template)")
	}
	cfg := *c.Project.Check
	run, err := normalizeCommands("project.check.run", cfg.Run)
	if err != nil {
		return cfg, err
	}
	cfg.Run = run
	if cfg.Smoke == nil {
		return cfg, fmt.Errorf("project.check.smoke must be set: enabled/env/port/timeout (enabled: false skips the service probe)")
	}
	smoke := *cfg.Smoke
	if smoke.Enabled == nil {
		return cfg, fmt.Errorf("project.check.smoke.enabled must be set to true or false")
	}
	if smoke.Env == "" {
		smoke.Env = "production"
	}
	if smoke.Timeout == 0 {
		smoke.Timeout = 20 * time.Second
	}
	if smoke.Port < 0 || smoke.Port > 65535 {
		return cfg, fmt.Errorf("project.check.smoke.port must be between 0 (auto) and 65535")
	}
	if smoke.Timeout < 0 {
		return cfg, fmt.Errorf("project.check.smoke.timeout must be positive")
	}
	cfg.Smoke = &smoke
	return cfg, nil
}

// DeployConfig mirrors the deploy section. Local restarts the service on this
// machine; remote updates an existing git clone on the server with a pull.
// Port, health path, branch and the install command are derived from
// project.start / git, so they are not configurable here.
type DeployConfig struct {
	Mode        string       `mapstructure:"mode"`
	Level       string       `mapstructure:"level"`
	Bump        *bool        `mapstructure:"bump"`
	VersionFile string       `mapstructure:"version_file"`
	Run         Commands     `mapstructure:"run"`
	Remote      RemoteConfig `mapstructure:"remote"`
}

// RemoteConfig describes the server-side git clone that deploy updates. No
// files are uploaded: app_dir is expected to already be a clone of this repo.
// Backups, migrations and any other app-level step are plain run commands.
type RemoteConfig struct {
	Host    string   `mapstructure:"host"`
	AppDir  string   `mapstructure:"app_dir"`
	Service string   `mapstructure:"service"`
	Run     Commands `mapstructure:"run"`
}

// Layout resolves the project layout with defaults applied.
func (c ProjectConfig) Layout() project.Layout {
	kind := strings.TrimSpace(c.Project.Layout)
	l := project.DefaultLayout()
	if kind == project.LayoutSingle {
		l = project.DefaultSingleLayout()
	}
	l.Kind = kind
	if s := c.Project.Start.Dir; s != "" {
		l.StartDir = s
	}
	if s := c.Project.Start.Entry; s != "" {
		l.Entry = s
	}
	if p := c.Project.Start.Port; p != 0 {
		l.Port = p
	}
	if s := c.Project.Start.HealthPath; s != "" {
		l.HealthPath = s
	}
	if s := c.Project.Start.PidFile; s != "" {
		l.PidFile = s
	}
	if s := c.Project.Start.LogFile; s != "" {
		l.LogFile = s
	}
	if s := c.Project.Start.EnvFile; s != "" {
		l.EnvFile = s
	}
	return l.Normalize()
}

// ResolveLayout is the project.LayoutResolver backed by <root>/runbook.yml.
// It reports ok=false when the file is absent so the caller falls back to the
// zero-config workspace convention.
func ResolveLayout(root string) (project.Layout, bool, error) {
	cfg, ok, err := LoadProjectOptional(root)
	if err != nil || !ok {
		return project.Layout{}, false, err
	}
	return cfg.Layout(), true, nil
}

// safeValueRe rejects whitespace, quotes, shell metacharacters and control
// characters from values interpolated into remote ssh commands.
var safeValueRe = regexp.MustCompile(`^[A-Za-z0-9_@:/.+-]+$`)

// LoadProject reads <root>/runbook.yml; a missing file is an error.
func LoadProject(root string) (ProjectConfig, error) {
	cfg, ok, err := LoadProjectOptional(root)
	if err != nil {
		return ProjectConfig{}, err
	}
	if !ok {
		return ProjectConfig{}, fmt.Errorf("missing %s, run 'runbook init' to generate one", ProjectFileName)
	}
	return cfg, nil
}

// LoadProjectOptional reads <root>/runbook.yml with an isolated viper instance so
// it never merges into the embedded command strings. Unknown keys are an error:
// a typo in a field name must not silently keep the old behaviour.
func LoadProjectOptional(root string) (ProjectConfig, bool, error) {
	path := filepath.Join(root, ProjectFileName)
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return ProjectConfig{}, false, nil
		}
		return ProjectConfig{}, false, fmt.Errorf("stat %s: %w", path, err)
	}
	v := viper.New()
	v.SetConfigFile(path)
	v.SetConfigType("yaml")
	if err := v.ReadInConfig(); err != nil {
		return ProjectConfig{}, true, fmt.Errorf("read %s: %w", ProjectFileName, err)
	}
	var cfg ProjectConfig
	var md mapstructure.Metadata
	err := v.Unmarshal(&cfg,
		viper.DecodeHook(mapstructure.ComposeDecodeHookFunc(
			mapstructure.StringToTimeDurationHookFunc(),
			commandsDecodeHook(),
		)),
		func(c *mapstructure.DecoderConfig) { c.Metadata = &md },
	)
	if err != nil {
		return ProjectConfig{}, true, fmt.Errorf("parse %s: %w", ProjectFileName, err)
	}
	if unknown := describeUnknownKeys(md.Unused); unknown != "" {
		return ProjectConfig{}, true, fmt.Errorf("%s has unknown keys: %s", ProjectFileName, unknown)
	}
	return cfg, true, nil
}

func describeUnknownKeys(keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	sorted := append([]string(nil), keys...)
	sort.Strings(sorted)
	out := make([]string, 0, len(sorted))
	for _, key := range sorted {
		if hint, ok := keyHints[key]; ok {
			out = append(out, fmt.Sprintf("%s (%s)", key, hint))
			continue
		}
		out = append(out, key)
	}
	return strings.Join(out, ", ")
}

// ValidateDeploy applies defaults and checks the deploy section. Everything the
// process can derive (branch, port, health path, install command, restart) is
// derived; only what deploy cannot know is asked for.
func (c ProjectConfig) ValidateDeploy(root string, layout project.Layout) (DeployConfig, error) {
	cfg := c.Deploy
	if cfg.Level == "" {
		cfg.Level = "patch"
	}
	if cfg.VersionFile == "" {
		cfg.VersionFile = project.WebPackageJSON
		if layout.Kind == project.LayoutSingle {
			cfg.VersionFile = project.PackageJSON
		}
	}
	if cfg.Bump == nil {
		return cfg, fmt.Errorf("deploy.bump must be set to true or false")
	}
	run, err := normalizeCommands("deploy.run", cfg.Run)
	if err != nil {
		return cfg, err
	}
	cfg.Run = run
	switch cfg.Mode {
	case "local", "remote":
	default:
		return cfg, fmt.Errorf("deploy.mode must be local or remote (got %q)", cfg.Mode)
	}
	switch cfg.Level {
	case "patch", "minor", "major":
	default:
		return cfg, fmt.Errorf("deploy.level must be patch, minor, or major (got %q)", cfg.Level)
	}
	if err := validateSafe("deploy.version_file", filepath.ToSlash(cfg.VersionFile)); err != nil {
		return cfg, err
	}
	if err := validateServiceEndpoint(layout); err != nil {
		return cfg, err
	}

	if cfg.Mode == "local" {
		// A production restart needs the env file when the layout declares one.
		if layout.EnvFile != "" {
			envFile := layout.EnvAbs(root)
			if _, err := os.Stat(envFile); err != nil {
				return cfg, fmt.Errorf("restarting in production needs %s: %w", layout.EnvFile, err)
			}
		}
		return cfg, nil
	}

	r := cfg.Remote
	if r.Run, err = normalizeCommands("deploy.remote.run", r.Run); err != nil {
		return cfg, err
	}
	required := []struct{ name, value string }{
		{"deploy.remote.host", r.Host},
		{"deploy.remote.app_dir", r.AppDir},
		{"deploy.remote.service", r.Service},
	}
	for _, q := range required {
		if q.value == "" {
			return cfg, fmt.Errorf("%s is required for mode: remote", q.name)
		}
		if err := validateSafe(q.name, q.value); err != nil {
			return cfg, err
		}
	}
	cfg.Remote = r
	return cfg, nil
}

// validateServiceEndpoint rejects a layout whose port or health path cannot be
// used to probe the service; deploy uses them verbatim on both modes.
func validateServiceEndpoint(layout project.Layout) error {
	if layout.Port <= 0 || layout.Port > 65535 {
		return fmt.Errorf("project.start.port must be between 1 and 65535 (got %d)", layout.Port)
	}
	if !strings.HasPrefix(layout.HealthPath, "/") {
		return fmt.Errorf("project.start.health_path must start with '/'")
	}
	if err := validateSafe("project.start.health_path", layout.HealthPath); err != nil {
		return err
	}
	return nil
}

// normalizeCommands trims entries and rejects empty ones: an empty command is a
// mistake, not a no-op to skip silently.
func normalizeCommands(name string, commands Commands) (Commands, error) {
	out := make(Commands, 0, len(commands))
	for i, command := range commands {
		command = strings.TrimSpace(command)
		if command == "" {
			return nil, fmt.Errorf("%s[%d] is empty", name, i+1)
		}
		out = append(out, command)
	}
	return out, nil
}

func validateSafe(name, value string) error {
	if !safeValueRe.MatchString(value) {
		return fmt.Errorf("%s contains unsafe characters: %q", name, value)
	}
	return nil
}
