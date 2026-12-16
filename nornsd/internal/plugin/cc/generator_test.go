package cc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/Ghr07h/norns/nornsd/internal/root"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Ghr07h/norns/nornsd/internal/config"
	"github.com/Ghr07h/norns/nornsd/internal/version"
)

func TestPublishInjectsNornsRuntimeConfiguration(t *testing.T) {
	subject := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root.SubjectDataPath(subject), "staging"), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{NornsMaxConcurrentExplorations: 5, NornsExplorationTimeoutSeconds: 1500, NornsAllowHumanIntervention: true}
	path, _, _, err := Publish(subject, "runtime-1", cfg)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(path, "agents", "coordinator.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if !strings.Contains(text, "--concurrency 5") || !strings.Contains(text, "1500 秒") || !strings.Contains(text, "允许在遇到") {
		t.Fatalf("generated coordinator did not contain runtime config:\n%s", text)
	}
	if strings.Contains(text, "{{NORNS_RUNTIME_CONFIGURATION}}") {
		t.Fatal("template marker leaked into plugin")
	}
}

func TestPublishIncludesNornsPluginMetadata(t *testing.T) {
	subject := t.TempDir()
	path, _, _, err := Publish(subject, "runtime-metadata", nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(path, ".claude-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err = json.Unmarshal(data, &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.Name != "norns" {
		t.Fatalf("Plugin name = %q, want norns", metadata.Name)
	}
	if want := fmt.Sprintf("%d.0.0", version.CCPluginVersion); metadata.Version != want {
		t.Fatalf("Plugin version = %q, want %q; regenerate embedded assets", metadata.Version, want)
	}
	data, err = os.ReadFile(filepath.Join(path, "plugin.manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err = json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.GeneratorVersion != version.CCPluginVersion || manifest.ProtocolVersion != version.NornsProtocol {
		t.Fatalf("Plugin manifest does not match versions.json: %#v", manifest)
	}
}

func TestPublishedPluginUsesProgressCommands(t *testing.T) {
	path, _, _, err := Publish(t.TempDir(), "runtime-progress", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"skills/norns-loop/SKILL.md", "skills/norns-loop/references/protocol.md"} {
		data, err := os.ReadFile(filepath.Join(path, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		previous := -1
		for _, command := range []string{"todo-explorations", "running-explorations", "new-cognitions", "new-explorations", "quiet-explorations"} {
			position := strings.Index(text, command)
			if position <= previous {
				t.Fatalf("missing command or incorrect order in %s: %s", rel, command)
			}
			previous = position
		}
		for _, old := range []string{"norns exploration todo", "norns exploration running", "`exploration.todo`", "`exploration.running`"} {
			if strings.Contains(text, old) {
				t.Fatalf("retired command in %s: %s", rel, old)
			}
		}
	}
}

func TestPublishedUgrepGuard(t *testing.T) {
	subject := t.TempDir()
	pluginPath, _, _, err := Publish(subject, "runtime-ugrep-guard", nil)
	if err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(pluginPath, "hooks", "pretooluse_ugrep_guard.sh")
	if !supportsUgrepGuard(runtime.GOOS) {
		if _, statErr := os.Stat(hook); !os.IsNotExist(statErr) {
			t.Fatalf("ugrep guard must not be published on %s", runtime.GOOS)
		}
		return
	}
	if _, err = os.Stat(hook); err != nil {
		t.Fatalf("published ugrep guard: %v", err)
	}
	if _, err = os.Stat(filepath.Join(pluginPath, "hooks", "hooks.json")); err != nil {
		t.Fatalf("published hook registration: %v", err)
	}
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is required to exercise the Claude Code hook")
	}
	// Exercise the hook independently of the parent process locale. On macOS,
	// byte slices of UTF-8 text used to make awk fail its multibyte conversion.
	if runtime.GOOS == "darwin" {
		t.Setenv("LC_ALL", "en_US.UTF-8")
	} else {
		t.Setenv("LC_ALL", "C.UTF-8")
	}

	tests := []struct {
		name    string
		payload any
		deny    bool
	}{
		{
			name: "UTF-8 Python heredoc",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": "python3 - <<'PY'\ncheck = r'''(() => {\n  const thought = '思考中';\n  const planning = '正在思考规划中';\n})()'''\nPY"},
			},
		},
		{
			name: "UTF-8 bounded repeats",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": `grep -E '思考.{0,20}规划.{0,20}' input.txt`},
			},
			deny: true,
		},
		{
			name: "c-03 bounded repeats",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": `grep -oE '"[^"]{0,40}(init|password|setup|validate)[^"]{0,40}"' /tmp/initpage.js`},
			},
			deny: true,
		},
		{
			name: "alternation remains inside quoted pattern",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": `grep -E 'a.{0,12}(x|y).{0,11}b' input.txt | head`},
			},
			deny: true,
		},
		{
			name: "bare ugrep",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": `ugrep -E 'a.{0,12}b.{0,11}c' input.txt`},
			},
			deny: true,
		},
		{
			name: "backslash does not bypass a function",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": `\grep -E 'a.{0,12}b.{0,11}c' input.txt`},
			},
			deny: true,
		},
		{
			name: "unparseable command uses fallback",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": `grep -E 'a.{0,12}b.{0,11}c input.txt`},
			},
			deny: true,
		},
		{
			name: "one range",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": `grep -E 'a.{0,100}b' input.txt`},
			},
		},
		{
			name: "exact counts",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": `grep -E 'a.{20}b.{30}c' input.txt`},
			},
		},
		{
			name: "independent grep segments",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": `grep -E 'a.{0,40}' a.txt | grep -E 'b.{0,40}' b.txt`},
			},
		},
		{
			name: "explicit GNU grep",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": `/usr/bin/grep -E 'a.{0,100}b.{0,100}c' input.txt`},
			},
		},
		{
			name: "command bypasses shell function",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": `command grep -E 'a.{0,100}b.{0,100}c' input.txt`},
			},
		},
		{
			name: "other tool",
			payload: map[string]any{
				"tool_name":  "Grep",
				"tool_input": map[string]any{"pattern": `a.{0,100}b.{0,100}c`},
			},
		},
		{
			name: "non-string command",
			payload: map[string]any{
				"tool_name":  "Bash",
				"tool_input": map[string]any{"command": 42},
			},
		},
		{name: "malformed payload", payload: "not-an-object"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input, marshalErr := json.Marshal(test.payload)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			cmd := exec.Command(shell, hook)
			cmd.Stdin = bytes.NewReader(input)
			output, runErr := cmd.Output()
			if runErr != nil {
				t.Fatalf("run guard: %v", runErr)
			}
			if !test.deny {
				if len(output) != 0 {
					t.Fatalf("guard denied safe command: %s", output)
				}
				return
			}
			var response struct {
				HookSpecificOutput struct {
					HookEventName            string `json:"hookEventName"`
					PermissionDecision       string `json:"permissionDecision"`
					PermissionDecisionReason string `json:"permissionDecisionReason"`
				} `json:"hookSpecificOutput"`
			}
			if unmarshalErr := json.Unmarshal(output, &response); unmarshalErr != nil {
				t.Fatalf("decode deny response: %v; output=%s", unmarshalErr, output)
			}
			decision := response.HookSpecificOutput
			if decision.HookEventName != "PreToolUse" || decision.PermissionDecision != "deny" {
				t.Fatalf("unexpected deny response: %s", output)
			}
			if !strings.Contains(decision.PermissionDecisionReason, "/usr/bin/grep") {
				t.Fatalf("deny response lacks remediation: %s", output)
			}
		})
	}
}

func TestSupportsUgrepGuard(t *testing.T) {
	for _, test := range []struct {
		goos string
		want bool
	}{
		{"linux", true},
		{"darwin", true},
		{"windows", false},
		{"freebsd", false},
	} {
		if got := supportsUgrepGuard(test.goos); got != test.want {
			t.Errorf("supportsUgrepGuard(%q) = %t, want %t", test.goos, got, test.want)
		}
	}
}

func TestPublishGeneratesDomainAgents(t *testing.T) {
	subject := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root.SubjectDataPath(subject), "staging"), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		NornsMaxConcurrentExplorations: 3,
		Domain: &config.Domain{
			Name:                "code_review",
			DeciderDescription:  "选择代码审查方向：优先风险。",
			DeciderExtraInfo:    "## 领域决策知识\n\n检查安全边界。\n",
			ExplorerDescription: "执行代码审查并收集证据。",
			ExplorerExtraInfo:   "## 领域探索知识\n\n运行最小测试。\n",
		},
	}
	path, _, _, err := Publish(subject, "runtime-domain", cfg)
	if err != nil {
		t.Fatal(err)
	}

	checks := []struct {
		file, name, description, extra string
	}{
		{"decider-for-code_review.md", "decider-for-code_review", cfg.Domain.DeciderDescription, cfg.Domain.DeciderExtraInfo},
		{"explorer-for-code_review.md", "explorer-for-code_review", cfg.Domain.ExplorerDescription, cfg.Domain.ExplorerExtraInfo},
	}
	for _, check := range checks {
		b, readErr := os.ReadFile(filepath.Join(path, "agents", check.file))
		if readErr != nil {
			t.Fatal(readErr)
		}
		text := string(b)
		if !strings.Contains(text, "name: "+check.name+"\n") || !strings.Contains(text, "description: "+check.description+"\n") {
			t.Fatalf("generated %s has unexpected front matter:\n%s", check.file, text)
		}
		if !strings.HasSuffix(text, "\n"+check.extra) {
			t.Fatalf("generated %s does not end with domain info:\n%s", check.file, text)
		}
	}

	coordinatorBytes, err := os.ReadFile(filepath.Join(path, "agents", "coordinator.md"))
	if err != nil {
		t.Fatal(err)
	}
	coordinator := string(coordinatorBytes)
	for _, want := range []string{"norns:decider-for-code_review", "norns:explorer-for-code_review"} {
		if !strings.Contains(coordinator, want) {
			t.Fatalf("coordinator is missing %q:\n%s", want, coordinator)
		}
	}
	if strings.Contains(coordinator, "当前领域为 `code_review`") {
		t.Fatalf("domain selection leaked into runtime configuration:\n%s", coordinator)
	}
	frontNode, _, err := parseAgentMarkdown(coordinatorBytes, "coordinator.md")
	if err != nil {
		t.Fatal(err)
	}
	var front struct {
		Tools toolList `yaml:"tools"`
	}
	if err = frontNode.Decode(&front); err != nil {
		t.Fatal(err)
	}
	wantAgentTool := "Agent(norns:decider, norns:decider-for-code_review, norns:explorer, norns:explorer-for-code_review)"
	if !containsTool(front.Tools, wantAgentTool) {
		t.Fatalf("Coordinator tools = %#v, want %q", front.Tools, wantAgentTool)
	}

	manifestBytes, err := os.ReadFile(filepath.Join(path, "plugin.manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err = json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	for _, check := range checks {
		if manifest.Files["agents/"+check.file] == "" {
			t.Fatalf("manifest is missing %s", check.file)
		}
	}
}

func TestPublishPreservesCustomAgentsAndIncludesExtensionsInAllowlist(t *testing.T) {
	subject := t.TempDir()
	agents := t.TempDir()
	source := "---\nname: domain-reviewer\ndescription: domain reviewer\ntools:\n  - Read\n  - Bash\nmodel: sonnet\npermissionMode: plan\n---\nCustom Norns role instructions.\n"
	writeTestFile(t, filepath.Join(agents, "reviewer.md"), source)
	cfg := &config.Config{NornsEnable: true, NornsCustomAgentsDir: agents, Domain: &config.Domain{
		Name: "math", DeciderDescription: "Math decisions", ExplorerDescription: "Math exploration",
		DeciderExtraInfo: "Domain decision knowledge", ExplorerExtraInfo: "Domain exploration knowledge",
	}}
	path, _, _, err := Publish(subject, "runtime-custom-agents", cfg)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile(filepath.Join(path, "agents", "reviewer.md"))
	if err != nil || string(copied) != source {
		t.Fatalf("custom Agent was rewritten: %s %v", copied, err)
	}
	coordinator, err := os.ReadFile(filepath.Join(path, "agents", "coordinator.md"))
	if err != nil {
		t.Fatal(err)
	}
	frontNode, _, err := parseAgentMarkdown(coordinator, "coordinator.md")
	if err != nil {
		t.Fatal(err)
	}
	var front struct {
		Tools toolList `yaml:"tools"`
	}
	if err = frontNode.Decode(&front); err != nil {
		t.Fatal(err)
	}
	want := "Agent(norns:decider, norns:decider-for-math, norns:domain-reviewer, norns:explorer, norns:explorer-for-math)"
	if !containsTool(front.Tools, want) {
		t.Fatalf("Coordinator tools = %#v, want %q", front.Tools, want)
	}
}

func TestNornsPluginRejectsOrdinaryResources(t *testing.T) {
	for _, cfg := range []*config.Config{
		{CustomAgentsDir: t.TempDir()}, {CustomSkillsDir: t.TempDir()}, {CustomPluginDirs: []string{t.TempDir()}},
	} {
		if _, _, _, err := Publish(t.TempDir(), "runtime", cfg); err == nil {
			t.Fatal("ordinary resources accepted in Norns Plugin")
		}
	}
}

func TestCustomAgentCannotDuplicateBuiltinOrGeneratedRole(t *testing.T) {
	for _, name := range []string{"decider", "explorer", "coordinator", "decider-for-math"} {
		t.Run(name, func(t *testing.T) {
			agents := t.TempDir()
			writeTestFile(t, filepath.Join(agents, "different-filename.md"), "---\nname: "+name+"\ndescription: conflicting role\n---\n")
			cfg := &config.Config{NornsCustomAgentsDir: agents, Domain: &config.Domain{Name: "math", DeciderDescription: "decide", ExplorerDescription: "explore"}}
			if _, _, _, err := Publish(t.TempDir(), "runtime", cfg); err == nil {
				t.Fatal("duplicate Agent role accepted")
			}
		})
	}
}

func containsTool(tools toolList, want string) bool {
	for _, tool := range tools {
		if tool == want {
			return true
		}
	}
	return false
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
