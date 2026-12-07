package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Ghr07h/norns/norns/internal/domain"
	"gopkg.in/yaml.v3"
)

func TestCognitionMetaPersistsAcrossOriginsAndGraphViews(t *testing.T) {
	ctx := context.Background()
	s, _, root := protocolWorkspace(t)
	exp := addExplorationForTest(t, s, root, "Geometry")
	encoded := `{"type":"theorem","scope":"geometry","empty":"","note":"</script><img src=x onerror=alert(1)>"}`
	want := map[string]string{"type": "theorem", "scope": "geometry", "empty": "", "note": "</script><img src=x onerror=alert(1)>"}
	ids := map[string]bool{}
	var derivedID string
	for _, req := range []AddCognitionRequest{
		{Title: "Global", Content: "Global assertion", Origin: "user", Meta: &encoded},
		{Title: "Hint", Content: "Exploration assertion", Origin: "user", ExplorationID: &exp, Meta: &encoded},
		{Title: "Theorem", Content: "Derived with evidence", Origin: "exploration", ExplorationID: &exp, Meta: &encoded},
	} {
		r, err := s.AddCognition(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		ids[resultID(t, r)] = true
		if req.Origin == "exploration" {
			derivedID = resultID(t, r)
		}
		if !reflect.DeepEqual(r.Data.(map[string]any)["meta"], want) {
			t.Fatal("creation result lost metadata")
		}
	}
	db, err := sql.Open("sqlite", s.Paths.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var initMeta string
	if err := db.QueryRow(`SELECT meta FROM cognitions WHERE id=?`, root).Scan(&initMeta); err != nil || initMeta != "{}" {
		t.Fatalf("Task-init must default to empty metadata: %q %v", initMeta, err)
	}
	for id := range ids {
		var stored string
		var meta map[string]string
		if err := db.QueryRow(`SELECT meta FROM cognitions WHERE id=?`, id).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(stored), &meta); err != nil || !reflect.DeepEqual(meta, want) {
			t.Fatalf("stored metadata changed: %s %v", stored, err)
		}
	}
	for _, format := range []ViewFormat{ViewJSON, ViewYAML, ViewMarkdown} {
		for _, name := range []string{"status", "trace"} {
			t.Run(name+"/"+string(format), func(t *testing.T) {
				var content []byte
				var err error
				graphKey := "graph"
				if name == "status" {
					content, _, err = s.StatusView(ctx, nil, format)
				} else {
					content, _, err = s.TraceView(ctx, exp, format)
					graphKey = "related_subgraph"
				}
				if err != nil {
					t.Fatal(err)
				}
				if format == ViewMarkdown {
					encoded, _ := json.MarshalIndent(want, "", "  ")
					if strings.Count(string(content), "**Meta**") != 1 || !strings.Contains(string(content), "```json\n"+string(encoded)+"\n```") {
						t.Fatalf("Markdown lost graph metadata or expanded user metadata: %s", content)
					}
					return
				}
				var view map[string]any
				if format == ViewJSON {
					err = json.Unmarshal(content, &view)
				} else {
					err = yaml.Unmarshal(content, &view)
				}
				if err != nil {
					t.Fatal(err)
				}
				graph := view[graphKey].(map[string]any)
				found := false
				for _, item := range graph["cognitions"].([]any) {
					cog := item.(map[string]any)
					if cog["id"] == derivedID {
						found = true
						meta, ok := cog["meta"].(map[string]any)
						if !ok || len(meta) != len(want) {
							t.Fatalf("graph lost metadata: %#v", cog)
						}
						for key, value := range want {
							if meta[key] != value {
								t.Fatalf("metadata %s changed: %#v", key, cog)
							}
						}
					} else if _, exists := cog["meta"]; exists {
						t.Fatalf("empty metadata must be omitted: %#v", cog)
					}
				}
				if !found {
					t.Fatal("graph omitted the derived cognition")
				}
				hints := append([]any{}, view["global_hints"].([]any)...)
				for _, item := range graph["explorations"].([]any) {
					if items, ok := item.(map[string]any)["hints"].([]any); ok {
						hints = append(hints, items...)
					}
				}
				if len(hints) != 2 {
					t.Fatalf("user hint membership changed: %#v", hints)
				}
				for _, item := range hints {
					if len(item.(map[string]any)) != 3 {
						t.Fatalf("user hint projection expanded: %#v", item)
					}
				}
			})
		}
	}
	visual, err := s.VisualView(ctx, false, "en")
	if err != nil {
		t.Fatal(err)
	}
	html, err := os.ReadFile(filepath.Join(s.Paths.Root, visual.Data.(map[string]any)["path"].(string)))
	if err != nil {
		t.Fatal(err)
	}
	page := string(html)
	if strings.Contains(page, want["note"]) {
		t.Fatal("metadata broke out of the embedded JSON script")
	}
	start := strings.Index(page, `<script type="application/json" id="norns-data">`)
	if start < 0 {
		t.Fatal("Visual omitted its data")
	}
	data := page[start+len(`<script type="application/json" id="norns-data">`):]
	data = data[:strings.Index(data, "</script>")]
	var payload visualModel
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		t.Fatal(err)
	}
	for _, cog := range payload.Cognitions {
		if ids[cog.ID] {
			if !reflect.DeepEqual(cog.Meta, want) {
				t.Fatalf("Visual lost metadata for %s", cog.ID)
			}
			delete(ids, cog.ID)
		}
	}
	if len(ids) != 0 {
		t.Fatal("Visual omitted cognitions with metadata")
	}
}

func TestGraphCognitionMetaOmissionAndTraceScope(t *testing.T) {
	taskID, expID, otherExpID := "task_1", "exp_1", "exp_2"
	rootID := "cog_1"
	all := loaded{
		Tasks: []domain.Task{{ID: taskID, Status: "open"}},
		Cognitions: []domain.Cognition{
			{ID: rootID, TaskID: &taskID, Origin: "task", OriginRef: &taskID, Meta: map[string]string{"type": "initial"}},
			{ID: "cog_2", TaskID: &taskID, Origin: "exploration", OriginRef: &expID, OriginExplorationID: &expID},
			{ID: "cog_3", TaskID: &taskID, Origin: "exploration", OriginRef: &expID, OriginExplorationID: &expID, Meta: map[string]string{}},
			{ID: "cog_4", TaskID: &taskID, Origin: "exploration", OriginRef: &otherExpID, OriginExplorationID: &otherExpID, Meta: map[string]string{"type": "unrelated"}},
		},
		Explorations: []domain.Exploration{
			{ID: expID, TaskID: taskID, Sources: []string{rootID}},
			{ID: otherExpID, TaskID: taskID, Sources: []string{rootID}},
		},
	}
	for i := range all.Cognitions {
		all.Cognitions[i].CreatedAt = "2026-12-07T00:00:00Z"
	}
	status, err := buildStatus(all, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	trace, err := buildTrace(all, expID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Graph.Cognitions) != 4 || len(trace.Related.Cognitions) != 3 {
		t.Fatal("metadata changed graph membership")
	}
	for _, tc := range []struct {
		name  string
		graph graphProjection
	}{
		{"Status", status.Graph},
		{"Trace", trace.Related},
	} {
		for _, format := range []ViewFormat{ViewJSON, ViewYAML} {
			t.Run(tc.name+"/"+string(format), func(t *testing.T) {
				content, err := encodeView(tc.graph, format, tc.name, all)
				if err != nil {
					t.Fatal(err)
				}
				var graph struct {
					Cognitions []map[string]any `json:"cognitions" yaml:"cognitions"`
				}
				if err := yaml.Unmarshal(content, &graph); err != nil {
					t.Fatal(err)
				}
				for _, cog := range graph.Cognitions {
					meta, exists := cog["meta"]
					switch cog["id"] {
					case rootID:
						if !exists || meta.(map[string]any)["type"] != "initial" {
							t.Fatalf("Task-init lost metadata: %#v", cog)
						}
					case "cog_2", "cog_3":
						if exists {
							t.Fatalf("nil or empty metadata must be omitted: %#v", cog)
						}
					case "cog_4":
						if tc.name == "Trace" {
							t.Fatal("metadata expanded Trace to an unrelated branch")
						}
					}
				}
			})
		}
	}
}

func TestInvalidCognitionMetaDoesNotAppendHint(t *testing.T) {
	s, _, root := protocolWorkspace(t)
	exp := addExplorationForTest(t, s, root, "A")
	for _, encoded := range []string{"", "null", "[]", `{"type":null}`, `{"type":1}`, `{"type":{}}`} {
		_, err := s.AddCognition(context.Background(), AddCognitionRequest{Title: "Invalid", Content: "Must not persist", Origin: "user", ExplorationID: &exp, Meta: &encoded})
		if errorCode(err) != "INVALID_ARGUMENT" {
			t.Fatalf("wrong error for %q: %v", encoded, err)
		}
	}
	view := decodeStatus(t, s, nil)
	if len(view.Graph.Cognitions) != 1 || len(view.Graph.Explorations[0].Hints) != 0 {
		t.Fatal("invalid metadata partially wrote a Cognition or hint")
	}
}

func TestPersistedCognitionMetaRejectsCorruption(t *testing.T) {
	for _, encoded := range []string{"{", "null", "[]", `{"type":null}`, `{"type":1}`} {
		t.Run(encoded, func(t *testing.T) {
			s, _, root := protocolWorkspace(t)
			db, err := sql.Open("sqlite", s.Paths.Database)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`PRAGMA ignore_check_constraints=ON`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE cognitions SET meta=? WHERE id=?`, encoded, root); err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.StatusView(context.Background(), nil, ViewJSON); errorCode(err) != "WORKSPACE_STATE_UNTRUSTED" {
				t.Fatalf("metadata corruption was not rejected: %v", err)
			}
		})
	}
}
