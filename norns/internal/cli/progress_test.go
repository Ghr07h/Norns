package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCLIProgressAndMetaContract(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("LC_ALL", "en_US.UTF-8")
	call := func(args ...string) map[string]any {
		t.Helper()
		code, stdout, stderr := runCLI(args...)
		var result struct {
			OK   bool           `json:"ok"`
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal([]byte(stdout), &result); err != nil || code != 0 || stderr != "" || !result.OK {
			t.Fatalf("%v: code=%d stdout=%s stderr=%s error=%v", args, code, stdout, stderr, err)
		}
		return result.Data
	}
	call("workspace", "init")
	if data := call("cognition", "meta", "--key", "type"); len(data["cognitions"].([]any)) != 0 || len(data) != 1 {
		t.Fatalf("empty Workspace meta query: %#v", data)
	}
	call("task", "open", "--purpose", "Observe", "--info", "Subject", "--concurrency", "2")
	exp := call("exploration", "add", "--exploration-title", "Inspect", "--exploration-content", "Inspect full scope")["id"].(string)
	derived := call("cognition", "add", "--cognition-title", "Evidence", "--cognition-content", "Full evidence", "--origin", "exploration", "--exploration", exp, "--meta", `{"type":"evidence","scope":"web","literal":"a=b,c"}`)["id"].(string)
	call("exploration", "assign", "--exploration", exp, "--explorer", "agent-1", "--output", "output://one")
	if data := call("progress", "todo-explorations"); len(data["explorations"].([]any)) != 0 {
		t.Fatalf("assigned Exp still todo: %#v", data)
	}
	if data := call("progress", "running-explorations"); len(data["explorations"].([]any)) != 1 || data["explorations"].([]any)[0].(map[string]any)["explorer_id"] != "agent-1" {
		t.Fatalf("running query changed: %#v", data)
	}
	for _, name := range []string{"new-cognitions", "new-explorations", "quiet-explorations"} {
		data := call("progress", name)
		want := float64(600)
		if name == "new-explorations" {
			want = 1800
		}
		if name == "quiet-explorations" {
			want = 1200
		}
		if data["seconds"] != want || data["as_of"] == nil || data["since"] == nil {
			t.Fatalf("wrong default window: %#v", data)
		}
		if data := call("progress", name, "--seconds", "1"); data["seconds"] != float64(1) {
			t.Fatalf("window override ignored: %#v", data)
		}
	}
	if data := call("progress", "quiet-explorations", "--running-only"); data["running_only"] != true || len(data["finished_explorations"].([]any)) != 0 {
		t.Fatalf("running-only not forwarded: %#v", data)
	}
	for _, filters := range [][]string{{"--key", "type", "--key", "scope"}, {"--match", "type=evidence", "--match", "literal=a=b,c"}} {
		data := call(append([]string{"cognition", "meta"}, filters...)...)
		items := data["cognitions"].([]any)
		if len(items) != 1 {
			t.Fatalf("repeatable AND conditions failed: %#v", data)
		}
		item := items[0].(map[string]any)
		if item["id"] != derived || item["content"] != "Full evidence" || item["exploration_id"] != exp || len(item) != 5 {
			t.Fatalf("incorrect meta projection: %#v", item)
		}
	}
	if data := call("exploration", "get", "--exploration", exp); len(data["derived_cognitions"].([]any)) != 1 {
		t.Fatalf("derived summary absent: %#v", data)
	}
	call("exploration", "add", "--exploration-title", "Follow", "--exploration-content", "Use evidence", "--source-cognitions", derived)
	if data := call("cognition", "get", "--cognition", derived); len(data["downstream_explorations"].([]any)) != 1 {
		t.Fatalf("downstream summary absent: %#v", data)
	}
	for _, args := range [][]string{
		{"exploration", "todo"}, {"exploration", "running"},
		{"progress", "new-cognitions", "--seconds", "0"},
		{"progress", "new-explorations", "--seconds", "10m"},
		{"progress", "quiet-explorations", "--seconds", "-1"},
		{"progress", "quiet-explorations", "--seconds", "9223372036854775807"},
		{"progress", "todo-explorations", "--seconds", "1"},
		{"cognition", "meta"}, {"cognition", "meta", "--key", "type", "--match", "type=evidence"},
		{"cognition", "meta", "--match", "type"}, {"cognition", "meta", "--key", ""},
	} {
		code, stdout, stderr := runCLI(args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, `"code":"INVALID_ARGUMENT"`) {
			t.Fatalf("invalid args: %v code=%d stdout=%s stderr=%s", args, code, stdout, stderr)
		}
	}
	call("task", "close", "--outcome", "cancelled", "--outcome-reason", "Done")
	if data := call("cognition", "meta", "--key", "type"); len(data["cognitions"].([]any)) != 1 || data["cognitions"].([]any)[0].(map[string]any)["id"] != derived || len(data) != 1 {
		t.Fatalf("historical meta query without Open Task: %#v", data)
	}
	call("cognition", "get", "--cognition", derived)
	call("exploration", "get", "--exploration", exp)
	for _, args := range [][]string{
		{"progress", "todo-explorations"}, {"progress", "running-explorations"},
		{"progress", "new-cognitions"}, {"progress", "new-explorations"}, {"progress", "quiet-explorations"},
	} {
		code, stdout, stderr := runCLI(args...)
		if code != 1 || stdout != "" || !strings.Contains(stderr, `"code":"NO_OPEN_TASK"`) {
			t.Fatalf("closed Task query: %v code=%d stdout=%s stderr=%s", args, code, stdout, stderr)
		}
	}
}

func TestCLIProgressHelpOrder(t *testing.T) {
	t.Chdir(t.TempDir())
	code, stdout, stderr := runCLI("help", "progress")
	if code != 0 || stderr != "" {
		t.Fatalf("help: %d %s", code, stderr)
	}
	previous := -1
	for _, name := range []string{"todo-explorations", "running-explorations", "new-cognitions", "new-explorations", "quiet-explorations"} {
		position := strings.Index(stdout, name)
		if position <= previous {
			t.Fatalf("incorrect help order at %s:\n%s", name, stdout)
		}
		previous = position
	}
	for _, command := range []string{"new-cognitions", "new-explorations", "quiet-explorations"} {
		code, stdout, stderr := runCLI("progress", command, "--help")
		if code != 0 || stderr != "" || !strings.Contains(stdout, "--seconds") {
			t.Fatalf("child help: %d %s %s", code, stdout, stderr)
		}
	}
}
