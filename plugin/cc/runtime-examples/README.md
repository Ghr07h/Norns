# Runtime 内容示例

本目录用于查看、复制和调整 Runtime 中可能变化的角色内容。Advisor 模板须通过 `AGENT_NORNS_DECISION_ADVISORS` 显式配置后才会加载；本目录不会被扫描为默认 Agent。

| 文件 | 用途 |
| --- | --- |
| [advisors/strategy.md](advisors/strategy.md) | 策略顾问模板，复核整体方向与投入优先级。 |
| [advisors/critic.md](advisors/critic.md) | 反驳顾问模板，审查假设、证据和候选探索。 |
| [placeholders/coordinator.md](placeholders/coordinator.md) | Coordinator 的 `{{NORNS_RUNTIME_CONFIGURATION}}` 参数化文本及实际取值示例。 |
| [placeholders/decider.md](placeholders/decider.md) | Decider 的 `{{NORNS_DECIDE_ADVISORS}}` 停用与启用示例。 |

顾问配置示例（合并到完整 nornsd 配置中，将路径与模型替换为实际值）：

```yaml
AGENT_NORNS_ENABLE: true
AGENT_NORNS_DECIDER_MODEL: "actual-decider-model"
AGENT_NORNS_DECISION_ADVISORS:
  - file: "/absolute/path/to/strategy.md"
    model: "actual-advisor-model"
  - file: "/absolute/path/to/critic.md"
    # model 缺省或为空时使用 AGENT_LLM_MODEL。
```

可以直接将 file 指向本目录内模板的绝对路径，也可以复制后修改。name 和 description 来自文件的 YAML frontmatter；名称必须唯一，不能与已加载角色冲突或使用 Coordinator/Decider/Explorer 的角色名称格式。顾问模型由配置项决定，源文件中的 model 不决定最终模型。

顾问仅使用 Read 和 Bash，自行查询 Status 等上下文；Bash 限单条内置 Norns 只读命令，允许生成 `.norns/view/` 缓存。Decider 咨询时仅传决策概述，顾问的回复形式不限。当前顾问机制支持 Linux/macOS。

这些文件是内容示例，修改占位符示例不会改变生成逻辑。默认角色模板位于 [Coordinator](../agents/coordinator.md) 与 [Decider](../agents/decider.md)；两类占位符的配置、模式和复用规则见上表中的 Coordinator / Decider 示例，完整配置说明见 [nornsd 文档](../../../nornsd/README.md)。版本号由正式版本配置维护，本目录不单独指定。
