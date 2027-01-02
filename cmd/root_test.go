package cmd

import (
	"bytes"
	"strings"
	"testing"

	"runbook/internal/config"

	"github.com/spf13/viper"
)

func TestRootVersionOutput(t *testing.T) {
	if err := config.InitConfig(); err != nil {
		t.Fatalf("InitConfig: %v", err)
	}
	var buf bytes.Buffer
	root := newRootCmd()
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs([]string{"--version"})
	if err := root.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	// Compare against the compiled version instead of a literal, so a release
	// bump does not break the test.
	want := "runbook version " + version
	if strings.TrimSpace(buf.String()) != want {
		t.Errorf("version output = %q, want %q", buf.String(), want)
	}
}

func TestRootHelpShowsAliases(t *testing.T) {
	_ = config.InitConfig()
	var buf bytes.Buffer
	root := newRootCmd()
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"[alias: bp]", "[alias: d]", "[alias: dp]", "[alias: dw]", "[alias: i]", "[alias: l]", "[alias: up]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("help output should contain %q, got:\n%s", want, out)
		}
	}
}

func TestRootWelcomeOutput(t *testing.T) {
	_ = config.InitConfig()
	var buf bytes.Buffer
	root := newRootCmd()
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs([]string{})
	if err := root.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	welcome := viper.GetString("app.welcome")
	if !strings.Contains(buf.String(), welcome) {
		t.Errorf("root output should contain welcome %q, got: %q", welcome, buf.String())
	}
}
