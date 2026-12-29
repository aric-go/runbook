package version

import "testing"

func TestNext(t *testing.T) {
	tests := []struct {
		name    string
		current string
		level   string
		preid   string
		want    string
	}{
		{"default patch", "0.0.0", "", "", "0.0.1"},
		{"stable patch", "1.2.3", "", "", "1.2.4"},
		{"explicit patch", "1.2.3", "patch", "", "1.2.4"},
		{"minor", "1.2.3", "minor", "", "1.3.0"},
		{"major", "1.2.3", "major", "", "2.0.0"},
		{"preid from stable", "1.2.3", "", "beta", "1.2.4-beta.0"},
		{"minor with preid", "1.2.3", "minor", "beta", "1.3.0-beta.0"},
		{"major with preid", "1.2.3", "major", "rc", "2.0.0-rc.0"},
		{"same preid increments number", "1.2.4-beta.0", "", "beta", "1.2.4-beta.1"},
		{"different preid resets number", "1.2.4-beta.1", "", "rc", "1.2.4-rc.0"},
		{"explicit patch on prerelease", "1.2.4-beta.1", "patch", "beta", "1.2.5-beta.0"},
		{"exit prerelease", "1.2.4-beta.1", "", "", "1.2.4"},
		{"minor exits prerelease", "1.2.4-beta.1", "minor", "", "1.3.0"},
		{"preid without number", "1.2.4-beta", "", "beta", "1.2.4-beta.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cur, err := Parse(tt.current)
			if err != nil {
				t.Fatalf("Parse(%q) = %v", tt.current, err)
			}
			next, err := Next(cur, tt.level, tt.preid)
			if err != nil {
				t.Fatalf("Next(%q, %q, %q) = %v", tt.current, tt.level, tt.preid, err)
			}
			if got := next.String(); got != tt.want {
				t.Errorf("Next(%q, %q, %q) = %q, want %q", tt.current, tt.level, tt.preid, got, tt.want)
			}
		})
	}
}

func TestNextInvalid(t *testing.T) {
	cur, _ := Parse("1.2.3")
	for _, tt := range []struct {
		level string
		preid string
	}{
		{"preview", ""},
		{"", "beta rc"},
		{"", "beta+1"},
	} {
		if _, err := Next(cur, tt.level, tt.preid); err == nil {
			t.Errorf("Next(%q, %q) expected error, got nil", tt.level, tt.preid)
		}
	}
}

func TestParseInvalid(t *testing.T) {
	for _, s := range []string{"", "1.2", "1.2.3.4", "1.2.3+build", "1.2.x", "v1.2.3", "1.2.3-beta.foo"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) expected error, got nil", s)
		}
	}
}

func TestReplaceVersion(t *testing.T) {
	content := "{\n  \"name\": \"@starter/web\",\n  \"version\": \"0.0.0\",\n  \"versionAlias\": \"1.0.0\"\n}\n"
	got, err := ReplaceVersion(content, "0.0.1-beta.0")
	if err != nil {
		t.Fatalf("ReplaceVersion: %v", err)
	}
	want := "{\n  \"name\": \"@starter/web\",\n  \"version\": \"0.0.1-beta.0\",\n  \"versionAlias\": \"1.0.0\"\n}\n"
	if got != want {
		t.Errorf("ReplaceVersion() =\n%q\nwant\n%q", got, want)
	}
	if _, err := ReplaceVersion("{\n  \"version\": \"invalid\"\n}", "0.0.1"); err == nil {
		t.Error("ReplaceVersion with invalid version expected error, got nil")
	}
	if _, err := ReplaceVersion("{}", "0.0.1"); err == nil {
		t.Error("ReplaceVersion without version field expected error, got nil")
	}
}

func TestPackageJSONTopLevelVersion(t *testing.T) {
	content := "{\r\n" +
		"  \"scripts\": { \"version\": \"9.9.9\" },\r\n" +
		"  \"dependencies\": { \"pkg\": { \"version\": \"3.2.1\" } },\r\n" +
		"  \"description\": \"text with \\\"version\\\": \\\"8.8.8\\\"\",\r\n" +
		"  \"name\": \"@starter/web\",\r\n" +
		"  \"version\": \"1.2.3\",\r\n" +
		"  \"license\": \"MIT\"\r\n" +
		"}"
	cur, err := Current(content)
	if err != nil {
		t.Fatalf("Current: %v", err)
	}
	if got := cur.String(); got != "1.2.3" {
		t.Errorf("Current() = %q, want %q", got, "1.2.3")
	}
	want := "{\r\n" +
		"  \"scripts\": { \"version\": \"9.9.9\" },\r\n" +
		"  \"dependencies\": { \"pkg\": { \"version\": \"3.2.1\" } },\r\n" +
		"  \"description\": \"text with \\\"version\\\": \\\"8.8.8\\\"\",\r\n" +
		"  \"name\": \"@starter/web\",\r\n" +
		"  \"version\": \"1.2.4-beta.0\",\r\n" +
		"  \"license\": \"MIT\"\r\n" +
		"}"
	got, err := ReplaceVersion(content, "1.2.4-beta.0")
	if err != nil {
		t.Fatalf("ReplaceVersion: %v", err)
	}
	if got != want {
		t.Errorf("ReplaceVersion() =\n%q\nwant\n%q", got, want)
	}
}

func TestPackageJSONInvalid(t *testing.T) {
	for _, tt := range []struct {
		name    string
		content string
	}{
		{"null version", `{"version": null}`},
		{"nested only", `{"dependencies": {"pkg": {"version": "1.0.0"}}}`},
		{"invalid json", `{"version": `},
		{"not object", `["1.0.0"]`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Current(tt.content); err == nil {
				t.Error("Current expected error, got nil")
			}
			if _, err := ReplaceVersion(tt.content, "1.0.0"); err == nil {
				t.Error("ReplaceVersion expected error, got nil")
			}
		})
	}
}

func TestEnsureVersionInsertsAfterName(t *testing.T) {
	in := "{\n  \"name\": \"demo\",\n  \"scripts\": {\n    \"dev\": \"bun --hot app.tsx\"\n  }\n}\n"
	out, cur, err := EnsureVersion(in, "0.0.0")
	if err != nil {
		t.Fatalf("EnsureVersion: %v", err)
	}
	want := "{\n  \"name\": \"demo\",\n  \"version\": \"0.0.0\",\n  \"scripts\": {\n    \"dev\": \"bun --hot app.tsx\"\n  }\n}\n"
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
	if cur.String() != "0.0.0" {
		t.Fatalf("cur = %s", cur)
	}
}

func TestEnsureVersionNoopWhenPresent(t *testing.T) {
	in := `{"name":"demo","version":"1.2.3"}`
	out, cur, err := EnsureVersion(in, "0.0.0")
	if err != nil {
		t.Fatalf("EnsureVersion: %v", err)
	}
	if out != in || cur.String() != "1.2.3" {
		t.Fatalf("content changed: %q (%s)", out, cur)
	}
}

func TestEnsureVersionEmptyObject(t *testing.T) {
	out, cur, err := EnsureVersion("{}", "0.0.0")
	if err != nil {
		t.Fatalf("EnsureVersion: %v", err)
	}
	if out != `{"version": "0.0.0"}` || cur.String() != "0.0.0" {
		t.Fatalf("got %q (%s)", out, cur)
	}
}
