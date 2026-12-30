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
	"gopkg.in/yaml.v3"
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
	"deploy.remote.migrate_script": "removed, deploy does not run migrations",
	"deploy.remote.migrate":        "removed, deploy does not run migrations",
	"deploy.remote.db_file":        "removed, deploy does not manage databases",
	"deploy.remote.backup_dir":     "removed, deploy does not manage databases",
	"deploy.remote.branch":         "removed, the whole tree is rsynced",
	"deploy.remote.copy":           "removed, the whole tree is rsynced",
	"deploy.remote.public_url":     "removed, deploy only probes the service health path",
	"deploy.remote.api_port":       "removed, taken from project.start.port",
	"deploy.remote.health_path":    "removed, taken from project.start.health_path",
	"deploy.remote.health_timeout": "removed, fixed at 30s",
	"deploy.remote.install_args":   "removed, always bun install --frozen-lockfile",
	"deploy.remote.bun_registry":   "removed, bun install uses the server default registry",
	"deploy.mode":                  "removed, declare deploy.local (this machine) or deploy.remote (server)",
	"deploy.level":                 "renamed to deploy.bump (patch | minor | major | none)",
	"project.start.dir":            "removed, derived from project.layout (single: ., workspace: apps/server)",
	"project.start.pid_file":       "removed, fixed at .run/server.pid",
	"project.start.env_file":       "removed, the dotenv file is .env.<mode>",
	"project.check.smoke.env":      "renamed to project.check.smoke.mode",
	"project.start.log_file":       "removed, fixed at .run/server.log",
	"deploy.version_file":          "removed, derived from project.layout (package.json or apps/server/package.json)",
}

// ProjectConfig mirrors the top-level sections of runbook.yml.
type ProjectConfig struct {
	Project ProjectSection `mapstructure:"project"`
	Deploy  DeployConfig   `mapstructure:"deploy"`

	// localSet/remoteSet record that the key exists in runbook.yml at all, so a
	// target section written as an empty map (local: {}) still selects that target.
	localSet  bool
	remoteSet bool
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

// StartConfig is what start cannot derive: the entry inside the layout's server
// directory, the port and the health path. The working directory comes from the
// layout kind (single: root, workspace: apps/server), never from config.
type StartConfig struct {
	Entry      string `mapstructure:"entry"`
	Port       int    `mapstructure:"port"`
	HealthPath string `mapstructure:"health_path"`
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
	Mode    string        `mapstructure:"mode"`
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
	if smoke.Mode == "" {
		smoke.Mode = "production"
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
	Bump   string        `mapstructure:"bump"`   // patch | minor | major | none
	Run    Commands      `mapstructure:"run"`    // local preflight, both targets
	Local  *LocalConfig  `mapstructure:"local"`  // present = deploy on this machine
	Remote *RemoteConfig `mapstructure:"remote"` // present = deploy on the server

	// Target is derived from which section is declared: local or remote.
	Target string `mapstructure:"-"`
}

// LocalConfig is empty on purpose: a local deploy restarts exactly the process
// project.start describes, so declaring the section is the whole input.
type LocalConfig struct{}

// RemoteConfig describes the server directory that deploy overwrites. The server
// keeps no git clone: the whole working tree is rsynced, runtime data is excluded,
// and only what the service needs to run is left to commands.
type RemoteConfig struct {
	Host    string   `mapstructure:"host"`
	AppDir  string   `mapstructure:"app_dir"`  // absolute path on the server
	Service string   `mapstructure:"service"`  // systemd unit
	Exclude Commands `mapstructure:"exclude"`  // extra rsync excludes, on top of the fixed ones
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
	if s := c.Project.Start.Entry; s != "" {
		l.Entry = s
	}
	if p := c.Project.Start.Port; p != 0 {
		l.Port = p
	}
	if s := c.Project.Start.HealthPath; s != "" {
		l.HealthPath = s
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

// excludeRe allows rsync glob characters on top of safeValueRe.
var excludeRe = regexp.MustCompile(`^[A-Za-z0-9_@:/.+*?\[\]-]+$`)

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
	local, remote, err := deployTargets(path)
	if err != nil {
		return ProjectConfig{}, true, err
	}
	cfg.localSet, cfg.remoteSet = local, remote
	return cfg, true, nil
}

// deployTargets reports which target section runbook.yml declares. Decoding
// cannot tell "deploy.local: {}" from "no deploy.local", and the empty section is
// exactly how a local deploy says "this machine", so presence is read from the
// raw YAML.
func deployTargets(path string) (local, remote bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, false, err
	}
	var raw struct {
		Deploy map[string]any `yaml:"deploy"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return false, false, fmt.Errorf("parse %s: %w", ProjectFileName, err)
	}
	_, local = raw.Deploy["local"]
	_, remote = raw.Deploy["remote"]
	return local, remote, nil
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

// ValidateDeploy applies the deploy section's defaults and checks it. The target
// is the declared section — deploy.local or deploy.remote, never both — so there
// is no mode switch to keep in sync. Everything derivable (branch, port, health
// path, version file, install command) is derived; bump is one key.
func (c ProjectConfig) ValidateDeploy(layout project.Layout) (DeployConfig, error) {
	cfg := c.Deploy
	local := c.localSet || cfg.Local != nil
	remote := c.remoteSet || cfg.Remote != nil
	switch {
	case local && remote:
		return cfg, fmt.Errorf("deploy.local and deploy.remote are exclusive: declare only the target you deploy to")
	case !local && !remote:
		return cfg, fmt.Errorf("deploy has no target: declare deploy.local (this machine) or deploy.remote (server)")
	}
	cfg.Target = "remote"
	if local {
		cfg.Target = "local"
	}

	bump := strings.TrimSpace(cfg.Bump)
	switch bump {
	case "patch", "minor", "major", "none":
	default:
		return cfg, fmt.Errorf("deploy.bump must be patch, minor, major or none (got %q)", cfg.Bump)
	}
	cfg.Bump = bump

	run, err := normalizeCommands("deploy.run", cfg.Run)
	if err != nil {
		return cfg, err
	}
	cfg.Run = run
	if err := validateServiceEndpoint(layout); err != nil {
		return cfg, err
	}

	if cfg.Target == "local" {
		return cfg, nil
	}

	r := RemoteConfig{}
	if cfg.Remote != nil {
		r = *cfg.Remote
	}
	if r.Run, err = normalizeCommands("deploy.remote.run", r.Run); err != nil {
		return cfg, err
	}
	if r.Exclude, err = normalizeCommands("deploy.remote.exclude", r.Exclude); err != nil {
		return cfg, err
	}
	for i, pattern := range r.Exclude {
		if err := validateExclude(fmt.Sprintf("deploy.remote.exclude[%d]", i+1), pattern); err != nil {
			return cfg, err
		}
	}
	required := []struct{ name, value string }{
		{"deploy.remote.host", r.Host},
		{"deploy.remote.app_dir", r.AppDir},
		{"deploy.remote.service", r.Service},
	}
	for _, q := range required {
		if q.value == "" {
			return cfg, fmt.Errorf("%s is required when deploy.remote is declared", q.name)
		}
		if err := validateSafe(q.name, q.value); err != nil {
			return cfg, err
		}
	}
	cfg.Remote = &r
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

// validateExclude keeps an rsync exclude where it belongs: a relative pattern
// inside the project, never an absolute path and never a way out of the tree.
func validateExclude(name, value string) error {
	if filepath.IsAbs(value) {
		return fmt.Errorf("%s must be relative to the project root (got %q)", name, value)
	}
	clean := filepath.ToSlash(filepath.Clean(value))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("%s must stay inside the project root (got %q)", name, value)
	}
	if !excludeRe.MatchString(value) {
		return fmt.Errorf("%s contains unsupported characters: %q", name, value)
	}
	return nil
}

func validateSafe(name, value string) error {
	if !safeValueRe.MatchString(value) {
		return fmt.Errorf("%s contains unsafe characters: %q", name, value)
	}
	return nil
}
