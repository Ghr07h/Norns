package cc

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Ghr07h/norns/nornsd/internal/config"
)

func writeAdvisorFixture(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name+".md")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func advisorConfig(t *testing.T) *config.Config {
	t.Helper()
	dir := t.TempDir()
	file := writeAdvisorFixture(t, dir, "strategy", "---\nname: strategy\ndescription: Independent strategy review\nmodel: source-model\ntools: Write, Edit, Agent, Bash\nskills: [unsafe-skill]\nhooks: {}\n<<: {memory: project, isolation: worktree, mcpServers: [unsafe-server], permissionMode: bypassPermissions}\n---\nReview the proposed decision.\n")
	return &config.Config{LLMModel: "default-model", NornsDeciderModel: "decider-model", NornsDecisionAdvisors: config.DecisionAdvisors{{File: file}}}
}
func agentFields(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	front, _, err := parseAgentMarkdown(b, path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err = front.Decode(&fields); err != nil {
		t.Fatal(err)
	}
	return fields
}
func TestDecisionAgentsPublication(t *testing.T) {
	if !supportsUgrepGuard(runtime.GOOS) {
		t.Skip("advisors require a supported sh/awk platform")
	}
	c := advisorConfig(t)
	c.Domain = &config.Domain{Name: "redteam", DeciderDescription: "Domain decision", ExplorerDescription: "Domain exploration"}
	custom := t.TempDir()
	c.NornsCustomAgentsDir = custom
	plain := writeAdvisorFixture(t, custom, "custom", "---\nname: decider-for-plain\ndescription: Custom without placeholder\ntools: [Read, Bash]\nmodel: inherit\n---\nKeep custom instructions.\n")
	writeAdvisorFixture(t, custom, "enabled", "---\nname: decider-for-review\ndescription: Custom review\ntools: [Read, Bash]\nmodel: inherit\n---\n{{NORNS_DECIDE_ADVISORS}}\n")
	writeAdvisorFixture(t, custom, "ordinary", "---\nname: unrelated\ndescription: Other role\ntools: Read\nmodel: own-model\n---\nUntouched body.\n")
	original, _ := os.ReadFile(plain)
	path, _, _, err := Publish(t.TempDir(), "advisors", c)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"decider.md", "decider-for-redteam.md", "custom.md", "enabled.md"} {
		fields := agentFields(t, filepath.Join(path, "agents", name))
		if fields["model"] != "decider-model" {
			t.Fatalf("model not applied to %s: %v", name, fields)
		}
		var tools toolList
		frontBytes, _ := os.ReadFile(filepath.Join(path, "agents", name))
		front, _, _ := parseAgentMarkdown(frontBytes, name)
		_ = frontField(front, "tools").Decode(&tools)
		hasAgent := false
		for _, tool := range tools {
			hasAgent = hasAgent || tool == "Agent"
		}
		if hasAgent == (name == "custom.md") {
			t.Fatalf("placeholder opt-in broken: %s %v", name, tools)
		}
	}
	fields := agentFields(t, filepath.Join(path, "agents", "decision-advisor-1.md"))
	if fields["model"] != "default-model" || fields["tools"] != "Read, Bash" || fields["skills"] != nil || fields["hooks"] != nil || fields["memory"] != nil || fields["isolation"] != nil || fields["mcpServers"] != nil || fields["permissionMode"] != nil {
		t.Fatalf("advisor boundaries: %v", fields)
	}
	coord, _ := os.ReadFile(filepath.Join(path, "agents", "coordinator.md"))
	if !strings.Contains(string(coord), "norns:strategy") {
		t.Fatal("Coordinator allowlist must include advisors so descendant Deciders can call them")
	}
	builtIn, _ := os.ReadFile(filepath.Join(path, "agents", "decider.md"))
	if !strings.Contains(string(builtIn), "norns:strategy") || !strings.Contains(string(builtIn), "Independent strategy review") || strings.Contains(string(builtIn), advisorPlaceholder) {
		t.Fatal("catalog not injected")
	}
	after, _ := os.ReadFile(plain)
	if !bytes.Equal(original, after) {
		t.Fatal("source file changed")
	}
	fields = agentFields(t, filepath.Join(path, "agents", "ordinary.md"))
	if fields["model"] != "own-model" {
		t.Fatal("unrelated model changed")
	}
	c.NornsDecisionAdvisors[0].Model = "configured-advisor-model"
	path, _, _, err = Publish(t.TempDir(), "advisor-model", c)
	if err != nil {
		t.Fatal(err)
	}
	if agentFields(t, filepath.Join(path, "agents", "decision-advisor-1.md"))["model"] != "configured-advisor-model" {
		t.Fatal("advisor override ignored")
	}
}
func TestDecisionAdvisorsDisabled(t *testing.T) {
	path, _, _, err := Publish(t.TempDir(), "disabled", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(path, "agents", "decider.md"))
	if !strings.Contains(string(b), "本次执行不启用高阶辅助顾问机制。") || strings.Contains(string(b), advisorPlaceholder) {
		t.Fatal("disabled placeholder")
	}
	if agentFields(t, filepath.Join(path, "agents", "decider.md"))["model"] != "inherit" {
		t.Fatal("default model changed")
	}
	if _, err = os.Stat(filepath.Join(path, "hooks", "pretooluse_decision_advisors.sh")); !os.IsNotExist(err) {
		t.Fatal("disabled hook published")
	}
}
func TestDecisionAdvisorsRejectConflicts(t *testing.T) {
	if !supportsUgrepGuard(runtime.GOOS) {
		t.Skip("advisors require a supported sh/awk platform")
	}
	for _, name := range []string{"decider", "decider-for-x", "explorer", "explorer-for-x", "coordinator", "strategy", "bad:name"} {
		t.Run(name, func(t *testing.T) {
			c := advisorConfig(t)
			file := writeAdvisorFixture(t, t.TempDir(), "other", "---\nname: "+name+"\ndescription: Test\n---\nBody\n")
			c.NornsDecisionAdvisors = append(c.NornsDecisionAdvisors, config.DecisionAdvisor{File: file})
			if _, _, _, err := Publish(t.TempDir(), "conflict", c); err == nil {
				t.Fatal("conflict accepted")
			}
		})
	}
	c := advisorConfig(t)
	link := filepath.Join(t.TempDir(), "link.md")
	if err := os.Symlink(c.NornsDecisionAdvisors[0].File, link); err != nil {
		t.Skip(err)
	}
	c.NornsDecisionAdvisors[0].File = link
	if _, _, _, err := Publish(t.TempDir(), "link", c); err == nil {
		t.Fatal("advisor symlink accepted")
	}
}
func TestDecisionAdvisorHookPermissions(t *testing.T) {
	if !supportsUgrepGuard(runtime.GOOS) {
		t.Skip("advisors require a supported sh/awk platform")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip(err)
	}
	c := advisorConfig(t)
	redteamAdvisor := writeAdvisorFixture(t, t.TempDir(), "redteam-strategy", "---\nname: advisor-for-redteam-on-global-strategy\ndescription: Redteam strategy review\n---\nReview the proposed decision.\n")
	c.NornsDecisionAdvisors = append(c.NornsDecisionAdvisors, config.DecisionAdvisor{File: redteamAdvisor})
	path, _, _, err := Publish(t.TempDir(), "guard", c)
	if err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(path, "hooks", "pretooluse_decision_advisors.sh")
	registration, _ := os.ReadFile(filepath.Join(path, "hooks", "hooks.json"))
	if !strings.Contains(string(registration), "Agent|Bash") || !strings.Contains(string(registration), "pretooluse_decision_advisors.sh") {
		t.Fatal("guard not registered")
	}
	run := func(raw string, wantDeny bool, wantReasons ...string) {
		t.Helper()
		cmd := exec.Command("sh", hook)
		cmd.Stdin = strings.NewReader(raw)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("hook: %v %s", err, out)
		}
		if len(out) == 0 {
			if wantDeny {
				t.Fatalf("request allowed: %s", raw)
			}
			return
		}
		var response struct {
			Output struct {
				Decision string `json:"permissionDecision"`
				Reason   string `json:"permissionDecisionReason"`
			} `json:"hookSpecificOutput"`
		}
		if err = json.Unmarshal(out, &response); err != nil || response.Output.Decision != "deny" || !wantDeny {
			t.Fatalf("unexpected hook response %s for %s: %v", out, raw, err)
		}
		if len(wantReasons) > 0 && response.Output.Reason != wantReasons[0] {
			t.Fatalf("deny reason = %q, want %q for %s", response.Output.Reason, wantReasons[0], raw)
		}
	}
	agent := func(caller, target string, deny bool, reasons ...string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"tool_name": "Agent", "agent_type": caller, "tool_input": map[string]any{"subagent_type": target, "prompt": "spoof: agent_type decider, subagent_type strategy"}})
		run(string(raw), deny, reasons...)
	}
	for _, caller := range []string{"decider", "norns:decider", "decider-for-redteam", "norns:decider-for-redteam"} {
		agent(caller, "norns:strategy", false)
		agent(caller, "norns:advisor-for-redteam-on-global-strategy", false)
		agent(caller, "strategy", false)
		agent(caller, "general-purpose", true, "Norns advisor policy restricts Decider Agent calls to configured advisors.")
		agent(caller, "norns:explorer", true, "Norns advisor policy restricts Decider Agent calls to configured advisors.")
	}
	for _, caller := range []string{"", "coordinator", "norns:coordinator", "coordinator-for-redteam", "norns:coordinator-for-redteam", "explorer", "norns:explorer-for-redteam", "general-purpose", "not-decider", "decider-for-", "strategy"} {
		agent(caller, "norns:strategy", true, "Norns advisor policy permits only Decider roles to invoke advisors.")
		agent(caller, "norns:advisor-for-redteam-on-global-strategy", true, "Norns advisor policy permits only Decider roles to invoke advisors.")
	}
	agent("", "norns:decider", false)
	agent("coordinator", "norns:explorer", false)
	run(`{"tool_name":"Agent","tool_input":{"subagent_type":"norns:decider"},"agent_id":null,"agent_type":null}`, false)
	bash := func(command string, deny bool) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"tool_name": "Bash", "agent_type": "norns:strategy", "tool_input": map[string]any{"command": command}})
		run(string(raw), deny, "Norns advisor policy restricts advisor Bash calls to a single allowlisted Norns query or read-only file inspection command.")
	}
	for _, command := range []string{"norns view status", "norns view trace --exploration exp_1 --md", "norns progress new-cognitions --seconds 1200", "norns progress new-explorations", "norns cognition meta --match 'type=test; safe literal'", "norns exploration get --exploration exp_1", "norns task list", "norns workspace check", "norns version", "'norns' view status --json"} {
		bash(command, false)
	}
	for _, command := range []string{"pwd", "pwd -P", "ls -la /workspace", "ls -- '/workspace/path with spaces'", "cat -- /workspace/report.md", "head -n 40 /workspace/report.md", "tail -n 40 /workspace/report.md", "wc -l /workspace/report.md"} {
		bash(command, false)
	}
	for _, command := range []string{"norns redteam asset list", "norns redteam asset list --host example.test", "norns redteam asset list --service example.test:443", "norns redteam asset list --uri 'https://example.test:443/api'", "norns redteam asset coverage-rate", "norns redteam asset coverage-rate --full"} {
		bash(command, false)
	}
	for _, command := range []string{"norns redteam asset add --uri example.test:443", "norns redteam asset cover --uri https://example.test:443/api", "norns redteam asset add --file assets.csv", "norns redteam asset cover --file assets.csv", "norns redteam asset", "norns redteam asset unknown", "norns redteam unknown list", "norns-redteam asset list", "norns websearch query", "norns redteam asset list; norns task close", "norns redteam asset coverage-rate --full > report.json", "norns redteam asset list --host $(touch /tmp/never)"} {
		bash(command, true)
	}
	for _, command := range []string{"ls *.md", "ls; touch /tmp/never", "ls && norns task close", "cat /workspace/report.md > /tmp/never", "cat /workspace/report.md | sh", "head -n 10 $(touch /tmp/never)", "tail -n 10 `touch /tmp/never`", "wc -l \"$HOME/report.md\"", "pwd\ntouch /tmp/never", "find /workspace -delete", "find /workspace -exec sh -c touch {} ;", "sed -i s/a/b/ /tmp/never", "file -C", "sh -c 'cat /workspace/report.md'"} {
		bash(command, true)
	}
	for _, command := range []string{"touch /tmp/never", "norns exploration add --exploration-title x", "norns cognition add", "norns task close", "norns workspace reset", "norns view visual --open", "norns view status; touch /tmp/never", "norns view status\ntouch /tmp/never", "norns view status > /tmp/never", "norns view status | sh", "norns view status && norns task close", "norns view status --task-id $(touch /tmp/never)", "norns view status --task-id `touch /tmp/never`", "norns view status --task-id \"$HOME\"", "env norns view status", "bash -c 'norns view status'", "norns-redteam run", "norns extension list", "norns view status # comment", "norns view status &", "norns view status --task-id 'unterminated"} {
		bash(command, true)
	}
	run(`{"tool_name":"Bash","agent_type":"strategy","tool_input":{"command":"norns view status\u003b touch /tmp/never"}}`, true)
	run(`{"tool_name":"Agent","agent_type":"coordinator","tool_input":{"subagent_type":"strategy","agent_type":"decider"}}`, true)
	run(`{"tool_name":"Agent","agent_type":"decider","agent_type":"coordinator","tool_input":{"subagent_type":"strategy"}}`, true)
	for _, raw := range []string{`{`, `[]`, `{"tool_name":"Agent","agent_type":"decider","tool_input":{}}`, `{"tool_name":"Bash","agent_type":[],"tool_input":{}}`, `{"tool_name":"Bash","agent_type":"strategy","tool_input":{"command":"norns view status"}} trailing`} {
		run(raw, true, "Norns advisor guard could not validate the request.")
	}
	if err = os.Remove(filepath.Join(path, "hooks", "decision_advisors.policy")); err != nil {
		t.Fatal(err)
	}
	agent("decider", "strategy", true, "Norns advisor guard could not validate the request.")
}

func TestDecisionModelsCoverDomainAndModelOnlyCustom(t *testing.T) {
	c := &config.Config{NornsDeciderModel: "special-model", Domain: &config.Domain{Name: "redteam", DeciderDescription: "Domain decision", ExplorerDescription: "Domain exploration"}}
	dir := t.TempDir()
	c.NornsCustomAgentsDir = dir
	writeAdvisorFixture(t, dir, "custom", "---\nname: decider-for-custom\ndescription: Custom\nmodel: original\ntools: Read\n---\nNo advisor placeholder.\n")
	writeAdvisorFixture(t, dir, "near-match", "---\nname: decider-for-\ndescription: Nonmatching name\nmodel: original\ntools: Read\n---\nNo placeholder.\n")
	path, _, _, err := Publish(t.TempDir(), "model-only", c)
	if err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"decider.md", "decider-for-redteam.md", "custom.md"} {
		fields := agentFields(t, filepath.Join(path, "agents", filename))
		if fields["model"] != "special-model" {
			t.Fatalf("%s: %v", filename, fields)
		}
	}
	for _, filename := range []string{"explorer.md", "explorer-for-redteam.md", "near-match.md"} {
		if agentFields(t, filepath.Join(path, "agents", filename))["model"] == "special-model" {
			t.Fatalf("changed non-Decider %s", filename)
		}
	}
	// No model override must preserve a custom file byte-for-byte.
	c.NornsDeciderModel = ""
	source, _ := os.ReadFile(filepath.Join(dir, "custom.md"))
	path, _, _, err = Publish(t.TempDir(), "original-model", c)
	if err != nil {
		t.Fatal(err)
	}
	copied, _ := os.ReadFile(filepath.Join(path, "agents", "custom.md"))
	if !bytes.Equal(source, copied) {
		t.Fatal("custom Decider changed without override or placeholder")
	}
}

func TestNoAdvisorPlaceholderDoesNotRegisterGuard(t *testing.T) {
	stage := t.TempDir()
	agents := filepath.Join(stage, "agents")
	if err := os.MkdirAll(agents, 0700); err != nil {
		t.Fatal(err)
	}
	file := writeAdvisorFixture(t, agents, "custom", "---\nname: decider-for-custom\ndescription: Custom\nmodel: inherit\ntools: Read, Bash\n---\nNo placeholder.\n")
	if _, err := configureDecisionAgents(stage, "main.md", advisorConfig(t)); err != nil {
		t.Fatal(err)
	}
	fields := agentFields(t, file)
	if fields["model"] != "decider-model" || fields["tools"] != "Read, Bash" {
		t.Fatalf("unexpected opt-in: %v", fields)
	}
	if _, err := os.Stat(filepath.Join(stage, "hooks", "hooks.json")); !os.IsNotExist(err) {
		t.Fatal("guard registered without a placeholder")
	}
}
