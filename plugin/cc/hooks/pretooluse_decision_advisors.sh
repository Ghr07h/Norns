#!/bin/sh
# Inspect JSON and shell syntax without executing any part of the tool input.
LC_ALL=C
export LC_ALL
hook_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd) || exit 2
NORNS_ADVISOR_POLICY="$hook_dir/decision_advisors.policy" awk -f "$hook_dir/decision_advisors.awk" || {
    printf '%s\n' '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Norns advisor guard could not validate the request."}}'
}
