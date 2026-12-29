package config

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"runbook/internal/project"

	"github.com/spf13/viper"
)

//go:embed assets/runbook.yml.tpl
var projectAssets embed.FS

// ProjectFileName is the project-level configuration shared by subcommands.
const ProjectFileName = project.ProjectFile

// DeprecatedDeployKeys are fields from the rsync push model. deploy refuses to
// run while they are present, so an old runbook.yml fails loudly instead of
// silently ignoring settings that no longer have any effect.
var DeprecatedDeployKeys = []string{
	"deploy.target",
	"deploy.web_dist",
	"deploy.remote.src",
	"deploy.remote.excludes",
	"deploy.remote.rsync_delete",
	"deploy.remote.web_dir",
}

// InitTemplate returns the embedded runbook.yml template used by `runbook init`.
func InitTemplate() ([]byte, error) {
	return projectAssets.ReadFile("assets/runbook.yml.tpl")
}

// ProjectConfig mirrors the top-level sections of runbook.yml. Unknown top-level
// sections are ignored so future commands can add their own without breaking
// older files.
type ProjectConfig struct {
	Project ProjectSection `mapstructure:"project"`
	Deploy  DeployConfig   `mapstructure:"deploy"`

	// deprecated lists deploy keys found in runbook.yml that the git-pull model
	// no longer understands; only deploy rejects them.
	deprecated []string
}

// DeprecatedDeployKeys returns the legacy deploy keys present in runbook.yml.
func (c ProjectConfig) DeprecatedDeployKeys() []string {
	return c.deprecated
}

// ProjectSection declares the layout used by dev/start/down/logs/deploy. Every
// field is optional: missing values fall back to the defaults of the layout kind.
type ProjectSection struct {
	Layout string      `mapstructure:"layout"`
	Dev    DevConfig   `mapstructure:"dev"`
	Start  StartConfig `mapstructure:"start"`
	Check  CheckConfig `mapstructure:"check"`
}

type DevConfig struct {
	Script string `mapstructure:"script"`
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
	Steps   []string      `mapstructure:"steps"`
	Smoke   *bool         `mapstructure:"smoke"`
	Env     string        `mapstructure:"env"`
	Port    int           `mapstructure:"port"`
	Timeout time.Duration `mapstructure:"timeout"`
}

// ValidateCheck applies defaults to project.check and returns a config that is
// safe to execute. steps run through the platform shell, so empty entries are
// dropped rather than executed as no-ops.
func (c ProjectConfig) ValidateCheck() (CheckConfig, error) {
	cfg := c.Project.Check
	steps := make([]string, 0, len(cfg.Steps))
	for _, s := range cfg.Steps {
		if s = strings.TrimSpace(s); s != "" {
			steps = append(steps, s)
		}
	}
	cfg.Steps = steps
	if cfg.Smoke == nil {
		enabled := true
		cfg.Smoke = &enabled
	}
	if cfg.Env == "" {
		cfg.Env = "production"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 20 * time.Second
	}
	if cfg.Port < 0 || cfg.Port > 65535 {
		return cfg, fmt.Errorf("project.check.port must be between 0 (auto) and 65535")
	}
	if cfg.Timeout < 0 {
		return cfg, fmt.Errorf("project.check.timeout must be positive")
	}
	return cfg, nil
}

// DeployConfig mirrors the deploy section. Local restarts the service on this
// machine; remote updates an existing git clone on the server with a pull.
type DeployConfig struct {
	Mode        string       `mapstructure:"mode"`
	Level       string       `mapstructure:"level"`
	Bump        *bool        `mapstructure:"bump"`
	BuildScript string       `mapstructure:"build_script"`
	VersionFile string       `mapstructure:"version_file"`
	Local       LocalConfig  `mapstructure:"local"`
	Remote      RemoteConfig `mapstructure:"remote"`
}

type LocalConfig struct {
	APIPort       int           `mapstructure:"api_port"`
	HealthPath    string        `mapstructure:"health_path"`
	HealthTimeout time.Duration `mapstructure:"health_timeout"`
	EnvFile       string        `mapstructure:"env_file"`
}

// RemoteConfig describes the server-side git clone that deploy updates. No
// files are uploaded: app_dir is expected to already be a clone of this repo.
type RemoteConfig struct {
	Host          string        `mapstructure:"host"`
	AppDir        string        `mapstructure:"app_dir"`
	Branch        string        `mapstructure:"branch"` // empty = local current branch
	Service       string        `mapstructure:"service"`
	PublicURL     string        `mapstructure:"public_url"`
	APIPort       int           `mapstructure:"api_port"`
	HealthPath    string        `mapstructure:"health_path"`
	HealthTimeout time.Duration `mapstructure:"health_timeout"`
	BunRegistry   string        `mapstructure:"bun_registry"`
	// InstallArgs are appended to `bun install`; empty skips the install step.
	InstallArgs string `mapstructure:"install_args"`
	// BuildScript runs inside app_dir after the pull, before the restart.
	BuildScript string `mapstructure:"build_script"`
	DBFile      string `mapstructure:"db_file"`
	BackupDir   string `mapstructure:"backup_dir"`
	Migrate     string `mapstructure:"migrate_script"`
}

// Layout resolves the project layout with defaults applied.
func (c ProjectConfig) Layout() project.Layout {
	kind := strings.TrimSpace(c.Project.Layout)
	l := project.DefaultLayout()
	if kind == project.LayoutSingle {
		l = project.DefaultSingleLayout()
	}
	l.Kind = kind
	if s := c.Project.Dev.Script; s != "" {
		l.DevScript = s
	}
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
	path := filepath.Join(root, ProjectFileName)
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return project.Layout{}, false, nil
		}
		return project.Layout{}, false, fmt.Errorf("stat %s: %w", path, err)
	}
	cfg, err := LoadProject(root)
	if err != nil {
		return project.Layout{}, false, err
	}
	return cfg.Layout(), true, nil
}

// safeValueRe rejects whitespace, quotes, shell metacharacters and control
// characters from values interpolated into remote ssh commands.
var safeValueRe = regexp.MustCompile(`^[A-Za-z0-9_@:/.+-]+$`)

var legacyEnvVars = []string{
	"DEPLOY_HOST", "DEPLOY_APP_DIR", "DEPLOY_WEB_DIR", "DEPLOY_SERVICE",
	"DEPLOY_PUBLIC_URL", "BUN_REGISTRY", "API_PORT",
}

// LegacyEnv returns deployment environment variables still present in the
// process environment; deploy prints a one-time migration hint and ignores them.
func LegacyEnv() []string {
	var found []string
	for _, name := range legacyEnvVars {
		if _, ok := os.LookupEnv(name); ok {
			found = append(found, name)
		}
	}
	return found
}

// LoadProject reads <root>/runbook.yml with an isolated viper instance so it
// never merges into the embedded command strings.
func LoadProject(root string) (ProjectConfig, error) {
	path := filepath.Join(root, ProjectFileName)
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return ProjectConfig{}, fmt.Errorf("missing %s, run 'runbook init' to generate one", ProjectFileName)
		}
		return ProjectConfig{}, fmt.Errorf("stat %s: %w", path, err)
	}
	v := viper.New()
	v.SetConfigFile(path)
	v.SetConfigType("yaml")
	if err := v.ReadInConfig(); err != nil {
		return ProjectConfig{}, fmt.Errorf("read %s: %w", ProjectFileName, err)
	}
	var cfg ProjectConfig
	if err := v.Unmarshal(&cfg); err != nil {
		return ProjectConfig{}, fmt.Errorf("parse %s: %w", ProjectFileName, err)
	}
	for _, key := range DeprecatedDeployKeys {
		if v.IsSet(key) {
			cfg.deprecated = append(cfg.deprecated, key)
		}
	}
	return cfg, nil
}

// ValidateDeploy applies defaults (guided by the project layout) and checks the
// deploy section against the mode matrix. The returned DeployConfig is
// safe to execute.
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
		enabled := true
		cfg.Bump = &enabled
	}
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

	if cfg.Mode == "local" {
		l := cfg.Local
		if l.APIPort == 0 {
			l.APIPort = layout.Port
		}
		if l.HealthPath == "" {
			l.HealthPath = layout.HealthPath
		}
		if l.HealthTimeout == 0 {
			l.HealthTimeout = 10 * time.Second
		}
		if l.APIPort <= 0 || l.APIPort > 65535 {
			return cfg, fmt.Errorf("deploy.local.api_port must be between 1 and 65535")
		}
		if l.HealthTimeout < 0 {
			return cfg, fmt.Errorf("deploy.local.health_timeout must be positive")
		}
		if !strings.HasPrefix(l.HealthPath, "/") {
			return cfg, fmt.Errorf("deploy.local.health_path must start with '/'")
		}
		if err := validateSafe("deploy.local.health_path", l.HealthPath); err != nil {
			return cfg, err
		}
		envFile := l.EnvFile
		if envFile == "" {
			envFile = layout.EnvFile
		}
		if envFile != "" {
			if !filepath.IsAbs(envFile) {
				envFile = filepath.Join(root, envFile)
			}
			if _, err := os.Stat(envFile); err != nil {
				return cfg, fmt.Errorf("deploy.local.env_file %q: %w", envFile, err)
			}
		}
		l.EnvFile = envFile
		cfg.Local = l
		return cfg, nil
	}

	r := cfg.Remote
	if r.APIPort == 0 {
		r.APIPort = layout.Port
	}
	if r.HealthPath == "" {
		r.HealthPath = layout.HealthPath
	}
	if r.HealthTimeout == 0 {
		r.HealthTimeout = 30 * time.Second
	}
	if r.BunRegistry == "" {
		r.BunRegistry = "https://registry.npmmirror.com"
	}
	if r.InstallArgs == "" {
		r.InstallArgs = "--frozen-lockfile"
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
	for name, val := range map[string]string{
		"deploy.remote.public_url":   r.PublicURL,
		"deploy.remote.health_path":  r.HealthPath,
		"deploy.remote.bun_registry": r.BunRegistry,
		"deploy.remote.branch":       r.Branch,
	} {
		if val == "" {
			continue
		}
		if err := validateSafe(name, val); err != nil {
			return cfg, err
		}
	}
	if r.DBFile != "" {
		if err := validateSafe("deploy.remote.db_file", r.DBFile); err != nil {
			return cfg, err
		}
	}
	if r.BackupDir != "" {
		if err := validateSafe("deploy.remote.backup_dir", filepath.ToSlash(r.BackupDir)); err != nil {
			return cfg, err
		}
	}
	if !strings.HasPrefix(r.HealthPath, "/") {
		return cfg, fmt.Errorf("deploy.remote.health_path must start with '/'")
	}
	if r.APIPort <= 0 || r.APIPort > 65535 {
		return cfg, fmt.Errorf("deploy.remote.api_port must be between 1 and 65535")
	}
	if r.HealthTimeout < 0 {
		return cfg, fmt.Errorf("deploy.remote.health_timeout must be positive")
	}
	cfg.Remote = r
	return cfg, nil
}

func validateSafe(name, value string) error {
	if !safeValueRe.MatchString(value) {
		return fmt.Errorf("%s contains unsafe characters: %q", name, value)
	}
	return nil
}
