package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompactWindowConfigurationAndPublishedSettings(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
		want  string
	}{
		{name: "omitted", want: "190000"},
		{name: "empty", field: `AGENT_LLM_COMPACT_WINDOW: ""`, want: "190000"},
		{name: "whitespace", field: `AGENT_LLM_COMPACT_WINDOW: "  "`, want: "190000"},
		{name: "custom", field: `AGENT_LLM_COMPACT_WINDOW: "500000"`, want: "500000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "nornsd.yaml")
			mustWrite(t, path, "AGENT_LLM_URL: x\nAGENT_LLM_KEY: y\nAGENT_LLM_MODEL: z\nAGENT_EXEC: [/bin/sh]\n"+tc.field+"\n")
			cfg, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.LLMCompactWindow != tc.want {
				t.Fatalf("compact window = %q, want %q", cfg.LLMCompactWindow, tc.want)
			}
			settingsPath, _, err := Publish("cc", dir, "runtime", &cfg)
			if err != nil {
				t.Fatal(err)
			}
			contents, err := os.ReadFile(settingsPath)
			if err != nil {
				t.Fatal(err)
			}
			var settings struct {
				Env map[string]any `json:"env"`
			}
			if err := json.Unmarshal(contents, &settings); err != nil {
				t.Fatal(err)
			}
			if got := settings.Env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"]; got != tc.want {
				t.Fatalf("published compact window = %#v, want %q", got, tc.want)
			}
			persisted, err := LoadPartial(filepath.Join(filepath.Dir(filepath.Dir(settingsPath)), "nornsd.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if persisted.LLMCompactWindow != tc.want {
				t.Fatalf("persisted compact window = %q, want %q", persisted.LLMCompactWindow, tc.want)
			}
		})
	}
}

func TestCompactWindowOverrides(t *testing.T) {
	template := Config{LLMURL: "x", LLMKey: "y", LLMModel: "z", LLMCompactWindow: "500000", AgentExec: []string{"/bin/sh"}}
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{raw: `{}`, want: "500000"},
		{raw: `{"AGENT_LLM_COMPACT_WINDOW":"300000"}`, want: "300000"},
		{raw: `{"AGENT_LLM_COMPACT_WINDOW":""}`, want: "190000"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			cfg, err := Effective(template, json.RawMessage(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.LLMCompactWindow != tc.want {
				t.Fatalf("compact window = %q, want %q", cfg.LLMCompactWindow, tc.want)
			}
		})
	}
	// File overlays must also distinguish an omitted value from an explicit reset.
	path := filepath.Join(t.TempDir(), "override.yaml")
	mustWrite(t, path, "AGENT_LLM_COMPACT_WINDOW: \"\"\n")
	override, err := LoadPartial(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Normalize(Merge(template, override))
	if err != nil || cfg.LLMCompactWindow != "190000" {
		t.Fatalf("empty file override did not restore default: %#v, %v", cfg, err)
	}
}

func TestCompactWindowRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{"0", "-1", "1.5", "invalid", "9999999999999999999999999999999"} {
		t.Run(value, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "nornsd.yaml")
			mustWrite(t, path, "AGENT_LLM_URL: x\nAGENT_LLM_KEY: y\nAGENT_LLM_MODEL: z\nAGENT_EXEC: [/bin/sh]\nAGENT_LLM_COMPACT_WINDOW: \""+value+"\"\n")
			if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "AGENT_LLM_COMPACT_WINDOW") {
				t.Fatalf("invalid file value accepted: %v", err)
			}
			raw, err := json.Marshal(map[string]string{"AGENT_LLM_COMPACT_WINDOW": value})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParseOverride(raw); err == nil || !strings.Contains(err.Error(), "AGENT_LLM_COMPACT_WINDOW") {
				t.Fatalf("invalid Runtime override accepted: %v", err)
			}
		})
	}
}
