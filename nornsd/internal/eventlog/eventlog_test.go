package eventlog

import (
	"bytes"
	"context"
	"encoding/json"
	rootlayout "github.com/Ghr07h/norns/nornsd/internal/root"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ghr07h/norns/nornsd/internal/domain"
	storesqlite "github.com/Ghr07h/norns/nornsd/internal/store/sqlite"
	"github.com/google/uuid"
)

func TestCloseCompletionDoesNotDependOnOutputFormat(t *testing.T) {
	ctx := context.Background()
	store, sid, rid := projectionStore(t)
	logger := New(store, t.TempDir(), sid, rid)
	for _, failed := range []bool{false, true} {
		frame, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{
			"type": "tool_use", "id": "close-tool", "name": "Bash", "input": map[string]any{
				"command": `cd /workspace; norns task close --outcome unachievable --outcome-reason "no viable path" 2>&1 | python3 -c 'import sys,json; d=json.load(sys.stdin); print(d.get("ok"))'`,
			},
		}}}})
		result, err := logger.Record(ctx, "stdout", "agent_message", frame, time.Now())
		if err != nil || result.CloseCompleted {
			t.Fatalf("tool call must not trigger closure: %+v %v", result, err)
		}
		frame, _ = json.Marshal(map[string]any{"type": "user", "message": map[string]any{"content": []any{map[string]any{
			"type": "tool_result", "tool_use_id": "close-tool", "is_error": failed,
			"content": "ok= True status= None outcome= unachievable err= None\nmsg= Task closed",
		}}}})
		result, err = logger.Record(ctx, "stdout", "agent_message", frame, time.Now())
		if err != nil || !result.CloseCompleted {
			t.Fatalf("close completion must survive output rewriting or pipeline errors: %+v %v", result, err)
		}
		result, err = logger.Record(ctx, "stdout", "agent_message", frame, time.Now())
		if err != nil || result.CloseCompleted {
			t.Fatalf("unmatched result must not trigger closure: %+v %v", result, err)
		}
	}
}

func TestRuntimeFinishedPayloadUsesPersistedTerminalMetadata(t *testing.T) {
	cancelled := RuntimeFinishedPayload(domain.RuntimeCancelled, 1, "user_graceful_stop", "")
	if cancelled["end_reason"] != "user_graceful_stop" || cancelled["state"] != domain.RuntimeCancelled {
		t.Fatalf("cancelled payload=%#v", cancelled)
	}
	if _, ok := cancelled["error_code"]; ok {
		t.Fatalf("cancelled payload unexpectedly contains error_code: %#v", cancelled)
	}
	if _, ok := cancelled["wait_error"]; ok {
		t.Fatalf("public payload unexpectedly contains wait_error: %#v", cancelled)
	}

	failed := RuntimeFinishedPayload(domain.RuntimeError, 1, "RUNTIME_MEMORY_LIMIT_EXCEEDED", "RUNTIME_MEMORY_LIMIT_EXCEEDED")
	if failed["end_reason"] != "RUNTIME_MEMORY_LIMIT_EXCEEDED" || failed["error_code"] != "RUNTIME_MEMORY_LIMIT_EXCEEDED" {
		t.Fatalf("error payload=%#v", failed)
	}
}

func TestRawProjectionIsAtomicAndReplayIsIdempotent(t *testing.T) {
	ctx := context.Background()
	store, subjectID, runtimeID := projectionStore(t)
	root := t.TempDir()
	logger := New(store, root, subjectID, runtimeID)
	now := time.Now().UTC()
	if _, err := store.AppendEvent(ctx, subjectID, &runtimeID, "runtime.started", "runtime", map[string]any{"slot": 1}, now); err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tool-1","name":"Bash","input":{"command":"norns task close --outcome succeeded"}},{"type":"tool_result","tool_use_id":"tool-1","is_error":false,"content":"{\"ok\":true,\"data\":{\"id\":\"task\",\"outcome\":\"succeeded\"}}"}]}}`)

	result, err := logger.Record(ctx, "stdout", "agent_message", raw, now)
	if err != nil {
		t.Fatal(err)
	}
	if !result.CloseCompleted {
		t.Fatal("close result was not recognized")
	}
	subject, err := store.GetSubject(ctx, subjectID)
	if err != nil {
		t.Fatal(err)
	}
	if subject.LastRawSeq != 1 || subject.LastProjectedRawSeq != 1 {
		t.Fatalf("raw checkpoints = %d/%d", subject.LastRawSeq, subject.LastProjectedRawSeq)
	}
	events, err := store.ListEvents(ctx, subjectID, 10, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[0].Type != "runtime.started" || events[1].Type != "agent.tool_call" || events[2].Type != "agent.tool_result" {
		t.Fatalf("unexpected events: %#v", events)
	}
	var payload map[string]any
	if err = json.Unmarshal(events[2].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if got := uint64(payload["tool_call_seq"].(float64)); got != events[1].Seq {
		t.Fatalf("tool result links to %d, want %d", got, events[1].Seq)
	}
	readable, err := os.ReadFile(filepath.Join(rootlayout.SubjectDataPath(root), "logs", "readable.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(readable), []byte("\n"))
	if len(lines) != len(events) {
		t.Fatalf("readable projection has %d lines, want %d: %s", len(lines), len(events), readable)
	}

	if err = ReplayRaw(ctx, store, root, subjectID); err != nil {
		t.Fatal(err)
	}
	replayed, err := store.ListEvents(ctx, subjectID, 10, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(replayed) != len(events) {
		t.Fatalf("replay created duplicate events: %d -> %d", len(events), len(replayed))
	}
}

func TestSessionResumedProjectionReplays(t *testing.T) {
	ctx := context.Background()
	store, subjectID, runtimeID := projectionStore(t)
	root := t.TempDir()
	logger := New(store, root, subjectID, runtimeID)
	resumeSessionID := "00000000-0000-4000-8000-000000000001"
	raw := json.RawMessage(`{"type":"result","subtype":"success","session_id":"agent-session","is_error":false,"num_turns":0,"origin":{"kind":"task-notification"},"usage":{"input_tokens":0,"output_tokens":0},"result":"completed"}`)

	if err := logger.RecordSessionResumed(ctx, raw, resumeSessionID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	rawData, err := os.ReadFile(filepath.Join(rootlayout.SubjectDataPath(root), "logs", "raw.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var record rawEnvelope
	if err = json.Unmarshal(bytes.TrimSpace(rawData), &record); err != nil {
		t.Fatal(err)
	}
	if record.Projection == nil || record.Projection.Type != sessionResumedEventType || record.Projection.ResumeSessionID != resumeSessionID {
		t.Fatalf("raw projection metadata=%#v", record.Projection)
	}
	if err = ReplayRaw(ctx, store, root, subjectID); err != nil {
		t.Fatal(err)
	}
	assertSessionResumedEvent(t, store, subjectID, runtimeID, resumeSessionID)
}

func TestReplayProjectsMarkedSessionResumedAfterInterruptedWrite(t *testing.T) {
	ctx := context.Background()
	store, subjectID, runtimeID := projectionStore(t)
	root := t.TempDir()
	resumeSessionID := "00000000-0000-4000-8000-000000000001"
	raw := json.RawMessage(`{"type":"result","subtype":"success","is_error":false,"num_turns":0,"origin":{"kind":"task-notification"},"usage":{"input_tokens":0,"output_tokens":0}}`)
	rawSeq, err := store.NextRawSeq(ctx, subjectID)
	if err != nil {
		t.Fatal(err)
	}
	record := rawEnvelope{
		RawSeq:    rawSeq,
		Timestamp: time.Now().UTC(),
		RuntimeID: runtimeID,
		Stream:    "stdout",
		Kind:      "agent_message",
		Payload:   raw,
		Projection: &rawProjection{
			Type:            sessionResumedEventType,
			ResumeSessionID: resumeSessionID,
		},
	}
	if err = appendJSONLine(filepath.Join(rootlayout.SubjectDataPath(root), "logs", "raw.jsonl"), record); err != nil {
		t.Fatal(err)
	}

	if err = ReplayRaw(ctx, store, root, subjectID); err != nil {
		t.Fatal(err)
	}
	assertSessionResumedEvent(t, store, subjectID, runtimeID, resumeSessionID)
}

func TestReplayPreservesLegacySessionResumedProjection(t *testing.T) {
	ctx := context.Background()
	store, subjectID, runtimeID := projectionStore(t)
	root := t.TempDir()
	logger := New(store, root, subjectID, runtimeID)
	resumeSessionID := "00000000-0000-4000-8000-000000000001"
	raw := json.RawMessage(`{"type":"result","subtype":"success","is_error":false,"num_turns":0,"origin":{"kind":"task-notification"},"usage":{"input_tokens":0,"output_tokens":0}}`)

	if err := logger.RecordSessionResumed(ctx, raw, resumeSessionID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	rawPath := filepath.Join(rootlayout.SubjectDataPath(root), "logs", "raw.jsonl")
	rawData, err := os.ReadFile(rawPath)
	if err != nil {
		t.Fatal(err)
	}
	var legacy map[string]any
	if err = json.Unmarshal(bytes.TrimSpace(rawData), &legacy); err != nil {
		t.Fatal(err)
	}
	delete(legacy, "projection")
	rawData, err = json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	rawData = append(rawData, '\n')
	if err = os.WriteFile(rawPath, rawData, 0600); err != nil {
		t.Fatal(err)
	}

	if err = ReplayRaw(ctx, store, root, subjectID); err != nil {
		t.Fatal(err)
	}
	assertSessionResumedEvent(t, store, subjectID, runtimeID, resumeSessionID)
}

func assertSessionResumedEvent(t *testing.T, store *storesqlite.Store, subjectID, runtimeID, resumeSessionID string) {
	t.Helper()
	events, err := store.ListEvents(context.Background(), subjectID, 10, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Type != sessionResumedEventType || events[0].Source != "runtime" {
		t.Fatalf("events=%#v", events)
	}
	var payload struct {
		ResumeSessionID string `json:"resume_session_id"`
		SessionID       string `json:"session_id"`
		OriginKind      string `json:"origin_kind"`
	}
	if err = json.Unmarshal(events[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.ResumeSessionID != resumeSessionID || payload.SessionID != runtimeID || payload.OriginKind != "task-notification" {
		t.Fatalf("session resumed payload=%s", events[0].Payload)
	}
}

func TestProjectionIdentifiesMainAndDomainSubagents(t *testing.T) {
	ctx := context.Background()
	store, subjectID, runtimeID := projectionStore(t)
	logger := New(store, t.TempDir(), subjectID, runtimeID)
	now := time.Now().UTC()
	main := json.RawMessage(`{"type":"assistant","message":{"content":[{"type":"text","text":"main"}]}}`)
	sub := json.RawMessage(`{"type":"assistant","subagent_type":"norns:explorer-for-math","message":{"content":[{"type":"text","text":"sub"}]}}`)
	if _, err := logger.Record(ctx, "stdout", "agent_message", main, now); err != nil {
		t.Fatal(err)
	}
	if _, err := logger.Record(ctx, "stdout", "agent_message", sub, now); err != nil {
		t.Fatal(err)
	}
	events, err := store.ListEvents(ctx, subjectID, 10, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events=%d, want 2", len(events))
	}
	for index, want := range []map[string]string{{"role": "main", "name": "Coordinator"}, {"role": "sub", "name": "Explorer-For-Math", "source": "norns:explorer-for-math"}} {
		var payload struct {
			Agent map[string]string `json:"agent"`
		}
		if err = json.Unmarshal(events[index].Payload, &payload); err != nil {
			t.Fatal(err)
		}
		for key, value := range want {
			if payload.Agent[key] != value {
				t.Fatalf("event %d agent[%s]=%q, want %q", index, key, payload.Agent[key], value)
			}
		}
	}
}

func TestProjectionPreservesResultDiagnostics(t *testing.T) {
	ctx := context.Background()
	store, subjectID, runtimeID := projectionStore(t)
	logger := New(store, t.TempDir(), subjectID, runtimeID)
	raw := json.RawMessage(`{"type":"result","subtype":"error_during_execution","session_id":"runtime-session","is_error":true,"num_turns":2,"usage":{"input_tokens":12,"output_tokens":4},"result":"interrupted","stop_reason":"stop_sequence","terminal_reason":"user_interrupt","api_error_status":529}`)

	message, err := logger.Record(ctx, "stdout", "agent_message", raw, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if !message.IsResult || !message.IsError {
		t.Fatalf("message result=%#v", message)
	}
	events, err := store.ListEvents(ctx, subjectID, 10, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Type != "agent.result" {
		t.Fatalf("events=%#v", events)
	}
	var payload struct {
		Subtype        string `json:"subtype"`
		SessionID      string `json:"session_id"`
		IsError        bool   `json:"is_error"`
		NumTurns       int    `json:"num_turns"`
		Result         string `json:"result"`
		StopReason     string `json:"stop_reason"`
		TerminalReason string `json:"terminal_reason"`
		APIErrorStatus int    `json:"api_error_status"`
	}
	if err = json.Unmarshal(events[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Subtype != "error_during_execution" || payload.SessionID != "runtime-session" || !payload.IsError || payload.NumTurns != 2 || payload.Result != "interrupted" || payload.StopReason != "stop_sequence" || payload.TerminalReason != "user_interrupt" || payload.APIErrorStatus != 529 {
		t.Fatalf("result payload=%s", events[0].Payload)
	}
}

func TestReplayRefreshesExistingProjectionMetadata(t *testing.T) {
	ctx := context.Background()
	store, subjectID, runtimeID := projectionStore(t)
	root := t.TempDir()
	logger := New(store, root, subjectID, runtimeID)
	now := time.Now().UTC()
	raw := json.RawMessage(`{"type":"assistant","subagent_type":"norns:explorer-for-math","message":{"content":[{"type":"text","text":"sub"}]}}`)
	if _, err := logger.Record(ctx, "stdout", "agent_message", raw, now); err != nil {
		t.Fatal(err)
	}
	_, changed, err := store.ProjectRaw(ctx, subjectID, runtimeID, 1, 1, now, func(uint64) []storesqlite.ProjectedEvent {
		return []storesqlite.ProjectedEvent{{Type: "agent.text", Source: "agent", Payload: map[string]any{"text": "sub"}}}
	})
	if err != nil || !changed {
		t.Fatalf("strip projection metadata: changed=%v err=%v", changed, err)
	}
	if err = ReplayRaw(ctx, store, root, subjectID); err != nil {
		t.Fatal(err)
	}
	events, err := store.ListEvents(ctx, subjectID, 10, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Agent map[string]string `json:"agent"`
	}
	if len(events) != 1 || json.Unmarshal(events[0].Payload, &payload) != nil || payload.Agent["name"] != "Explorer-For-Math" {
		t.Fatalf("projection was not refreshed: %#v", events)
	}
	readable, err := os.ReadFile(filepath.Join(rootlayout.SubjectDataPath(root), "logs", "readable.jsonl"))
	if err != nil || !bytes.Contains(readable, []byte(`"name":"Explorer-For-Math"`)) {
		t.Fatalf("readable projection was not refreshed: %v %s", err, readable)
	}
}

func TestZeroEventRawAdvancesCheckpointAndReplayTruncatesPartialTail(t *testing.T) {
	ctx := context.Background()
	store, subjectID, runtimeID := projectionStore(t)
	root := t.TempDir()
	logger := New(store, root, subjectID, runtimeID)
	if _, err := logger.Record(ctx, "stdin", "agent_message", json.RawMessage(`{"type":"control_request"}`), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	rawPath := filepath.Join(rootlayout.SubjectDataPath(root), "logs", "raw.jsonl")
	info, err := os.Stat(rawPath)
	if err != nil {
		t.Fatal(err)
	}
	completeSize := info.Size()
	file, err := os.OpenFile(rawPath, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.WriteString(`{"raw_seq":2`); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	if err = ReplayRaw(ctx, store, root, subjectID); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(rawPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != completeSize {
		t.Fatalf("partial tail was not truncated: got %d want %d", info.Size(), completeSize)
	}
	subject, err := store.GetSubject(ctx, subjectID)
	if err != nil {
		t.Fatal(err)
	}
	if subject.LastProjectedRawSeq != 1 {
		t.Fatalf("checkpoint=%d, want 1", subject.LastProjectedRawSeq)
	}
}

func projectionStore(t *testing.T) (*storesqlite.Store, string, string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	store, _, err := storesqlite.Open(ctx, filepath.Join(t.TempDir(), "nornsd.sqlite"), uuid.NewString(), now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	subjectID, runtimeID := uuid.NewString(), uuid.NewString()

	subject := domain.Subject{ID: subjectID, DirectoryName: subjectID + "_" + now.Format("20060102T150405Z")}
	instruction := "test"
	if err = store.CreateSubject(ctx, subject, &instruction, runtimeID, now); err != nil {
		t.Fatal(err)
	}
	return store, subjectID, runtimeID
}
