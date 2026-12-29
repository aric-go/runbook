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

// DefaultExcludes keeps code syncs from overwriting remote secrets, runtime
// state and the SQLite database (which lives on the server, not in git).
var DefaultExcludes = []string{
	".git", "node_modules", ".run", "tmp",
	".env", ".env.production",
	"public",
	"*.sqlite3", "*.sqlite3-shm", "*.sqlite3-wal",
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
}

// ProjectSection declares the layout used by dev/start/down/logs/deploy. Every
// field is optional: missing values fall back to the defaults of the layout kind.
type ProjectSection struct {
	Layout string      `mapstructure:"layout"`
	Dev    DevConfig   `mapstructure:"dev"`
	Start  StartConfig `mapstructure:"start"`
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

type DeployConfig struct {
	Mode        string       `mapstructure:"mode"`
	Target      string       `mapstructure:"target"`
	Level       string       `mapstructure:"level"`
	Bump        *bool        `mapstructure:"bump"`
	BuildScript string       `mapstructure:"build_script"`
	VersionFile string       `mapstructure:"version_file"`
	WebDist     string       `mapstructure:"web_dist"`
	Local       LocalConfig  `mapstructure:"local"`
	Remote      RemoteConfig `mapstructure:"remote"`
}

type LocalConfig struct {
	APIPort       int           `mapstructure:"api_port"`
	HealthPath    string        `mapstructure:"health_path"`
	HealthTimeout time.Duration `mapstructure:"health_timeout"`
	EnvFile       string        `mapstructure:"env_file"`
}

type RemoteConfig struct {
	Host          string        `mapstructure:"host"`
	AppDir        string        `mapstructure:"app_dir"`
	WebDir        string        `mapstructure:"web_dir"`
	Service       string        `mapstructure:"service"`
	PublicURL     string        `mapstructure:"public_url"`
	APIPort       int           `mapstructure:"api_port"`
	HealthPath    string        `mapstructure:"health_path"`
	HealthTimeout time.Duration `mapstructure:"health_timeout"`
	BunRegistry   string        `mapstructure:"bun_registry"`
	RSyncDelete   bool          `mapstructure:"rsync_delete"`
	// Src is the local path synced to app_dir. Empty keeps the legacy Bun
	// workspace upload (package.json + bun.lock + apps/server); "." syncs the
	// whole project, which is what single-package projects use.
	Src       string   `mapstructure:"src"`
	Excludes  []string `mapstructure:"excludes"`
	DBFile    string   `mapstructure:"db_file"`
	BackupDir string   `mapstructure:"backup_dir"`
	Migrate   string   `mapstructure:"migrate_script"`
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
// characters from values interpolated into remote ssh/rsync commands.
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
	return cfg, nil
}

// ValidateDeploy applies defaults (guided by the project layout) and checks the
// deploy section against the mode x target matrix. The returned DeployConfig is
// safe to execute.
func (c ProjectConfig) ValidateDeploy(root string, layout project.Layout) (DeployConfig, error) {
	cfg := c.Deploy
	if cfg.Target == "" {
		cfg.Target = "all"
	}
	if cfg.Level == "" {
		cfg.Level = "patch"
	}
	if cfg.VersionFile == "" {
		cfg.VersionFile = project.WebPackageJSON
		if layout.Kind == project.LayoutSingle {
			cfg.VersionFile = project.PackageJSON
		}
	}
	if cfg.WebDist == "" {
		cfg.WebDist = "apps/web/dist"
		if layout.Kind == project.LayoutSingle {
			cfg.WebDist = "public"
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
	switch cfg.Target {
	case "all", "web", "api":
	default:
		return cfg, fmt.Errorf("deploy.target must be all, web, or api (got %q)", cfg.Target)
	}
	switch cfg.Level {
	case "patch", "minor", "major":
	default:
		return cfg, fmt.Errorf("deploy.level must be patch, minor, or major (got %q)", cfg.Level)
	}
	if err := validateSafe("deploy.version_file", filepath.ToSlash(cfg.VersionFile)); err != nil {
		return cfg, err
	}
	if err := validateSafe("deploy.web_dist", filepath.ToSlash(cfg.WebDist)); err != nil {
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
	if r.Src == "" && layout.Kind == project.LayoutSingle {
		r.Src = "."
	}
	if r.Src != "" && len(r.Excludes) == 0 {
		r.Excludes = append(r.Excludes, DefaultExcludes...)
	}

	wantWeb := cfg.Target == "web" || cfg.Target == "all"
	wantAPI := cfg.Target == "api" || cfg.Target == "all"
	required := []struct{ name, value string }{
		{"deploy.remote.host", r.Host},
	}
	if wantWeb {
		required = append(required, struct{ name, value string }{"deploy.remote.web_dir", r.WebDir})
	}
	if wantAPI {
		required = append(required,
			struct{ name, value string }{"deploy.remote.app_dir", r.AppDir},
			struct{ name, value string }{"deploy.remote.service", r.Service})
	}
	for _, q := range required {
		if q.value == "" {
			return cfg, fmt.Errorf("%s is required for mode: remote, target: %s", q.name, cfg.Target)
		}
		if err := validateSafe(q.name, q.value); err != nil {
			return cfg, err
		}
	}
	for name, val := range map[string]string{
		"deploy.remote.public_url":   r.PublicURL,
		"deploy.remote.health_path":  r.HealthPath,
		"deploy.remote.bun_registry": r.BunRegistry,
	} {
		if val == "" {
			continue
		}
		if err := validateSafe(name, val); err != nil {
			return cfg, err
		}
	}
	if r.Src != "" {
		if err := validateSafe("deploy.remote.src", filepath.ToSlash(r.Src)); err != nil {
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
