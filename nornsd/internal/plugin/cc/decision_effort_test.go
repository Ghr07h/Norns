package cc

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Ghr07h/norns/nornsd/internal/config"
)

func TestDecisionEffortPublication(t *testing.T) {
	for _, tc := range []struct{ name, value, want, rule string }{
		{"default", "", "limited", "可以创建 `1` 至 `N` 个高价值探索，允许少于需求数量。"},
		{"limited", "limited", "limited", "有限模式尽量避免创建低价值的探索方向"},
		{"full", "full", "full", "必须创建并返回恰好 `N` 个明确、边界不重复且无互相前序依赖的探索。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{NornsDecisionEffort: tc.value,
				Domain: &config.Domain{Name: "redteam", DeciderDescription: "Decision", ExplorerDescription: "Explore"}}
			path, _, _, err := Publish(t.TempDir(), "effort", cfg)
			if err != nil {
				t.Fatal(err)
			}
			for _, filename := range []string{"decider.md", "decider-for-redteam.md"} {
				data, err := os.ReadFile(filepath.Join(path, "agents", filename))
				if err != nil {
					t.Fatal(err)
				}
				text := string(data)
				for _, want := range []string{"本次决策努力程度：`" + tc.want + "`", tc.rule, "`complete`", "`wait`"} {
					if !strings.Contains(text, want) {
						t.Fatalf("%s missing %q", filename, want)
					}
				}
				if strings.Contains(text, decisionEffortPlaceholder) {
					t.Fatalf("unresolved effort placeholder in %s", filename)
				}
				fields := agentFields(t, filepath.Join(path, "agents", filename))
				if fields["effort"] != "max" || strings.Contains(fields["tools"].(string), "Agent") {
					t.Fatalf("decision effort changed model effort/tools: %v", fields)
				}
			}
			data, err := os.ReadFile(filepath.Join(path, "hooks", "hooks.json"))
			if err == nil && strings.Contains(string(data), "Agent|Bash") {
				t.Fatal("decision effort enabled advisor hook")
			}
		})
	}
	if _, _, _, err := Publish(t.TempDir(), "invalid", &config.Config{NornsDecisionEffort: "high"}); err == nil {
		t.Fatal("accepted invalid effort")
	}
}

func TestDecisionEffortCustomAgentOptIn(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"enabled":         "decider-for-custom",
		"near-match":      "decider-custom",
		"empty-domain":    "decider-for-",
		"custom-explorer": "explorer-for-custom",
	}
	for filename, name := range files {
		writeAdvisorFixture(t, dir, filename, "---\nname: "+name+"\ndescription: Custom\nmodel: own-model\neffort: high\ntools: Read\n---\n"+decisionEffortPlaceholder+"\n"+decisionEffortPlaceholder+"\n")
	}
	writeAdvisorFixture(t, dir, "plain", "---\nname: decider-for-plain\ndescription: Custom\ntools: Read\n---\nNo effort placeholder.\n")
	path, _, _, err := Publish(t.TempDir(), "custom-effort", &config.Config{NornsDecisionEffort: "full", NornsCustomAgentsDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"enabled", "near-match", "empty-domain", "custom-explorer", "plain"} {
		source, _ := os.ReadFile(filepath.Join(dir, filename+".md"))
		copied, err := os.ReadFile(filepath.Join(path, "agents", filename+".md"))
		if err != nil {
			t.Fatal(err)
		}
		if filename == "enabled" {
			if strings.Contains(string(copied), decisionEffortPlaceholder) || strings.Count(string(copied), "本次决策努力程度：`full`") != 2 {
				t.Fatal("matching custom Decider not injected")
			}
			fields := agentFields(t, filepath.Join(path, "agents", filename+".md"))
			if fields["model"] != "own-model" || fields["effort"] != "high" || fields["tools"] != "Read" {
				t.Fatalf("custom frontmatter changed: %v", fields)
			}
		} else if !bytes.Equal(source, copied) {
			t.Fatalf("opt-out or non-Decider changed: %s", filename)
		}
		if filename == "enabled" && !strings.Contains(string(source), decisionEffortPlaceholder) {
			t.Fatal("custom source changed")
		}
	}
}

func TestDecisionEffortDoesNotChangeCoordinatorOrAdvisor(t *testing.T) {
	if !supportsUgrepGuard(runtime.GOOS) {
		t.Skip("advisors require sh/awk")
	}
	cfg := advisorConfig(t)
	cfg.NornsDecisionEffort = "limited"
	limited, _, _, err := Publish(t.TempDir(), "limited", cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.NornsDecisionEffort = "full"
	full, _, _, err := Publish(t.TempDir(), "full", cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"coordinator.md", "explorer.md", "decision-advisor-1.md"} {
		before, err := os.ReadFile(filepath.Join(limited, "agents", filename))
		if err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(filepath.Join(full, "agents", filename))
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("decision effort changed %s: %v", filename, err)
		}
	}
}
