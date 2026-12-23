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

func TestPublishedNornsPreCompactHook(t *testing.T) {
	for _, advisors := range []bool{false, true} {
		name := "without-advisors"
		if advisors {
			name = "with-advisors"
		}
		t.Run(name, func(t *testing.T) {
			var cfg *config.Config
			if advisors {
				if !supportsUgrepGuard(runtime.GOOS) {
					t.Skip("advisors require a supported sh/awk platform")
				}
				cfg = advisorConfig(t)
			}
			path, _, _, err := Publish(t.TempDir(), "runtime-compact", cfg)
			if err != nil {
				t.Fatal(err)
			}
			hook := filepath.Join(path, "hooks", "precompact_norns.sh")
			if !supportsUgrepGuard(runtime.GOOS) {
				if _, err := os.Stat(hook); !os.IsNotExist(err) {
					t.Fatalf("unsupported shell hook published on %s: %v", runtime.GOOS, err)
				}
				return
			}
			data, err := os.ReadFile(filepath.Join(path, "hooks", "hooks.json"))
			if err != nil {
				t.Fatal(err)
			}
			var registration struct {
				Hooks map[string][]struct {
					Matcher string `json:"matcher"`
					Hooks   []struct {
						Type    string `json:"type"`
						Command string `json:"command"`
						Timeout int    `json:"timeout"`
					} `json:"hooks"`
				} `json:"hooks"`
			}
			if err := json.Unmarshal(data, &registration); err != nil {
				t.Fatal(err)
			}
			groups := registration.Hooks["PreCompact"]
			if len(groups) != 1 || groups[0].Matcher != "" || len(groups[0].Hooks) != 1 {
				t.Fatalf("missing auto/manual PreCompact registration: %s", data)
			}
			command := groups[0].Hooks[0]
			if command.Type != "command" || command.Timeout != 5 || command.Command != `sh "${CLAUDE_PLUGIN_ROOT}/hooks/precompact_norns.sh"` {
				t.Fatalf("invalid compact command: %+v", command)
			}
			if len(registration.Hooks["PreToolUse"]) == 0 {
				t.Fatal("compact registration replaced existing tool hooks")
			}
			for _, trigger := range []string{"auto", "manual"} {
				t.Run(trigger, func(t *testing.T) {
					// Real PreCompact payloads omit agent_id and agent_type. Existing
					// user instructions are merged by CC, not echoed by this hook.
					payload, _ := json.Marshal(map[string]any{
						"hook_event_name": "PreCompact", "trigger": trigger,
						"session_id": "compact-session", "transcript_path": "/not-readable/transcript.jsonl",
						"cwd": "/not-readable/workspace", "custom_instructions": "KEEP_USER_COMPACT_REQUEST",
					})
					cmd := exec.Command("sh", "-c", command.Command)
					cmd.Env = append(os.Environ(), "CLAUDE_PLUGIN_ROOT="+path)
					cmd.Stdin = bytes.NewReader(payload)
					var stderr bytes.Buffer
					cmd.Stderr = &stderr
					out, err := cmd.Output()
					if err != nil || stderr.Len() != 0 {
						t.Fatalf("compact hook failed: %v %s", err, stderr.String())
					}
					if json.Valid(out) || bytes.Contains(out, []byte("KEEP_USER_COMPACT_REQUEST")) {
						t.Fatalf("compact hook must emit only additional plain-text instructions: %s", out)
					}
					for _, focus := range []string{"通用编码智能体", "Coordinator", "任务意图", "SubAgent", "Decider", "协议状态", "推进的主要方向", "Explorer", "Cognition", "短期计划", "沿用原有摘要格式"} {
						if !strings.Contains(string(out), focus) {
							t.Fatalf("missing compact focus %q: %s", focus, out)
						}
					}
				})
			}
		})
	}
}
