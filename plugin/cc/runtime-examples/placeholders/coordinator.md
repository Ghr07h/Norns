# Coordinator 占位符取值

默认通用 Coordinator 的 `## Runtime 配置` 下放置 `{{NORNS_RUNTIME_CONFIGURATION}}`。生成新 Norns Runtime 时，nornsd 按有效配置替换其正文。

## 参数化文本

`{concurrency}` 取 `AGENT_NORNS_MAX_CONCURRENT_EXPLORATIONS`，默认 3；`{timeout_seconds}` 取 `AGENT_NORNS_EXPLORATION_TIMEOUT_SECONDS`，默认 1200。两者均为正整数，因此数值组合不能穷举。下列大括号仅用于说明参数位置，实际注入时替换为整数。

`AGENT_NORNS_ALLOW_HUMAN_INTERVENTION` 缺省或为 false：

```text
- 新建 Task 时执行 `norns task open ... --concurrency {concurrency}`，并以 {concurrency} 作为额定 Exploration 并发数。
- Exploration 超时问询周期为 {timeout_seconds} 秒；按 "探索超时场景" 中的规则处理 `duration_seconds` 达到阈值及其整数倍的 running Exploration
- 执行过程中不要等待人类实时观察或回答问题；可以接收人类主动提供的新信息，但必须按自治流程继续推进。
```

`AGENT_NORNS_ALLOW_HUMAN_INTERVENTION` 为 true：

```text
- 新建 Task 时执行 `norns task open ... --concurrency {concurrency}`，并以 {concurrency} 作为额定 Exploration 并发数。
- Exploration 超时问询周期为 {timeout_seconds} 秒；按 "探索超时场景" 中的规则处理 `duration_seconds` 达到阈值及其整数倍的 running Exploration
- 允许在遇到会实质改变结论且无法通过 Exploration 解决的阻塞问题时向人类提问并等待反馈。
```

## 默认配置的实际值

```yaml
AGENT_NORNS_MAX_CONCURRENT_EXPLORATIONS: 3
AGENT_NORNS_EXPLORATION_TIMEOUT_SECONDS: 1200
AGENT_NORNS_ALLOW_HUMAN_INTERVENTION: false
```

注入正文：

```text
- 新建 Task 时执行 `norns task open ... --concurrency 3`，并以 3 作为额定 Exploration 并发数。
- Exploration 超时问询周期为 1200 秒；按 "探索超时场景" 中的规则处理 `duration_seconds` 达到阈值及其整数倍的 running Exploration
- 执行过程中不要等待人类实时观察或回答问题；可以接收人类主动提供的新信息，但必须按自治流程继续推进。
```

## 自定义配置的实际值

```yaml
AGENT_NORNS_MAX_CONCURRENT_EXPLORATIONS: 5
AGENT_NORNS_EXPLORATION_TIMEOUT_SECONDS: 1500
AGENT_NORNS_ALLOW_HUMAN_INTERVENTION: true
```

注入正文：

```text
- 新建 Task 时执行 `norns task open ... --concurrency 5`，并以 5 作为额定 Exploration 并发数。
- Exploration 超时问询周期为 1500 秒；按 "探索超时场景" 中的规则处理 `duration_seconds` 达到阈值及其整数倍的 running Exploration
- 允许在遇到会实质改变结论且无法通过 Exploration 解决的阻塞问题时向人类提问并等待反馈。
```

自定义 Main Agent 也使用同一占位符；没有占位符时不自动追加。普通模式不替换此占位符；复用 Runtime Plugin 时保留旧插件内容，不按新配置重新生成。工具白名单另行生成，不属于本占位符的值。
