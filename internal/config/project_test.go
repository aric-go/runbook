package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"runbook/internal/project"
)

func boolPtr(v bool) *bool { return &v }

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
	got, err := cfg.ValidateDeploy(project.DefaultLayout())
	if err != nil {
		t.Fatalf("ValidateDeploy: %v", err)
	}
	if got.Target != "local" || got.Bump != "patch" {
		t.Fatalf("unexpected template deploy: %+v", got)
	}
	if len(got.Run) != 0 {
		t.Fatalf("template deploy.run should be empty, got %v", got.Run)
	}
	if cmd, err := cfg.DevRun(); err != nil || cmd != "bun run dev" {
		t.Fatalf("DevRun = %q, %v", cmd, err)
	}
	check, err := cfg.ValidateCheck()
	if err != nil {
		t.Fatalf("ValidateCheck: %v", err)
	}
	if check.Smoke == nil || check.Smoke.Enabled == nil || !*check.Smoke.Enabled {
		t.Fatalf("template smoke should be enabled: %+v", check.Smoke)
	}
}

func TestLoadProjectRunAcceptsStringAndList(t *testing.T) {
	dir := t.TempDir()
	yml := `project:
  dev:
    run: bun run dev
  check:
    run:
      - bunx tsc --noEmit
      - bun run css:build
    smoke:
      enabled: false
deploy:
  bump: none
  local: {}
  run: pnpm build && pnpm build:server
`
	if err := os.WriteFile(filepath.Join(dir, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadProject(dir)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if cmd, err := loaded.DevRun(); err != nil || cmd != "bun run dev" {
		t.Fatalf("DevRun = %q, %v", cmd, err)
	}
	check, err := loaded.ValidateCheck()
	if err != nil {
		t.Fatalf("ValidateCheck: %v", err)
	}
	if len(check.Run) != 2 || check.Run[1] != "bun run css:build" {
		t.Fatalf("check.run = %v", check.Run)
	}
	got, err := loaded.ValidateDeploy(project.DefaultSingleLayout())
	if err != nil {
		t.Fatalf("ValidateDeploy: %v", err)
	}
	if len(got.Run) != 1 || got.Run[0] != "pnpm build && pnpm build:server" {
		t.Fatalf("deploy.run = %v (a single string must stay one command)", got.Run)
	}
	if got.Bump != "none" || got.Target != "local" {
		t.Fatalf("bump should stay none and target local: %+v", got)
	}
}

func TestLoadProjectRejectsUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	yml := `project:
  dev:
    script: dev
`
	if err := os.WriteFile(filepath.Join(dir, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadProject(dir)
	if err == nil {
		t.Fatal("unknown key must fail")
	}
	if !strings.Contains(err.Error(), "unknown keys") || !strings.Contains(err.Error(), "project.dev.script") {
		t.Fatalf("error should name the unknown key, got %v", err)
	}
	if !strings.Contains(err.Error(), "renamed to project.dev.run") {
		t.Fatalf("error should point at the new name, got %v", err)
	}
}

func TestLoadProjectRejectsWrongValueShape(t *testing.T) {
	dir := t.TempDir()
	yml := `project:
  check:
    run:
      - 42
`
	if err := os.WriteFile(filepath.Join(dir, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProject(dir); err == nil {
		t.Fatal("a non-string command must fail instead of being coerced")
	}
}

func TestLoadProjectMissingFile(t *testing.T) {
	_, err := LoadProject(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "runbook init") {
		t.Fatalf("want missing config hint, got %v", err)
	}
	if _, ok, err := LoadProjectOptional(t.TempDir()); err != nil || ok {
		t.Fatalf("LoadProjectOptional on a missing file = ok %v, err %v", ok, err)
	}
}

func TestDevRunRules(t *testing.T) {
	var empty ProjectConfig
	if _, err := empty.DevRun(); err == nil || !strings.Contains(err.Error(), "project.dev.run") {
		t.Fatalf("missing dev.run should fail, got %v", err)
	}
	two := ProjectConfig{Project: ProjectSection{Dev: DevConfig{Run: Commands{"a", "b"}}}}
	if _, err := two.DevRun(); err == nil || !strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("two dev commands should fail, got %v", err)
	}
	list := ProjectConfig{Project: ProjectSection{Dev: DevConfig{Run: Commands{"bun run dev"}}}}
	if cmd, err := list.DevRun(); err != nil || cmd != "bun run dev" {
		t.Fatalf("DevRun = %q, %v", cmd, err)
	}
}

func TestValidateDeployMatrix(t *testing.T) {
	local := &LocalConfig{}
	remote := &RemoteConfig{Host: "prod", AppDir: "/srv/app", Service: "app-api"}
	tests := []struct {
		name    string
		cfg     ProjectConfig
		wantErr string
	}{
		{"local ok", ProjectConfig{Deploy: DeployConfig{Bump: "patch", Local: local}}, ""},
		{"local skips bump", ProjectConfig{Deploy: DeployConfig{Bump: "none", Local: local}}, ""},
		{"no target", ProjectConfig{Deploy: DeployConfig{Bump: "patch"}}, "has no target"},
		{"both targets", ProjectConfig{Deploy: DeployConfig{Bump: "patch", Local: local, Remote: remote}}, "exclusive"},
		{"missing bump", ProjectConfig{Deploy: DeployConfig{Local: local}}, "deploy.bump must be patch"},
		{"bad bump", ProjectConfig{Deploy: DeployConfig{Bump: "preview", Local: local}}, "deploy.bump"},
		{"empty command", ProjectConfig{Deploy: DeployConfig{Bump: "patch", Local: local, Run: Commands{"  "}}}, "deploy.run[1] is empty"},
		{"remote ok", ProjectConfig{Deploy: DeployConfig{Bump: "minor", Remote: remote}}, ""},
		{"remote missing app_dir", ProjectConfig{Deploy: DeployConfig{Bump: "patch", Remote: &RemoteConfig{
			Host: "prod", Service: "app-api",
		}}}, "deploy.remote.app_dir"},
		{"remote missing service", ProjectConfig{Deploy: DeployConfig{Bump: "patch", Remote: &RemoteConfig{
			Host: "prod", AppDir: "/srv/app",
		}}}, "deploy.remote.service"},
		{"remote unsafe host", ProjectConfig{Deploy: DeployConfig{Bump: "patch", Remote: &RemoteConfig{
			Host: "prod; rm -rf /", AppDir: "/srv/app", Service: "app-api",
		}}}, "unsafe characters"},
		{"remote unsafe app_dir", ProjectConfig{Deploy: DeployConfig{Bump: "patch", Remote: &RemoteConfig{
			Host: "prod", AppDir: "/srv/app; rm -rf /", Service: "app-api",
		}}}, "unsafe characters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.cfg.ValidateDeploy(project.DefaultLayout())
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateDeploy error = %v", err)
				}
				if got.Target == "remote" && got.Remote.Service != "app-api" {
					t.Fatalf("remote service lost: %+v", got.Remote)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

// The target is the declared section: an empty deploy.local selects a local
// deploy, and there is no mode key left to keep in sync.
func TestValidateDeployTargetFromSection(t *testing.T) {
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
  bump: none
  local: {}
`
	if err := os.WriteFile(filepath.Join(root, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadProject(root)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	got, err := cfg.ValidateDeploy(cfg.Layout())
	if err != nil {
		t.Fatalf("ValidateDeploy: %v", err)
	}
	if got.Target != "local" || got.Bump != "none" || got.Remote != nil {
		t.Fatalf("unexpected deploy config: %+v", got)
	}
}

func TestValidateDeployRejectsModeKey(t *testing.T) {
	root := t.TempDir()
	yml := `project:
  layout: single
  start:
    port: 3210
    health_path: /api/health
deploy:
  mode: local
  bump: patch
  local: {}
`
	if err := os.WriteFile(filepath.Join(root, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadProject(root)
	if err == nil || !strings.Contains(err.Error(), "deploy.mode") {
		t.Fatalf("deploy.mode must be rejected with a hint, got %v", err)
	}
}

func TestProjectLayoutOverrides(t *testing.T) {
	dir := t.TempDir()
	yml := `project:
  layout: single
  dev:
    run: bun run serve
  start:
    entry: app/server.tsx
    port: 3210
    health_path: api/health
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
	if l.Entry != "app/server.tsx" || l.Port != 3210 {
		t.Fatalf("unexpected layout: %+v", l)
	}
	if l.HealthPath != "/api/health" {
		t.Fatalf("health path = %q", l.HealthPath)
	}
	if l.PidFile != filepath.Join(project.RunDir, project.PIDName) || l.LogFile != filepath.Join(project.RunDir, project.LogName) {
		t.Fatalf("runtime files must stay fixed: %+v", l)
	}
	// The working directory is the layout kind, not a key: single means the root.
	if l.StartDir != "." {
		t.Fatalf("single layout must start in the project root, got %q", l.StartDir)
	}
	// env_file is gone: the dotenv file follows the mode (.env.<mode>), which is
	// what bun itself loads for NODE_ENV, so nothing is configured or validated.
	if _, err := os.Stat(filepath.Join(dir, ".env.production")); err == nil {
		t.Fatal("no env file should be required by layout")
	}
	if cmd, err := cfg.DevRun(); err != nil || cmd != "bun run serve" {
		t.Fatalf("DevRun = %q, %v", cmd, err)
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
  bump: patch
  remote:
    host: aly1
    app_dir: /srv/app
    service: app
    run: [bun db/migrate.ts]
`
	if err := os.WriteFile(filepath.Join(root, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadProject(root)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	layout := cfg.Layout()
	got, err := cfg.ValidateDeploy(layout)
	if err != nil {
		t.Fatalf("ValidateDeploy: %v", err)
	}
	if vf := layout.VersionFile(); vf != project.PackageJSON {
		t.Fatalf("single layout version file = %q", vf)
	}
	if got.Target != "remote" || got.Bump != "patch" {
		t.Fatalf("unexpected target/bump: %+v", got)
	}
	if layout.Port != 3210 || layout.HealthPath != "/api/health" {
		t.Fatalf("layout defaults lost: %+v", layout)
	}
	if len(got.Remote.Run) != 1 || got.Remote.Run[0] != "bun db/migrate.ts" {
		t.Fatalf("remote.run = %v", got.Remote.Run)
	}
}

func TestValidateDeployExcludeStaysInsideRoot(t *testing.T) {
	for _, bad := range []string{"/etc/passwd", "../outside", "app/../../x"} {
		c := ProjectConfig{Deploy: DeployConfig{Bump: "patch", Remote: &RemoteConfig{
			Host: "prod", AppDir: "/srv/app", Service: "svc", Exclude: Commands{bad},
		}}}
		if _, err := c.ValidateDeploy(project.DefaultLayout()); err == nil || !strings.Contains(err.Error(), "deploy.remote.exclude[1]") {
			t.Fatalf("%q must be rejected, got %v", bad, err)
		}
	}
	unsafe := ProjectConfig{Deploy: DeployConfig{Bump: "patch", Remote: &RemoteConfig{
		Host: "prod", AppDir: "/srv/app", Service: "svc", Exclude: Commands{"docs $(rm -rf /)"},
	}}}
	if _, err := unsafe.ValidateDeploy(project.DefaultLayout()); err == nil || !strings.Contains(err.Error(), "unsupported characters") {
		t.Fatalf("shell metacharacters must be rejected, got %v", err)
	}
	c := ProjectConfig{Deploy: DeployConfig{Bump: "patch", Remote: &RemoteConfig{
		Host: "prod", AppDir: "/srv/app", Service: "svc", Exclude: Commands{"docs/", "*.log"},
	}}}
	got, err := c.ValidateDeploy(project.DefaultLayout())
	if err != nil {
		t.Fatalf("ValidateDeploy: %v", err)
	}
	if len(got.Remote.Exclude) != 2 || got.Remote.Exclude[1] != "*.log" {
		t.Fatalf("exclude lost: %+v", got.Remote)
	}
}

// deploy.remote.copy is gone: the whole tree is rsynced.
func TestValidateDeployRejectsCopyKey(t *testing.T) {
	root := t.TempDir()
	yml := `project:
  layout: single
  start:
    port: 3210
    health_path: /api/health
deploy:
  bump: patch
  remote:
    host: aly1
    app_dir: /srv/app
    service: app
    copy: [app/assets/builds]
`
	if err := os.WriteFile(filepath.Join(root, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadProject(root)
	if err == nil || !strings.Contains(err.Error(), "deploy.remote.copy") {
		t.Fatalf("copy must be rejected, got %v", err)
	}
}

func TestValidateDeployRejectsVersionFile(t *testing.T) {
	root := t.TempDir()
	yml := `project:
  layout: single
  start:
    port: 3210
    health_path: /api/health
deploy:
  bump: patch
  local: {}
  version_file: package.json
`
	if err := os.WriteFile(filepath.Join(root, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadProject(root)
	if err == nil || !strings.Contains(err.Error(), "deploy.version_file") {
		t.Fatalf("version_file must be rejected as an unknown key, got %v", err)
	}
}

func TestValidateDeployLocalNeedsNoEnvFile(t *testing.T) {
	// Vite semantics: the mode picks .env.<mode> and bun loads it when present,
	// so a missing file is not a deploy-time error.
	for _, layout := range []project.Layout{project.DefaultLayout(), project.DefaultSingleLayout()} {
		c := ProjectConfig{Deploy: DeployConfig{Bump: "patch", Local: &LocalConfig{}}}
		if _, err := c.ValidateDeploy(layout); err != nil {
			t.Fatalf("%s layout: %v", layout.Kind, err)
		}
	}
}

func TestValidateCheckRequiresSection(t *testing.T) {
	var c ProjectConfig
	if _, err := c.ValidateCheck(); err == nil || !strings.Contains(err.Error(), "project.check is missing") {
		t.Fatalf("missing section should fail, got %v", err)
	}
	noSmoke := ProjectConfig{Project: ProjectSection{Check: &CheckConfig{}}}
	if _, err := noSmoke.ValidateCheck(); err == nil || !strings.Contains(err.Error(), "project.check.smoke must be set") {
		t.Fatalf("missing smoke should fail, got %v", err)
	}
	noEnabled := ProjectConfig{Project: ProjectSection{Check: &CheckConfig{Smoke: &SmokeConfig{}}}}
	if _, err := noEnabled.ValidateCheck(); err == nil || !strings.Contains(err.Error(), "smoke.enabled must be set") {
		t.Fatalf("missing smoke.enabled should fail, got %v", err)
	}
}

func TestValidateCheckDefaults(t *testing.T) {
	c := ProjectConfig{Project: ProjectSection{Check: &CheckConfig{Smoke: &SmokeConfig{Enabled: boolPtr(true)}}}}
	got, err := c.ValidateCheck()
	if err != nil {
		t.Fatalf("ValidateCheck: %v", err)
	}
	if got.Smoke.Mode != "production" || got.Smoke.Port != 0 || got.Smoke.Timeout != 20*time.Second {
		t.Fatalf("unexpected defaults: %+v", got.Smoke)
	}
	if len(got.Run) != 0 {
		t.Fatalf("run should default to empty, got %v", got.Run)
	}
}

func TestValidateCheckKeepsOverrides(t *testing.T) {
	c := ProjectConfig{Project: ProjectSection{Check: &CheckConfig{
		Run: Commands{"  bunx tsc --noEmit  ", "bun run css:build"},
		Smoke: &SmokeConfig{
			Enabled: boolPtr(false),
			Mode:    "development",
			Port:    3210,
			Timeout: 5 * time.Second,
		},
	}}}
	got, err := c.ValidateCheck()
	if err != nil {
		t.Fatalf("ValidateCheck: %v", err)
	}
	if len(got.Run) != 2 || got.Run[0] != "bunx tsc --noEmit" || got.Run[1] != "bun run css:build" {
		t.Fatalf("run not trimmed: %v", got.Run)
	}
	if *got.Smoke.Enabled || got.Smoke.Mode != "development" || got.Smoke.Port != 3210 || got.Smoke.Timeout != 5*time.Second {
		t.Fatalf("overrides lost: %+v", got.Smoke)
	}
}

func TestValidateCheckRejectsOutOfRange(t *testing.T) {
	c := ProjectConfig{Project: ProjectSection{Check: &CheckConfig{Smoke: &SmokeConfig{Enabled: boolPtr(true), Port: 70000}}}}
	if _, err := c.ValidateCheck(); err == nil {
		t.Error("port above 65535 should fail")
	}
	c = ProjectConfig{Project: ProjectSection{Check: &CheckConfig{Smoke: &SmokeConfig{Enabled: boolPtr(true), Timeout: -time.Second}}}}
	if _, err := c.ValidateCheck(); err == nil {
		t.Error("negative timeout should fail")
	}
	c = ProjectConfig{Project: ProjectSection{Check: &CheckConfig{Run: Commands{"ok", ""}, Smoke: &SmokeConfig{Enabled: boolPtr(true)}}}}
	if _, err := c.ValidateCheck(); err == nil || !strings.Contains(err.Error(), "project.check.run[2] is empty") {
		t.Errorf("empty command should fail, got %v", err)
	}
}

// project.start.dir is redundant: the layout kind already says where the server
// runs, so the key is rejected with a hint instead of silently overriding it.
func TestValidateStartRejectsDir(t *testing.T) {
	dir := t.TempDir()
	yml := `project:
  layout: single
  dev:
    run: bun run serve
  start:
    dir: apps/server
    entry: app/server.tsx
    port: 3210
    health_path: /health
`
	if err := os.WriteFile(filepath.Join(dir, ProjectFileName), []byte(yml), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadProject(dir)
	if err == nil || !strings.Contains(err.Error(), "project.start.dir") {
		t.Fatalf("expected project.start.dir to be rejected, got %v", err)
	}
}
