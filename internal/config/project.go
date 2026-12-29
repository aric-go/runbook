package config

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/viper"
)

//go:embed assets/runbook.yml.tpl
var projectAssets embed.FS

// ProjectFileName is the project-level configuration shared by subcommands.
const ProjectFileName = "runbook.yml"

// InitTemplate returns the embedded runbook.yml template used by `runbook init`.
func InitTemplate() ([]byte, error) {
	return projectAssets.ReadFile("assets/runbook.yml.tpl")
}

// ProjectConfig mirrors the top-level sections of runbook.yml. Unknown top-level
// sections are ignored so future commands can add their own without breaking
// older files.
type ProjectConfig struct {
	Deploy DeployConfig `mapstructure:"deploy"`
}

type DeployConfig struct {
	Mode        string       `mapstructure:"mode"`
	Target      string       `mapstructure:"target"`
	Level       string       `mapstructure:"level"`
	BuildScript string       `mapstructure:"build_script"`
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

// ValidateDeploy applies defaults and checks the deploy section against the
// mode x target matrix. The returned DeployConfig is safe to execute.
func (c ProjectConfig) ValidateDeploy(root string) (DeployConfig, error) {
	cfg := c.Deploy
	if cfg.Target == "" {
		cfg.Target = "all"
	}
	if cfg.Level == "" {
		cfg.Level = "patch"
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

	if cfg.Mode == "local" {
		l := cfg.Local
		if l.APIPort == 0 {
			l.APIPort = 3300
		}
		if l.HealthPath == "" {
			l.HealthPath = "/health"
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
		if l.EnvFile == "" {
			return cfg, fmt.Errorf("deploy.local.env_file is required")
		}
		if !filepath.IsAbs(l.EnvFile) {
			l.EnvFile = filepath.Join(root, l.EnvFile)
		}
		if _, err := os.Stat(l.EnvFile); err != nil {
			return cfg, fmt.Errorf("deploy.local.env_file %q: %w", l.EnvFile, err)
		}
		cfg.Local = l
		return cfg, nil
	}

	r := cfg.Remote
	if r.APIPort == 0 {
		r.APIPort = 3300
	}
	if r.HealthPath == "" {
		r.HealthPath = "/health"
	}
	if r.HealthTimeout == 0 {
		r.HealthTimeout = 30 * time.Second
	}
	if r.BunRegistry == "" {
		r.BunRegistry = "https://registry.npmmirror.com"
	}
	for name, val := range map[string]string{
		"deploy.remote.host":         r.Host,
		"deploy.remote.web_dir":      r.WebDir,
		"deploy.remote.app_dir":      r.AppDir,
		"deploy.remote.service":      r.Service,
		"deploy.remote.public_url":   r.PublicURL,
		"deploy.remote.health_path":  r.HealthPath,
		"deploy.remote.bun_registry": r.BunRegistry,
	} {
		if val == "" {
			if name == "deploy.remote.host" || name == "deploy.remote.web_dir" ||
				((cfg.Target == "all" || cfg.Target == "api") && (name == "deploy.remote.app_dir" || name == "deploy.remote.service")) {
				return cfg, fmt.Errorf("%s is required for mode: remote, target: %s", name, cfg.Target)
			}
			continue
		}
		if err := validateSafe(name, val); err != nil {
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
