package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDecisionAdvisorConfigurationLayers(t *testing.T) {
	base := resourceTestBase(t)
	base.NornsEnable = true
	base.NornsDecisionAdvisors = DecisionAdvisors{{File: filepath.Join(t.TempDir(), "advisor.md"), Model: "advisor-model"}}
	base.NornsDeciderModel = "decider-model"
	c, err := Effective(base, json.RawMessage(`{"AGENT_LLM_MODEL":"runtime-model"}`))
	if err != nil || c.NornsDeciderModel != "decider-model" {
		t.Fatalf("inherit: %+v %v", c, err)
	}
	c.NornsDecisionAdvisors[0].Model = "changed"
	if base.NornsDecisionAdvisors[0].Model != "advisor-model" {
		t.Fatal("Runtime mutated template list")
	}
	for _, empty := range []string{`[]`, `""`} {
		c, err = Effective(base, json.RawMessage(`{"AGENT_NORNS_DECIDER_MODEL":"","AGENT_NORNS_DECISION_ADVISORS":`+empty+`}`))
		if err != nil || len(c.NornsDecisionAdvisors) != 0 || c.NornsDeciderModel != "" {
			t.Fatalf("clear: %+v %v", c, err)
		}
	}
	// New resources participate in mode/reuse checks, including inherited values.
	reuse, _ := json.Marshal(map[string]string{"AGENT_REUSE_RUNTIME_DIR": t.TempDir()})
	for _, raw := range []string{`{"AGENT_NORNS_ENABLE":false}`, string(reuse)} {
		if _, err = Effective(base, json.RawMessage(raw)); err == nil {
			t.Fatalf("accepted conflict %s", raw)
		}
	}
}
func TestDecisionAdvisorStrictDecoding(t *testing.T) {
	for _, raw := range []string{`null`, `"directory"`, `{}`, `[null]`, `["file.md"]`, `[{"file":"relative.md"}]`, `[{"model":"x"}]`, `[{"file":"/tmp/a.md","model":null}]`, `[{"file":"/tmp/a.md","model":2}]`, `[{"file":"/tmp/a.md","extra":true}]`, `[{"file":"/tmp/a.md","file":"/tmp/b.md"}]`} {
		t.Run(raw, func(t *testing.T) {
			if _, err := ParseOverride(json.RawMessage(`{"AGENT_NORNS_DECISION_ADVISORS":` + raw + `}`)); err == nil {
				t.Fatal("invalid override accepted")
			}
			// JSON is also a YAML subset; the file loader must enforce the same rules.
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(`{"AGENT_NORNS_DECISION_ADVISORS":`+raw+`}`), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadPartial(path); err == nil {
				t.Fatal("invalid YAML layer accepted")
			}
		})
	}
	valid, _ := json.Marshal([]DecisionAdvisor{{File: filepath.Join(t.TempDir(), "advisor.md")}})
	validEmptyModel, _ := json.Marshal([]map[string]string{{"file": filepath.Join(t.TempDir(), "advisor.md"), "model": ""}})
	for _, raw := range []string{`[]`, `""`, string(valid), string(validEmptyModel)} {
		if _, err := ParseOverride(json.RawMessage(`{"AGENT_NORNS_DECISION_ADVISORS":` + raw + `}`)); err != nil {
			t.Fatalf("valid configuration %s: %v", raw, err)
		}
	}
}
