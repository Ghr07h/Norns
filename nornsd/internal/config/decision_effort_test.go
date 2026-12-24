package config

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecisionEffortConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, field, want string
	}{
		{"omitted", "", DecisionEffortLimited},
		{"empty", `AGENT_NORNS_DECISION_EFFORT: ""`, DecisionEffortLimited},
		{"whitespace", `AGENT_NORNS_DECISION_EFFORT: "  "`, DecisionEffortLimited},
		{"limited", `AGENT_NORNS_DECISION_EFFORT: limited`, DecisionEffortLimited},
		{"full", `AGENT_NORNS_DECISION_EFFORT: full`, DecisionEffortFull},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "norns.yaml")
			mustWrite(t, path, "AGENT_NORNS_ENABLE: true\nAGENT_LLM_URL: x\nAGENT_LLM_KEY: y\nAGENT_LLM_MODEL: z\nAGENT_EXEC: [/bin/sh]\n"+tc.field+"\n")
			c, err := Load(path)
			if err != nil || c.NornsDecisionEffort != tc.want {
				t.Fatalf("decision effort = %q, want %q: %v", c.NornsDecisionEffort, tc.want, err)
			}
		})
	}
}

func TestDecisionEffortRuntimeOverrides(t *testing.T) {
	base := resourceTestBase(t)
	base.NornsEnable = true
	base.NornsDecisionEffort = DecisionEffortFull
	for _, tc := range []struct{ raw, want string }{
		{`{}`, DecisionEffortFull},
		{`{"AGENT_NORNS_DECISION_EFFORT":"limited"}`, DecisionEffortLimited},
		{`{"AGENT_NORNS_DECISION_EFFORT":"full"}`, DecisionEffortFull},
		{`{"AGENT_NORNS_DECISION_EFFORT":""}`, DecisionEffortLimited},
		{`{"AGENT_NORNS_DECISION_EFFORT":"  "}`, DecisionEffortLimited},
	} {
		c, err := Effective(base, json.RawMessage(tc.raw))
		if err != nil || c.NornsDecisionEffort != tc.want {
			t.Fatalf("override %s: got %q, want %q: %v", tc.raw, c.NornsDecisionEffort, tc.want, err)
		}
		if base.NornsDecisionEffort != DecisionEffortFull {
			t.Fatal("override changed template")
		}
	}
	// A file merge must distinguish an explicit empty value from an omitted one.
	path := filepath.Join(t.TempDir(), "override.yaml")
	mustWrite(t, path, "AGENT_NORNS_DECISION_EFFORT: \"\"\n")
	override, err := LoadPartial(path)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := Normalize(Merge(base, override))
	if err != nil || merged.NornsDecisionEffort != DecisionEffortLimited {
		t.Fatalf("YAML reset: %q %v", merged.NornsDecisionEffort, err)
	}
}

func TestDecisionEffortRejectsInvalidConfiguration(t *testing.T) {
	for _, raw := range []string{`"high"`, `"FULL"`, `false`, `42`, `[]`, `null`} {
		if _, err := ParseOverride(json.RawMessage(`{"AGENT_NORNS_DECISION_EFFORT":` + raw + `}`)); err == nil {
			t.Fatalf("accepted override %s", raw)
		}
		path := filepath.Join(t.TempDir(), "norns.yaml")
		mustWrite(t, path, "AGENT_LLM_URL: x\nAGENT_LLM_KEY: y\nAGENT_LLM_MODEL: z\nAGENT_EXEC: [/bin/sh]\nAGENT_NORNS_DECISION_EFFORT: "+raw+"\n")
		if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "AGENT_NORNS_DECISION_EFFORT") {
			t.Fatalf("accepted YAML %s: %v", raw, err)
		}
	}
}

func TestDecisionEffortDoesNotRequirePluginResources(t *testing.T) {
	// Like concurrency and timeout settings, effort can stay in ordinary-mode
	// templates and does not override the contents of reused plugins.
	base := resourceTestBase(t)
	base.NornsDecisionEffort = DecisionEffortFull
	if _, err := Normalize(base); err != nil {
		t.Fatal(err)
	}
	base.NornsEnable = true
	base.ReuseRuntimeDir = t.TempDir()
	if _, err := Normalize(base); err != nil {
		t.Fatal(err)
	}
}
