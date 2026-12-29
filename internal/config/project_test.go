package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	got, err := cfg.ValidateDeploy(dir)
	if err != nil {
		t.Fatalf("ValidateDeploy: %v", err)
	}
	if got.Mode != "local" || got.Target != "all" || got.Level != "patch" {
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
	got, err := loaded.ValidateDeploy(dir)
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
		Host: "prod", AppDir: "/srv/app", WebDir: "/var/www/app", Service: "app-api",
		HealthTimeout: 5 * time.Second,
	}
	tests := []struct {
		name    string
		cfg     ProjectConfig
		wantErr string
	}{
		{"local defaults", ProjectConfig{Deploy: DeployConfig{Mode: "local", Local: LocalConfig{EnvFile: "apps/server/.env.production"}}}, ""},
		{"bad mode", ProjectConfig{Deploy: DeployConfig{Mode: "staging"}}, "deploy.mode"},
		{"bad target", ProjectConfig{Deploy: DeployConfig{Mode: "local", Target: "both"}}, "deploy.target"},
		{"bad level", ProjectConfig{Deploy: DeployConfig{Mode: "local", Level: "preview"}}, "deploy.level"},
		{"local missing env", ProjectConfig{Deploy: DeployConfig{Mode: "local"}}, "deploy.local.env_file"},
		{"remote all ok", ProjectConfig{Deploy: DeployConfig{Mode: "remote", Target: "all", Remote: validRemote}}, ""},
		{"remote web only", ProjectConfig{Deploy: DeployConfig{Mode: "remote", Target: "web", Remote: RemoteConfig{
			Host: "prod", WebDir: "/var/www/app", HealthTimeout: 5 * time.Second,
		}}}, ""},
		{"remote api missing service", ProjectConfig{Deploy: DeployConfig{Mode: "remote", Target: "api", Remote: RemoteConfig{
			Host: "prod", WebDir: "/var/www/app", AppDir: "/srv/app", HealthTimeout: 5 * time.Second,
		}}}, "deploy.remote.service"},
		{"remote unsafe host", ProjectConfig{Deploy: DeployConfig{Mode: "remote", Target: "all", Remote: RemoteConfig{
			Host: "prod; rm -rf /", AppDir: "/srv/app", WebDir: "/var/www/app", Service: "app-api",
		}}}, "unsafe characters"},
		{"remote health path", ProjectConfig{Deploy: DeployConfig{Mode: "remote", Target: "all", Remote: RemoteConfig{
			Host: "prod", AppDir: "/srv/app", WebDir: "/var/www/app", Service: "app-api", HealthPath: "health",
		}}}, "must start with"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.cfg.ValidateDeploy(root)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateDeploy error = %v", err)
				}
				if got.Mode == "remote" && got.Remote.HealthTimeout == 30*time.Second && tt.cfg.Deploy.Remote.HealthTimeout == 0 {
					t.Fatal("remote health timeout default was not applied")
				}
				if got.Mode == "remote" && got.Remote.BunRegistry == "" {
					t.Fatal("remote bun_registry default was not applied")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}
