# Decider 占位符取值

默认通用 Decider 的 `## 决策努力程度` 下放置 `{{NORNS_DECISION_EFFORT}}`，`## 高阶辅助顾问` 下放置 `{{NORNS_DECIDE_ADVISORS}}`。两者独立替换。以下正文与当前生成器一致，顾问启用示例使用本目录的 Advisor 模板。

## 决策努力程度：有限

`AGENT_NORNS_DECISION_EFFORT: limited`、缺省、空字符串或纯空白，对应以下注入正文：

```text
本次决策努力程度：`limited`（有限）。有限模式是为了在合理的并发和资源占用下，高效的持续推进任务完成。有限模式尽量避免创建低价值的探索方向，以便精准的把控任务的整体推进思路。

Decider 进行 `explore` 决策时，可以创建 `1` 至 `N` 个高价值探索，允许少于需求数量。
```

## 决策努力程度：满负荷

`AGENT_NORNS_DECISION_EFFORT: full` 对应以下注入正文：

```text
本次决策努力程度：`full`（满负荷）。满负荷模式是为了在一定时间内尽量广泛或深入的进行探索以推进任务尽快完成，但是可能造成并发压力和资源占用的增加。

Decider 进行 `explore` 决策时，必须创建并返回恰好 `N` 个明确、边界不重复且无互相前序依赖的探索。
```

仅名称为 `decider` / `decider-for-<非空领域>` 且含对应占位符的非 Main Agent 接入该注入，包括完整 custom 角色。无占位符时不自动追加，不修改 tools、model 或模型自身的 effort；没有明确模式时按 Skill 中的 limited 规则执行。Coordinator 和 Advisor 不接收生效模式。复用旧 Runtime Plugin 时不重新注入。

## 停用顾问

配置缺省、空列表 `[]` 或空字符串 `""` 均对应以下注入正文：

```text
本次执行不启用高阶辅助顾问机制。
```

此时不新增 Agent 工具或顾问 Hook。

## 启用一位顾问

```yaml
AGENT_NORNS_DECISION_ADVISORS:
  - file: "/absolute/path/to/strategy.md"
    model: "actual-advisor-model"
```

注入正文：

```text
顾问机制提供顾问角色提供决策建议，以提升最终决策质量，Decider 可以在复杂决策场景按需调用。

- 通过 Agent 工具调用顾问 SubAgent，仅传入你当前的决策概述，顾问会自行基于 Subject 状态给出建议，不同顾问角色的侧重点可能不同。
- 建议仅作为参考信息，非强制要求，Decider 是决策的唯一负责方。
- Decider 可在复杂决策场景（如历史状态较长、近期新增探索无派生认知产出或产出认知对当前任务价值不高、怀疑任务推进路线整体偏移等）按需调用。顾问机制非强制要求，也不需要全部顾问遍历调用。
- 顾问在建议过程中不会且不能创建 Exploration 或 Cognition，也不可以修改任务文件或协议状态。

可用顾问（调用签名：Agent(subagent_type=以下完整顾问名称, prompt=决策概述)）：

- `norns:advisor-strategy`：复核整体任务方向，比较当前成果与历史方向的推进价值，提出探索优先级建议。
```

## 启用多位顾问

```yaml
AGENT_NORNS_DECISION_ADVISORS:
  - file: "/absolute/path/to/strategy.md"
    model: "actual-advisor-model"
  - file: "/absolute/path/to/critic.md"
    # 使用 AGENT_LLM_MODEL。
```

注入正文：

```text
顾问机制提供顾问角色提供决策建议，以提升最终决策质量，Decider 可以在复杂决策场景按需调用。

- 通过 Agent 工具调用顾问 SubAgent，仅传入你当前的决策概述，顾问会自行基于 Subject 状态给出建议，不同顾问角色的侧重点可能不同。
- 建议仅作为参考信息，非强制要求，Decider 是决策的唯一负责方。
- Decider 可在复杂决策场景（如历史状态较长、近期新增探索无派生认知产出或产出认知对当前任务价值不高、怀疑任务推进路线整体偏移等）按需调用。顾问机制非强制要求，也不需要全部顾问遍历调用。
- 顾问在建议过程中不会且不能创建 Exploration 或 Cognition，也不可以修改任务文件或协议状态。

可用顾问（调用签名：Agent(subagent_type=以下完整顾问名称, prompt=决策概述)）：

- `norns:advisor-strategy`：复核整体任务方向，比较当前成果与历史方向的推进价值，提出探索优先级建议。
- `norns:advisor-critic`：审查决策概述的证据、隐含假设与反例，指出候选探索的缺口并提出修正建议。
```

角色按配置列表顺序列出；每项名称及描述取自定义文件的 YAML name / description，名称增加 `norns:` 前缀。实际数量和描述取决于配置，可以替换或增加其他顾问，因此启用正文不能穷举。

仅名称为 `decider` 或 `decider-for-<非空领域>`、且正文含占位符的 SubAgent 注入上述机制及 Agent 工具；至少一个 Decider 启用时才注册共享顾问 Hook。缺少占位符的自定义 Decider 不自动追加顾问指令或工具。`AGENT_NORNS_DECIDER_MODEL` 的模型覆盖独立生效，不属于该占位符的正文。复用旧 Runtime Plugin 时不重新注入。
