# NORNS_RUNTIME_CONFIGURATION

`{{NORNS_RUNTIME_CONFIGURATION}}` 是 Main Agent Markdown 正文中的模板占位符，不是环境变量，也不是可直接配置的字段。nornsd 为新 Runtime 生成 Norns Plugin 时，将它替换为由有效配置生成的三条中文指令。

本文记录当前实现可能生成的文本；修改本文不会改变生成逻辑。

## 决定文本的配置

| 配置项 | 类型 | 未配置时的默认值 | 对生成文本的影响 |
| --- | --- | --- | --- |
| `AGENT_NORNS_MAX_CONCURRENT_EXPLORATIONS` | 正整数 | `3` | 同时填入 `--concurrency` 参数和额定 Exploration 并发数。 |
| `AGENT_NORNS_EXPLORATION_TIMEOUT_SECONDS` | 正整数，单位为秒 | `1200` | 填入 Exploration 超时问询周期。 |
| `AGENT_NORNS_ALLOW_HUMAN_INTERVENTION` | 布尔值 | `false` | 选择第三条指令：自治推进或允许向人类提问并等待。 |

这些值取自 Runtime 最终生效的配置。server 模式下，Runtime 的 `config` 覆盖领取到的槽位配置；未覆盖的项继承槽位配置，缺省值再由配置归一化逻辑补全。direct 模式读取 `nornsd agent --config ...` 指定的配置。

正常生成新插件时，显式配置 `0` 或负数的并发数、超时周期会报错，不会生成包含这些数值的指令。生成器内部对零值另有 `3` 和 `1200` 的兜底，不能将它理解为配置文件允许显式填写 `0`。

## 完整文本模板

以下 `{concurrency}` 和 `{timeout_seconds}` 仅用于本文表示数值位置；实际结果中会替换为十进制整数，没有大括号。

### 不允许等待人类反馈

适用条件：`AGENT_NORNS_ALLOW_HUMAN_INTERVENTION: false`，包括未配置该字段的情况。

```text
- 新建 Task 时执行 `norns task open ... --concurrency {concurrency}`，并以 {concurrency} 作为额定 Exploration 并发数。
- Exploration 超时问询周期为 {timeout_seconds} 秒；按 "探索超时场景" 中的规则处理 `duration_seconds` 达到阈值及其整数倍的 running Exploration
- 执行过程中不要等待人类实时观察或回答问题；可以接收人类主动提供的新信息，但必须按自治流程继续推进。
```

### 允许等待人类反馈

适用条件：`AGENT_NORNS_ALLOW_HUMAN_INTERVENTION: true`。

```text
- 新建 Task 时执行 `norns task open ... --concurrency {concurrency}`，并以 {concurrency} 作为额定 Exploration 并发数。
- Exploration 超时问询周期为 {timeout_seconds} 秒；按 "探索超时场景" 中的规则处理 `duration_seconds` 达到阈值及其整数倍的 running Exploration
- 允许在遇到会实质改变结论且无法通过 Exploration 解决的阻塞问题时向人类提问并等待反馈。
```

并发数、超时周期可独立取合法的正整数，因此完整文本不是有限几个固定值；固定的分支只有第三条指令的上述两种。

## 配置示例与实际结果

以下 YAML 仅列与占位符有关的配置，假设其他必填配置已提供，且 `AGENT_REUSE_RUNTIME_DIR` 为空。

### 默认配置

```yaml
AGENT_NORNS_ENABLE: true
# 省略以下三项，等效于：
# AGENT_NORNS_MAX_CONCURRENT_EXPLORATIONS: 3
# AGENT_NORNS_EXPLORATION_TIMEOUT_SECONDS: 1200
# AGENT_NORNS_ALLOW_HUMAN_INTERVENTION: false
```

替换结果：

```text
- 新建 Task 时执行 `norns task open ... --concurrency 3`，并以 3 作为额定 Exploration 并发数。
- Exploration 超时问询周期为 1200 秒；按 "探索超时场景" 中的规则处理 `duration_seconds` 达到阈值及其整数倍的 running Exploration
- 执行过程中不要等待人类实时观察或回答问题；可以接收人类主动提供的新信息，但必须按自治流程继续推进。
```

### 默认并发和超时，允许人类干预

```yaml
AGENT_NORNS_ENABLE: true
AGENT_NORNS_ALLOW_HUMAN_INTERVENTION: true
```

替换结果：

```text
- 新建 Task 时执行 `norns task open ... --concurrency 3`，并以 3 作为额定 Exploration 并发数。
- Exploration 超时问询周期为 1200 秒；按 "探索超时场景" 中的规则处理 `duration_seconds` 达到阈值及其整数倍的 running Exploration
- 允许在遇到会实质改变结论且无法通过 Exploration 解决的阻塞问题时向人类提问并等待反馈。
```

### 自定义并发和超时，不允许人类干预

```yaml
AGENT_NORNS_ENABLE: true
AGENT_NORNS_MAX_CONCURRENT_EXPLORATIONS: 5
AGENT_NORNS_EXPLORATION_TIMEOUT_SECONDS: 1500
AGENT_NORNS_ALLOW_HUMAN_INTERVENTION: false
```

替换结果：

```text
- 新建 Task 时执行 `norns task open ... --concurrency 5`，并以 5 作为额定 Exploration 并发数。
- Exploration 超时问询周期为 1500 秒；按 "探索超时场景" 中的规则处理 `duration_seconds` 达到阈值及其整数倍的 running Exploration
- 执行过程中不要等待人类实时观察或回答问题；可以接收人类主动提供的新信息，但必须按自治流程继续推进。
```

### 自定义并发和超时，允许人类干预

```yaml
AGENT_NORNS_ENABLE: true
AGENT_NORNS_MAX_CONCURRENT_EXPLORATIONS: 5
AGENT_NORNS_EXPLORATION_TIMEOUT_SECONDS: 1500
AGENT_NORNS_ALLOW_HUMAN_INTERVENTION: true
```

替换结果：

```text
- 新建 Task 时执行 `norns task open ... --concurrency 5`，并以 5 作为额定 Exploration 并发数。
- Exploration 超时问询周期为 1500 秒；按 "探索超时场景" 中的规则处理 `duration_seconds` 达到阈值及其整数倍的 running Exploration
- 允许在遇到会实质改变结论且无法通过 Exploration 解决的阻塞问题时向人类提问并等待反馈。
```

## 模式、Main Agent 和插件复用

| 场景 | 占位符处理 |
| --- | --- |
| Norns 模式，未指定 `AGENT_MAINAGENT_FILE` | 在默认 `agents/coordinator.md` 的正文中替换。 |
| Norns 模式，指定 `AGENT_MAINAGENT_FILE`，正文包含占位符 | 在复制后的自定义 Main Agent 正文中替换；正文中每次出现的占位符都会被替换。 |
| Norns 模式，自定义 Main Agent 正文没有占位符 | 不注入这三条指令，不自动追加；仅缺少占位符不会导致启动报错，其他 Main Agent 校验仍然执行。 |
| Norns 模式，配置领域扩展、自定义 Agent 或 Skill | 不改变这三条指令；Agent 工具白名单、领域角色等另行生成。自定义子 Agent 和 Skill 正文不会统一执行此占位符替换。 |
| 普通模式，即 `AGENT_NORNS_ENABLE: false`，且未复用插件 | 不执行 Norns 配置注入；自定义 Main Agent 原样复制，占位符存在时也会原样保留。 |
| `AGENT_REUSE_RUNTIME_DIR` 非空 | 直接复制旧 Runtime 的插件，不重新替换；保留旧插件中已有的文本，即使新配置修改了并发、超时或人类干预开关。旧文件中若有未替换的占位符，也会原样保留。 |

复用插件时，上述三个行为配置不参与插件重新生成，相应正整数校验也被跳过；但复用仍须满足目录、旧 `launch.json` 和插件等校验，且不能同时配置非空 Main Agent 或其他插件资源目录。

`nornsd server` 与 `nornsd agent` 共用插件准备逻辑。交互模式不会自动把人类干预开关设为 `true`，server 模式也不会自动把它设为 `false`。配置示例建议交互模式开启、server 关闭，这只是建议，不是自动切换规则。该开关改变的是 Coordinator 指令，不会为 server 增加交互式权限确认或反向控制请求支持。

操作系统、模型、Subject ID、Runtime ID、`SERVICE_CONCURRENCY` 以及是否恢复 Session，都不直接进入这三条指令。`SERVICE_CONCURRENCY` 控制服务同时运行的 Subject/Runtime 数量，不能代替这里的 Exploration 并发数。

## 查看实际注入结果

默认 Main Agent 的结果位于：

```text
<ROOT>/.nornsd/subjects/<subject_id>/runtimes/<runtime_id>/plugins/norns-plugin/agents/coordinator.md
```

自定义 Main Agent 使用其源文件名，位于同一 `agents/` 目录。复用旧插件时，应以新 Runtime 中实际复制的 Main Agent 文件为准。

实现依据：[插件生成与占位符替换](../../nornsd/internal/plugin/cc/generator.go)、[插件准备分支](../../nornsd/internal/plugin/plugin.go)、[历史插件复用](../../nornsd/internal/plugin/reuse.go)、[配置归一化](../../nornsd/internal/config/config.go)、[Runtime 配置覆盖](../../nornsd/internal/config/runtime.go)。
