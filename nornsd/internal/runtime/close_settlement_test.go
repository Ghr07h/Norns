//go:build !windows

package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ccagent "github.com/Ghr07h/norns/nornsd/internal/agent/cc"
	"github.com/Ghr07h/norns/nornsd/internal/domain"
	"github.com/Ghr07h/norns/nornsd/internal/eventlog"
	nornsadapter "github.com/Ghr07h/norns/nornsd/internal/norns"
	"github.com/Ghr07h/norns/nornsd/internal/root"
	"github.com/Ghr07h/norns/nornsd/internal/version"
	"github.com/google/uuid"
)

const closedWorkspace = `{"ok":true,"data":{"valid":true,"state":"no_open_task","runtime_occupied":false,"tasks":[{"id":"task-1","status":"closed","outcome":"unachievable"}]}}`

func closeTestRuntime(t *testing.T, workspace string) (context.Context, *Manager, *managedRuntime) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	now := time.Now().UTC()
	owner, err := root.Acquire(ctx, t.TempDir(), "test", now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Close() })
	executable := filepath.Join(t.TempDir(), "norns")
	script := "#!/bin/sh\n[ \"$#\" -eq 2 ] && [ \"$1\" = workspace ] && [ \"$2\" = check ] || exit 2\nprintf checked >> workspace-probes\ncat workspace-check.json\n"
	if err = os.WriteFile(executable, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(ctx, Options{Owner: owner, Concurrency: 1, Norns: &nornsadapter.Adapter{Executable: executable}})
	t.Cleanup(manager.Close)
	sid, rid := uuid.NewString(), uuid.NewString()
	subject := domain.Subject{ID: sid, DirectoryName: root.DirectoryName(now, sid)}
	if err = owner.Store.CreateSubject(ctx, subject, nil, "", now); err != nil {
		t.Fatal(err)
	}
	path, err := owner.MaterializeSubject(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(path, "workspace-check.json"), []byte(workspace), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := owner.Store.CreateDirectRuntime(ctx, sid, rid, now)
	if err != nil {
		t.Fatal(err)
	}
	r.Profile = domain.RuntimeProfile{Agent: "cc", Capabilities: []string{"norns"}}
	session, err := ccagent.StartManaged(ctx, ccagent.Launch{Exec: []string{"/bin/sh", "-c", "cat >/dev/null"}, SessionID: rid}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	mr := &managedRuntime{subject: subject, runtime: r, path: path, session: session, initialized: true, done: make(chan struct{}), exited: make(chan struct{}), wake: make(chan struct{}, 1), logger: eventlog.New(owner.Store, path, sid, rid)}
	t.Cleanup(func() {
		close(mr.done)
		_ = session.Terminate(context.Background())
	})
	return ctx, manager, mr
}

func waitCloseCheck(t *testing.T, ctx context.Context, mr *managedRuntime) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		mr.protocolMu.Lock()
		pending := mr.closeCheckPending
		mr.protocolMu.Unlock()
		if !pending {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for close confirmation")
		case <-ticker.C:
		}
	}
}

func TestNornsCloseSettlesMergedInputsInNotificationResult(t *testing.T) {
	t.Parallel()
	ctx, manager, mr := closeTestRuntime(t, closedWorkspace)
	now := time.Now().UTC()
	sid, rid := mr.subject.ID, mr.runtime.ID
	for range 3 {
		if _, err := manager.store.SubmitInstruction(ctx, sid, uuid.NewString(), "work", false, now); err != nil {
			t.Fatal(err)
		}
		_, group, err := manager.store.DispatchPending(ctx, sid, rid, false, now)
		if err != nil {
			t.Fatal(err)
		}
		if err = manager.store.ConfirmDispatch(ctx, sid, rid, group, now); err != nil {
			t.Fatal(err)
		}
		frame, _ := json.Marshal(map[string]any{"type": "user", "isReplay": true, "uuid": domain.InputUUID(rid, group), "message": map[string]any{"content": "work"}})
		if err = manager.handleMessage(mr, frame); err != nil {
			t.Fatal(err)
		}
	}
	for _, frame := range []string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"close-tool","name":"Bash","input":{"command":"norns task close --outcome succeeded"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"close-tool","is_error":false,"content":"{\"ok\":true,\"data\":{\"id\":\"task-1\",\"outcome\":\"succeeded\"}}"}]}}`,
	} {
		if err := manager.handleMessage(mr, json.RawMessage(frame)); err != nil {
			t.Fatal(err)
		}
	}
	waitCloseCheck(t, ctx, mr)
	r, err := manager.store.GetRuntime(ctx, sid, rid, false)
	if err != nil || !r.Closing || r.State.Terminal() {
		t.Fatalf("close must wait for outstanding inputs: %+v %v", r, err)
	}
	if err = manager.handleMessage(mr, json.RawMessage(`{"type":"result","uuid":"notification-final","origin":{"kind":"task-notification"},"is_error":false,"num_turns":2,"usage":{"input_tokens":7}}`)); err != nil {
		t.Fatal(err)
	}
	r, err = manager.store.GetRuntime(ctx, sid, rid, false)
	if err != nil || r.State != domain.RuntimeEnded || r.InflightInputs != 0 || !r.Closing {
		t.Fatalf("Norns close: %+v %v", r, err)
	}
	if _, err = mr.session.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestNornsCloseConfirmsStateAfterDelay(t *testing.T) {
	for _, tc := range []struct {
		name, workspace string
		outcome         string
		rawJSON         bool
		toolError       bool
		wantClosed      bool
		wantDiagnostic  bool
	}{
		{"succeeded", closedWorkspace, "succeeded", false, false, true, false},
		{"unachievable", closedWorkspace, "unachievable", false, false, true, false},
		{"failed", closedWorkspace, "failed", false, false, true, false},
		{"cancelled", closedWorkspace, "cancelled", false, false, true, false},
		{"pipeline-failed-after-close", closedWorkspace, "unachievable", false, true, true, false},
		{"reopened-after-json-success", `{"ok":true,"data":{"valid":true,"state":"open_task","runtime_occupied":true,"task":{"id":"task-1","status":"open"}}}`, "unachievable", true, false, false, false},
		{"empty-workspace", `{"ok":true,"data":{"valid":true,"state":"empty","tasks":[]}}`, "unachievable", false, false, false, false},
		{"invalid-state-query", `not JSON`, "unachievable", false, false, false, true},
		{"failed-state-query", "", "unachievable", false, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, manager, mr := closeTestRuntime(t, closedWorkspace)
			command := `cd /workspace; norns task close --outcome ` + tc.outcome + ` --outcome-reason "no viable path" 2>&1 | python3 -c 'import sys,json; d=json.load(sys.stdin); print(d.get("ok"))'`
			frame, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{
				"type": "tool_use", "id": "close-tool", "name": "Bash", "input": map[string]any{"command": command},
			}}}})
			if err := manager.handleMessage(mr, frame); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(mr.path, "workspace-probes")); !os.IsNotExist(err) {
				t.Fatalf("workspace checked before tool completion: %v", err)
			}
			content := "ok= True status= None outcome= " + tc.outcome + " err= None\nmsg= Task closed"
			if tc.rawJSON {
				content = `{"ok":true,"data":{"id":"task-1","outcome":"` + tc.outcome + `"}}`
			}
			frame, _ = json.Marshal(map[string]any{"type": "user", "message": map[string]any{"content": []any{map[string]any{
				"type": "tool_result", "tool_use_id": "close-tool", "is_error": tc.toolError, "content": content,
			}}}})
			started := time.Now()
			if err := manager.handleMessage(mr, frame); err != nil {
				t.Fatal(err)
			}
			if time.Since(started) >= version.NornsCloseConfirmDelay {
				t.Fatal("close confirmation blocked agent message handling")
			}
			// Change the state after receiving the tool result, before the delayed
			// check. Raw success output must not override a subsequently reopened Task.
			statePath := filepath.Join(mr.path, "workspace-check.json")
			if tc.workspace == "" {
				if err := os.Remove(statePath); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(statePath, []byte(tc.workspace), 0600); err != nil {
				t.Fatal(err)
			}
			if err := manager.handleMessage(mr, json.RawMessage(`{"type":"result","uuid":"finished-before-check","is_error":false}`)); err != nil {
				t.Fatal(err)
			}
			r, err := manager.store.GetRuntime(ctx, mr.subject.ID, mr.runtime.ID, false)
			if err != nil || r.Closing || r.State != domain.RuntimeWaiting {
				t.Fatalf("Runtime closed before delayed confirmation: %+v %v", r, err)
			}
			waitCloseCheck(t, ctx, mr)
			if time.Since(started) < version.NornsCloseConfirmDelay {
				t.Fatal("closure was checked before the five-second delay")
			}
			r, err = manager.store.GetRuntime(ctx, mr.subject.ID, mr.runtime.ID, false)
			if err != nil || r.Closing != tc.wantClosed || (r.State == domain.RuntimeEnded) != tc.wantClosed {
				t.Fatalf("confirmed close: %+v %v", r, err)
			}
			if !tc.wantClosed && r.State != domain.RuntimeWaiting {
				t.Fatalf("failed confirmation changed Runtime state: %+v", r)
			}
			probe, err := os.ReadFile(filepath.Join(mr.path, "workspace-probes"))
			if err != nil || string(probe) != "checked" {
				t.Fatalf("expected exactly one state query: %q %v", probe, err)
			}
			events, err := manager.store.ListEvents(ctx, mr.subject.ID, 100, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			diagnostic := false
			for _, event := range events {
				if event.Type == "diagnostic" && strings.Contains(string(event.Payload), "NORNS_CLOSE_CHECK_FAILED") {
					diagnostic = true
				}
			}
			if diagnostic != tc.wantDiagnostic {
				t.Fatalf("close diagnostic=%v, want %v", diagnostic, tc.wantDiagnostic)
			}
			if tc.wantClosed {
				if _, err = mr.session.Wait(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestNornsCloseCheckStopsOnExit(t *testing.T) {
	t.Parallel()
	ctx, manager, mr := closeTestRuntime(t, closedWorkspace)
	for _, frame := range []string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"close-tool","name":"Bash","input":{"command":"norns task close --outcome unachievable --outcome-reason reason"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"close-tool","content":"Task closed"}]}}`,
	} {
		if err := manager.handleMessage(mr, json.RawMessage(frame)); err != nil {
			t.Fatal(err)
		}
	}
	close(mr.exited)
	waitCloseCheck(t, ctx, mr)
	if _, err := os.Stat(filepath.Join(mr.path, "workspace-probes")); !os.IsNotExist(err) {
		t.Fatalf("state query outlived the Runtime: %v", err)
	}
}
