package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"runbook/internal/project"
)

func TestInitTemplateIsValidLocalConfig(t *testing.T) {
	tpl, err := InitTemplate()
	if err != nil {
		t.Fatalf("InitTemplate: %v", err)
	}
	if strings.Contains(string(tpl), "version:") {
		t.Fatal("template should not contain a version field")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, ProjectFileName)
	if err := os.WriteFile(path, tpl, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "apps/server"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "apps/server/.env.production"), []byte("NODE_ENV=production\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadProject(dir)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	got, err := cfg.ValidateDeploy(dir, project.DefaultLayout())
	if err != nil {
		t.Fatalf("ValidateDeploy: %v", err)
	}
	if got.Mode != "local" || got.Level != "patch" {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	if got.Local.APIPort != 3300 || got.Local.HealthTimeout != 10*time.Second {
		t.Fatalf("unexpected local defaults: %+v", got.Local)
	}
	if got.BuildScript != "bun run build:prod" {
		t.Fatalf("unexpected build_script: %q", got.BuildScript)
	}
}

func TestLoadProjectCustomBuildScript(t *testing.T) {
	dir := t.TempDir()
	yml := `deploy:
  mode: local
  build_script: pnpm build && pnpm build:server
  local:
    env_file: apps/server/.env.production
`
	if err := os.WriteFile(filepath.Join(dir, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	env := filepath.Join(dir, "apps/server/.env.production")
	if err := os.MkdirAll(filepath.Dir(env), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(env, []byte("NODE_ENV=production\n"), 0644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadProject(dir)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	got, err := loaded.ValidateDeploy(dir, project.DefaultLayout())
	if err != nil {
		t.Fatalf("ValidateDeploy: %v", err)
	}
	if got.BuildScript != "pnpm build && pnpm build:server" {
		t.Fatalf("unexpected build_script: %q", got.BuildScript)
	}
}

func TestLoadProjectMissingFile(t *testing.T) {
	_, err := LoadProject(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "runbook init") {
		t.Fatalf("want missing config hint, got %v", err)
	}
}

func TestValidateDeployMatrix(t *testing.T) {
	root := t.TempDir()
	env := filepath.Join(root, "apps/server/.env.production")
	if err := os.MkdirAll(filepath.Dir(env), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(env, []byte("NODE_ENV=production\n"), 0644); err != nil {
		t.Fatal(err)
	}
	validRemote := RemoteConfig{
		Host: "prod", AppDir: "/srv/app", Service: "app-api",
		HealthTimeout: 5 * time.Second,
	}
	tests := []struct {
		name    string
		cfg     ProjectConfig
		wantErr string
	}{
		{"local defaults", ProjectConfig{Deploy: DeployConfig{Mode: "local", Local: LocalConfig{EnvFile: "apps/server/.env.production"}}}, ""},
		{"bad mode", ProjectConfig{Deploy: DeployConfig{Mode: "staging"}}, "deploy.mode"},
		{"bad level", ProjectConfig{Deploy: DeployConfig{Mode: "local", Level: "preview"}}, "deploy.level"},
		{"local missing env", ProjectConfig{Deploy: DeployConfig{Mode: "local", Local: LocalConfig{EnvFile: "missing/.env.production"}}}, "deploy.local.env_file"},
		{"remote ok", ProjectConfig{Deploy: DeployConfig{Mode: "remote", Remote: validRemote}}, ""},
		{"remote missing app_dir", ProjectConfig{Deploy: DeployConfig{Mode: "remote", Remote: RemoteConfig{
			Host: "prod", Service: "app-api", HealthTimeout: 5 * time.Second,
		}}}, "deploy.remote.app_dir"},
		{"remote missing service", ProjectConfig{Deploy: DeployConfig{Mode: "remote", Remote: RemoteConfig{
			Host: "prod", AppDir: "/srv/app", HealthTimeout: 5 * time.Second,
		}}}, "deploy.remote.service"},
		{"remote unsafe host", ProjectConfig{Deploy: DeployConfig{Mode: "remote", Remote: RemoteConfig{
			Host: "prod; rm -rf /", AppDir: "/srv/app", Service: "app-api",
		}}}, "unsafe characters"},
		{"remote unsafe branch", ProjectConfig{Deploy: DeployConfig{Mode: "remote", Remote: RemoteConfig{
			Host: "prod", AppDir: "/srv/app", Service: "app-api", Branch: "main; rm -rf /",
		}}}, "unsafe characters"},
		{"remote health path", ProjectConfig{Deploy: DeployConfig{Mode: "remote", Remote: RemoteConfig{
			Host: "prod", AppDir: "/srv/app", Service: "app-api", HealthPath: "health",
		}}}, "must start with"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.cfg.ValidateDeploy(root, project.DefaultLayout())
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateDeploy error = %v", err)
				}
				if got.Mode == "remote" {
					if got.Remote.HealthTimeout == 30*time.Second && tt.cfg.Deploy.Remote.HealthTimeout == 0 {
						t.Fatal("remote health timeout default was not applied")
					}
					if got.Remote.BunRegistry == "" {
						t.Fatal("remote bun_registry default was not applied")
					}
					if got.Remote.InstallArgs != "--frozen-lockfile" {
						t.Fatalf("install_args default = %q", got.Remote.InstallArgs)
					}
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestProjectLayoutOverrides(t *testing.T) {
	dir := t.TempDir()
	yml := `project:
  layout: single
  dev:
    script: serve
  start:
    dir: .
    entry: app/server.tsx
    port: 3210
    health_path: api/health
    pid_file: tmp/server.pid
    log_file: tmp/server.log
    env_file: .env.production
`
	if err := os.WriteFile(filepath.Join(dir, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadProject(dir)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	l := cfg.Layout()
	if l.Kind != project.LayoutSingle {
		t.Fatalf("kind = %q", l.Kind)
	}
	if l.DevScript != "serve" || l.Entry != "app/server.tsx" || l.Port != 3210 {
		t.Fatalf("unexpected layout: %+v", l)
	}
	if l.HealthPath != "/api/health" {
		t.Fatalf("health path = %q", l.HealthPath)
	}
	if l.PidFile != "tmp/server.pid" || l.LogFile != "tmp/server.log" || l.EnvFile != ".env.production" {
		t.Fatalf("runtime paths not overridden: %+v", l)
	}
}

func TestValidateDeploySingleLayout(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"name":"x","version":"0.1.0"}`), 0644); err != nil {
		t.Fatal(err)
	}
	yml := `project:
  layout: single
  start:
    port: 3210
    health_path: /api/health
deploy:
  mode: remote
  remote:
    host: aly1
    app_dir: /srv/app
    service: app
    db_file: /var/lib/app/app.sqlite3
    migrate_script: bun db/migrate.ts
`
	if err := os.WriteFile(filepath.Join(root, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadProject(root)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	layout := cfg.Layout()
	got, err := cfg.ValidateDeploy(root, layout)
	if err != nil {
		t.Fatalf("ValidateDeploy: %v", err)
	}
	if got.VersionFile != project.PackageJSON {
		t.Fatalf("version_file = %q", got.VersionFile)
	}
	if got.Bump == nil || !*got.Bump {
		t.Fatal("bump should default to true")
	}
	if got.Remote.Branch != "" {
		t.Fatalf("branch must default to the local branch at runtime: %q", got.Remote.Branch)
	}
	if got.Remote.InstallArgs != "--frozen-lockfile" {
		t.Fatalf("install_args = %q", got.Remote.InstallArgs)
	}
	if got.Remote.APIPort != 3210 || got.Remote.HealthPath != "/api/health" {
		t.Fatalf("layout defaults not inherited: %+v", got.Remote)
	}
}

func TestDeprecatedDeployKeys(t *testing.T) {
	root := t.TempDir()
	yml := `deploy:
  mode: remote
  target: api
  remote:
    host: aly1
    app_dir: /srv/app
    service: app
    src: .
    rsync_delete: true
`
	if err := os.WriteFile(filepath.Join(root, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadProject(root)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	got := cfg.DeprecatedDeployKeys()
	want := []string{"deploy.target", "deploy.remote.src", "deploy.remote.rsync_delete"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("deprecated keys = %v, want %v", got, want)
	}
}

func TestValidateDeployLocalWithoutEnvFile(t *testing.T) {
	root := t.TempDir()
	cfg := ProjectConfig{Project: ProjectSection{Layout: project.LayoutSingle},
		Deploy: DeployConfig{Mode: "local"}}
	got, err := cfg.ValidateDeploy(root, cfg.Layout())
	if err != nil {
		t.Fatalf("single layout must not require an env file: %v", err)
	}
	if got.Local.EnvFile != "" {
		t.Fatalf("env_file = %q, want empty", got.Local.EnvFile)
	}
}

func TestValidateCheckDefaults(t *testing.T) {
	var c ProjectConfig
	got, err := c.ValidateCheck()
	if err != nil {
		t.Fatalf("ValidateCheck: %v", err)
	}
	if got.Smoke == nil || !*got.Smoke {
		t.Error("smoke should default to true")
	}
	if got.Env != "production" || got.Port != 0 || got.Timeout != 20*time.Second {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	if len(got.Steps) != 0 {
		t.Fatalf("steps should default to empty, got %v", got.Steps)
	}
}

func TestValidateCheckTrimsStepsAndKeepsOverrides(t *testing.T) {
	off := false
	c := ProjectConfig{Project: ProjectSection{Check: CheckConfig{
		Steps:   []string{"  bunx tsc --noEmit  ", "", "   ", "bun run css:build"},
		Smoke:   &off,
		Env:     "development",
		Port:    3210,
		Timeout: 5 * time.Second,
	}}}
	got, err := c.ValidateCheck()
	if err != nil {
		t.Fatalf("ValidateCheck: %v", err)
	}
	if len(got.Steps) != 2 || got.Steps[0] != "bunx tsc --noEmit" || got.Steps[1] != "bun run css:build" {
		t.Fatalf("steps not trimmed: %v", got.Steps)
	}
	if *got.Smoke || got.Env != "development" || got.Port != 3210 || got.Timeout != 5*time.Second {
		t.Fatalf("overrides lost: %+v", got)
	}
}

func TestValidateCheckRejectsOutOfRange(t *testing.T) {
	c := ProjectConfig{Project: ProjectSection{Check: CheckConfig{Port: 70000}}}
	if _, err := c.ValidateCheck(); err == nil {
		t.Error("port above 65535 should fail")
	}
	c = ProjectConfig{Project: ProjectSection{Check: CheckConfig{Timeout: -time.Second}}}
	if _, err := c.ValidateCheck(); err == nil {
		t.Error("negative timeout should fail")
	}
}
