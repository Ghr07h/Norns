package config

import (
	"fmt"
	"strings"
)

const (
	DecisionEffortFull    = "full"
	DecisionEffortLimited = "limited"
)

// NormalizeDecisionEffort resolves the default exploration generation policy.
// This scalar setting has no effect outside Norns mode or when reusing plugins.
func NormalizeDecisionEffort(value string) (string, error) {
	switch value = strings.TrimSpace(value); value {
	case "", DecisionEffortLimited:
		return DecisionEffortLimited, nil
	case DecisionEffortFull:
		return DecisionEffortFull, nil
	default:
		return "", fmt.Errorf("AGENT_NORNS_DECISION_EFFORT must be full, limited or empty")
	}
}
