package cc

import "github.com/Ghr07h/norns/nornsd/internal/config"

const decisionEffortPlaceholder = "{{NORNS_DECISION_EFFORT}}"

func decisionEffortInstructions(value string) (string, error) {
	effort, err := config.NormalizeDecisionEffort(value)
	if err != nil {
		return "", err
	}
	if effort == config.DecisionEffortFull {
		return "本次决策努力程度：`full`（满负荷）。满负荷模式是为了在一定时间内尽量广泛或深入的进行探索以推进任务尽快完成，但是可能造成并发压力和资源占用的增加。\n\n" +
			"Decider 进行 `explore` 决策时，必须创建并返回恰好 `N` 个明确、边界不重复且无互相前序依赖的探索。", nil
	}
	return "本次决策努力程度：`limited`（有限）。有限模式是为了在合理的并发和资源占用下，高效的持续推进任务完成。有限模式尽量避免创建低价值的探索方向，以便精准的把控任务的整体推进思路。\n\n" +
		"Decider 进行 `explore` 决策时，可以创建 `1` 至 `N` 个高价值探索，允许少于需求数量。", nil
}
