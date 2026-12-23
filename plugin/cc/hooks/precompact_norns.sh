#!/bin/sh
# PreCompact stdout is appended to the native summarization instructions.
# The payload has no agent identity; let the summarizer use the role in context.
cat > /dev/null
cat <<'NORNS_COMPACTION_INSTRUCTIONS'
以上压缩重点主要面向通用编码智能体。在 Norns 模式下，Coordinator、Decider、Explorer 等角色应根据自身职责与当前任务增加摘要侧重点，在保留用户明确要求、任务约束和角色职责边界的基础上，重点保留以下信息：

- Coordinator：当前 Task 的 ID、任务意图与已知进展；已调度 SubAgent 及其对应 Exploration、Agent ID 和已知状态；尚待处理的调度、通信与任务收尾事项。
- Decider：已经了解的协议状态；需要特别关注的 Exploration 或 Cognition 的 ID 与关键内容；目前推进的主要方向、候选方向、决策依据与待确认问题。
- Explorer：指定 Exploration 的 ID、探索意图与落地执行情况；已创建 Cognition 的 ID、内容与关键证据；尚未解决的阻塞、接下来的短期计划及待完成的登记或通信。
- 领域扩展或其他角色：按其实际职责补充与当前任务连续执行直接相关的信息。

只总结对话中已有的信息，不臆测协议或 SubAgent 的最新状态。沿用原有摘要格式；本次只生成摘要，不调用工具、不修改协议状态。
NORNS_COMPACTION_INSTRUCTIONS
