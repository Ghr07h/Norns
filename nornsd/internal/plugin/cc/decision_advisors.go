package cc

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/Ghr07h/norns/nornsd/internal/config"
)

const advisorPlaceholder = "{{NORNS_DECIDE_ADVISORS}}"

var advisorNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]*$`)

func isRole(name, role string) bool {
	return name == role || strings.HasPrefix(name, role+"-for-") && len(name) > len(role+"-for-")
}

// This runs after domain/custom Agents are copied, and never edits source files.
func configureDecisionAgents(stage, mainFile string, c *config.Config) (map[string]bool, error) {
	if c == nil {
		c = &config.Config{}
	}
	effortInstructions, err := decisionEffortInstructions(c.NornsDecisionEffort)
	if err != nil {
		return nil, err
	}
	advisorIDs := map[string]bool{}
	agentsDir := filepath.Join(stage, "agents")
	entries, err := os.ReadDir(agentsDir)
	if err != nil {
		return nil, err
	}
	existing := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".md" {
			continue
		}
		b, e := os.ReadFile(filepath.Join(agentsDir, entry.Name()))
		if e != nil {
			return nil, e
		}
		name, e := parseAgentName(b, entry.Name())
		if e != nil {
			return nil, e
		}
		existing[name] = true
	}
	var catalog strings.Builder
	catalog.WriteString("顾问机制提供顾问角色提供决策建议，以提升最终决策质量，Decider 可以在复杂决策场景按需调用。\n\n- 通过 Agent 工具调用顾问 SubAgent，仅传入你当前的决策概述，顾问会自行基于 Subject 状态给出建议，不同顾问角色的侧重点可能不同。\n- 建议仅作为参考信息，非强制要求，Decider 是决策的唯一负责方。\n- Decider 可在复杂决策场景（如历史状态较长、近期新增探索无派生认知产出或产出认知对当前任务价值不高、怀疑任务推进路线整体偏移等）按需调用。顾问机制非强制要求，也不需要全部顾问遍历调用。\n- 顾问在建议过程中不会且不能创建 Exploration 或 Cognition，也不可以修改任务文件或协议状态。\n\n可用顾问（调用签名：Agent(subagent_type=以下完整顾问名称, prompt=决策概述)）：\n\n")
	var policy strings.Builder
	for i, advisor := range c.NornsDecisionAdvisors {
		info, e := os.Lstat(advisor.File)
		if e != nil {
			return nil, fmt.Errorf("read advisor: %w", e)
		}
		if !filepath.IsAbs(advisor.File) || !info.Mode().IsRegular() || filepath.Ext(advisor.File) != ".md" {
			return nil, fmt.Errorf("advisor must be an absolute regular .md file, not a symlink")
		}
		data, e := os.ReadFile(advisor.File)
		if e != nil {
			return nil, e
		}
		front, body, e := parseAgentMarkdown(data, advisor.File)
		if e != nil {
			return nil, e
		}
		nameNode, desc := frontField(front, "name"), frontField(front, "description")
		if nameNode == nil || nameNode.Tag != "!!str" || !advisorNamePattern.MatchString(nameNode.Value) {
			return nil, fmt.Errorf("invalid advisor name")
		}
		name := nameNode.Value
		if existing[name] || isRole(name, "decider") || isRole(name, "explorer") || isRole(name, "coordinator") {
			return nil, fmt.Errorf("advisor name %q conflicts with an existing or core role", name)
		}
		if desc == nil || desc.Tag != "!!str" || strings.TrimSpace(desc.Value) == "" {
			return nil, fmt.Errorf("advisor %s requires a description", name)
		}
		model := advisor.Model
		if model == "" {
			model = c.LLMModel
		}
		if model == "" {
			return nil, fmt.Errorf("advisor %s requires AGENT_LLM_MODEL or model", name)
		}
		// Resolve YAML merges before removing capabilities; deleting only direct
		// fields could leave skills/hooks inherited through a << alias.
		var effective map[string]any
		if e = front.Decode(&effective); e != nil {
			return nil, e
		}
		effective["model"], effective["tools"] = model, "Read, Bash"
		for _, key := range []string{"skills", "mcpServers", "hooks", "permissionMode", "memory", "isolation"} {
			delete(effective, key)
		}
		if e = front.Encode(effective); e != nil {
			return nil, e
		}

		boundary := "\n## Norns 顾问边界\n\n只提供建议，回复形式与内容不限。仅使用 Read 和 Bash 查看信息；Bash 每次仅能运行一条白名单内的 Norns 只读查询，或文件与目录查看命令 `pwd`、`ls`、`cat`、`head`、`tail`、`wc`。额外允许 Redteam 资产只读查询 `norns redteam asset list` 和 `norns redteam asset coverage-rate`（可加 `--full`），不允许 `add`、`cover`。可以通过 `norns view status` / `norns view trace` 生成并读取 `.norns/view/` 下的 View 文件。不得创建 Exploration/Cognition、修改协议状态或业务文件，也不得通过其他工具、未允许的扩展命令、shell 组合或脚本绕过此边界。自行查询需要的上下文。\n"
		rendered, e := renderAgentMarkdown(front, body+boundary)
		if e != nil {
			return nil, e
		}
		filename := fmt.Sprintf("decision-advisor-%d.md", i+1)
		if _, e = os.Lstat(filepath.Join(agentsDir, filename)); !os.IsNotExist(e) {
			return nil, fmt.Errorf("advisor output filename conflict: %s", filename)
		}
		if e = os.WriteFile(filepath.Join(agentsDir, filename), []byte(rendered), 0600); e != nil {
			return nil, e
		}
		existing[name] = true
		advisorIDs["norns:"+name] = true
		fmt.Fprintf(&catalog, "- `norns:%s`：%s\n", name, desc.Value)
		fmt.Fprintln(&policy, name)
	}
	enabled := false
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() == mainFile || filepath.Ext(entry.Name()) != ".md" {
			continue
		}
		path := filepath.Join(agentsDir, entry.Name())
		data, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		name, e := parseAgentName(data, path)
		if e != nil {
			return nil, e
		}
		if !isRole(name, "decider") {
			continue
		}
		front, body, e := parseAgentMarkdown(data, path)
		if e != nil {
			return nil, e
		}
		changed := false
		if c.NornsDeciderModel != "" {
			setFrontString(front, "model", c.NornsDeciderModel)
			changed = true
		}
		if strings.Contains(body, decisionEffortPlaceholder) {
			body = strings.ReplaceAll(body, decisionEffortPlaceholder, effortInstructions)
			changed = true
		}
		if strings.Contains(body, advisorPlaceholder) {
			injection := "本次执行不启用高阶辅助顾问机制。"
			if len(advisorIDs) > 0 {
				injection = catalog.String()
				enabled = true
				var fields struct {
					Tools toolList `yaml:"tools"`
				}
				if e = front.Decode(&fields); e != nil {
					return nil, e
				}
				var kept []string
				for _, tool := range fields.Tools {
					if tool != "Agent" && !strings.HasPrefix(tool, "Agent(") {
						kept = append(kept, tool)
					}
				}
				kept = append(kept, "Agent")
				setFrontString(front, "tools", strings.Join(kept, ", "))
			}
			body = strings.ReplaceAll(body, advisorPlaceholder, injection)
			changed = true
		}
		if changed {
			rendered, e := renderAgentMarkdown(front, body)
			if e != nil {
				return nil, e
			}
			if e = os.WriteFile(path, []byte(rendered), 0600); e != nil {
				return nil, e
			}
		}
	}
	hooksDir := filepath.Join(stage, "hooks")
	if !enabled {
		for _, name := range []string{"pretooluse_decision_advisors.sh", "decision_advisors.awk"} {
			if err = os.Remove(filepath.Join(hooksDir, name)); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
		return advisorIDs, nil
	}
	// A shell guard is mandatory when enabled; never publish unguarded advisors.
	if !supportsUgrepGuard(runtime.GOOS) {
		return nil, fmt.Errorf("decision advisors require a supported sh/awk platform (linux or darwin)")
	}
	if err = os.WriteFile(filepath.Join(hooksDir, "decision_advisors.policy"), []byte(policy.String()), 0600); err != nil {
		return nil, err
	}
	hookPath := filepath.Join(hooksDir, "hooks.json")
	data, err := os.ReadFile(hookPath)
	if err != nil {
		return nil, err
	}
	var hooks struct {
		Description string                       `json:"description"`
		Hooks       map[string][]json.RawMessage `json:"hooks"`
	}
	if err = json.Unmarshal(data, &hooks); err != nil {
		return nil, err
	}
	guard := json.RawMessage(`{"matcher":"Agent|Bash","hooks":[{"type":"command","command":"sh \"${CLAUDE_PLUGIN_ROOT}/hooks/pretooluse_decision_advisors.sh\"","timeout":5}]}`)
	hooks.Hooks["PreToolUse"] = append(hooks.Hooks["PreToolUse"], guard)
	data, err = json.MarshalIndent(hooks, "", "  ")
	if err != nil {
		return nil, err
	}
	return advisorIDs, os.WriteFile(hookPath, append(data, '\n'), 0600)
}
