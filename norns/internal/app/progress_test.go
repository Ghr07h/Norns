package app

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestGetDownstreamSummariesAcrossTasks(t *testing.T) {
	ctx := context.Background()
	s, _, root := protocolWorkspace(t)
	exp := addExplorationForTest(t, s, root, "Original")
	hint := addUserHint(t, s, exp, false)
	derived := addFinding(t, s, exp)
	// Numeric IDs must sort numerically, and user hints must not become outputs.
	for range 10 {
		addFinding(t, s, exp)
	}
	if _, err := s.CloseTask(ctx, "succeeded", "Done"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenTask(ctx, OpenTaskRequest{Purpose: "Continue", Concurrency: 2}); err != nil {
		t.Fatal(err)
	}
	next, err := s.AddExploration(ctx, AddExplorationRequest{Title: "Follow up", Content: "Use evidence", Sources: []string{derived, hint}})
	if err != nil {
		t.Fatal(err)
	}
	e, err := s.GetExploration(ctx, exp)
	if err != nil {
		t.Fatal(err)
	}
	detail := e.Data.(ExplorationDetail)
	if len(detail.DerivedCognitions) != 11 || detail.DerivedCognitions[0].ID != derived {
		t.Fatalf("incorrect derived list: %#v", detail)
	}
	for i, c := range detail.DerivedCognitions {
		if c.ID == hint || c.Title != "Finding" || (i > 0 && !timestampIDLess("", detail.DerivedCognitions[i-1].ID, "", c.ID)) {
			t.Fatalf("hints mixed with derived outputs or unstable order: %#v", detail.DerivedCognitions)
		}
	}
	for _, cog := range []string{derived, hint} {
		result, err := s.GetCognition(ctx, cog)
		if err != nil {
			t.Fatal(err)
		}
		want := []EntitySummary{{ID: resultID(t, next), Title: "Follow up"}}
		if !reflect.DeepEqual(result.Data.(CognitionDetail).DownstreamExplorations, want) {
			t.Fatalf("cross-Task consumer missing: %#v", result.Data)
		}
	}
	result, err := s.GetExploration(ctx, resultID(t, next))
	if err != nil || result.Data.(ExplorationDetail).DerivedCognitions == nil || len(result.Data.(ExplorationDetail).DerivedCognitions) != 0 {
		t.Fatalf("empty derived list: %#v %v", result, err)
	}
}

func TestProgressTaskScopeAndMetaWorkspaceScope(t *testing.T) {
	ctx := context.Background()
	s, oldTask, root := protocolWorkspace(t)
	meta := `{"type":"evidence","scope":"web","a.b":"x=y","empty":""}`
	addGlobal := func() string {
		t.Helper()
		r, err := s.AddCognition(ctx, AddCognitionRequest{Title: "Global", Content: "User assertion", Origin: "user", Meta: &meta})
		if err != nil {
			t.Fatal(err)
		}
		return resultID(t, r)
	}
	oldGlobal := addGlobal()
	oldExp := addExplorationForTest(t, s, root, "Old")
	oldFinding, err := s.AddCognition(ctx, AddCognitionRequest{Title: "Old finding", Content: "Historical evidence", Origin: "exploration", ExplorationID: &oldExp, Meta: &meta})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AssignExploration(ctx, oldExp, "old-agent", "output://old"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseTask(ctx, "cancelled", "Next task"); err != nil {
		t.Fatal(err)
	}
	opened, err := s.OpenTask(ctx, OpenTaskRequest{Purpose: "Continue", Concurrency: 1})
	if err != nil {
		t.Fatal(err)
	}
	task := resultID(t, opened)
	global := addGlobal()
	// A current-Task hint can reference an Exploration from a previous Task.
	hintResult, err := s.AddCognition(ctx, AddCognitionRequest{Title: "Hint", Content: "Current hint to old exploration", Origin: "user", ExplorationID: &oldExp, Meta: &meta})
	if err != nil {
		t.Fatal(err)
	}
	hint := resultID(t, hintResult)
	newExp := addExplorationForTest(t, s, root, "New")
	if _, err := s.AssignExploration(ctx, newExp, "agent", "output://new"); err != nil {
		t.Fatal(err)
	}
	derived := addFinding(t, s, newExp)
	checkBefore, _ := s.CheckWorkspace(ctx)
	result, err := s.NewCognitions(ctx, 600)
	if err != nil {
		t.Fatal(err)
	}
	cogs := result.Data.(NewCognitions)
	if cogs.TaskID != task || task == oldTask || len(cogs.Cognitions) != 3 || cogs.Cognitions[0].ID != global || cogs.Cognitions[1].ID != hint || cogs.Cognitions[2].ID != derived {
		t.Fatalf("incorrect current Task Cognitions (old=%s): %#v", oldGlobal, cogs)
	}
	result, err = s.NewExplorations(ctx, 600)
	if err != nil || len(result.Data.(NewExplorations).Explorations) != 1 || result.Data.(NewExplorations).Explorations[0].ID != newExp {
		t.Fatalf("historical assignment leaked: %#v %v", result.Data, err)
	}
	for _, filters := range []struct{ keys, matches []string }{
		{keys: []string{"type", "scope", "empty"}},
		{matches: []string{"type=evidence", "scope=web", "a.b=x=y", "empty="}},
	} {
		result, err := s.CognitionsByMeta(ctx, filters.keys, filters.matches)
		if err != nil {
			t.Fatal(err)
		}
		items := result.Data.(MetaCognitions)
		if len(items.Cognitions) != 4 || items.Cognitions[0].ID != oldGlobal || items.Cognitions[1].ID != resultID(t, oldFinding) || value(items.Cognitions[1].ExplorationID) != oldExp || items.Cognitions[2].ID != global || items.Cognitions[2].ExplorationID != nil || items.Cognitions[3].ID != hint || value(items.Cognitions[3].ExplorationID) != oldExp {
			t.Fatalf("incorrect meta results: %#v", items)
		}
		encoded, _ := json.Marshal(items.Cognitions[0])
		var fields map[string]any
		_ = json.Unmarshal(encoded, &fields)
		if len(fields) != 5 || fields["content"] != "User assertion" || fields["exploration_id"] != nil || fields["created_at"] == "" || fields["meta"] == nil {
			t.Fatalf("incorrect Meta result fields: %s", encoded)
		}
	}
	for _, matches := range [][]string{{"missing="}, {"type=evidence", "scope=other"}, {"type=evidence", "type=other"}} {
		result, err := s.CognitionsByMeta(ctx, nil, matches)
		if err != nil || len(result.Data.(MetaCognitions).Cognitions) != 0 {
			t.Fatalf("AND filter not applied: %#v %v", result, err)
		}
	}
	checkAfter, _ := s.CheckWorkspace(ctx)
	if !reflect.DeepEqual(checkBefore.Data, checkAfter.Data) {
		t.Fatal("queries changed protocol state")
	}
	if entries, err := os.ReadDir(s.Paths.View); !os.IsNotExist(err) && (err != nil || len(entries) != 0) {
		t.Fatalf("queries published Views: %v %v", entries, err)
	}
	if _, err := s.CloseTask(ctx, "cancelled", "Done"); err != nil {
		t.Fatal(err)
	}
	result, err = s.CognitionsByMeta(ctx, nil, []string{"type=evidence"})
	if err != nil || len(result.Data.(MetaCognitions).Cognitions) != 4 {
		t.Fatalf("historical meta query without Open Task: %#v %v", result, err)
	}
}

func TestMetaEmptyWorkspaceWithoutOpenTask(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	if _, err := s.CognitionsByMeta(ctx, []string{"type"}, nil); errorCode(err) != "WORKSPACE_NOT_INITIALIZED" {
		t.Fatalf("query must not initialize Workspace: %v", err)
	}
	if _, err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	result, err := s.CognitionsByMeta(ctx, []string{"type"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(result.Data)
	if err != nil || string(encoded) != `{"cognitions":[]}` {
		t.Fatalf("empty Workspace meta result: %s %v", encoded, err)
	}
}

func TestQuietExplorationsExecutionWindowAndOutputFields(t *testing.T) {
	ctx := context.Background()
	s, _, root := protocolWorkspace(t)
	clock := s.Clock.(*testClock)
	makeExp := func(title string, assign bool) string {
		t.Helper()
		id := addExplorationForTest(t, s, root, title)
		if assign {
			if _, err := s.AssignExploration(ctx, id, title, "output://"+title); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	finish := func(id string) {
		t.Helper()
		if _, err := s.FinishExploration(ctx, id, "cancelled", "End"); err != nil {
			t.Fatal(err)
		}
	}
	oldFinished := makeExp("Old finished", true)
	running := makeExp("Never produced", true)
	productive := makeExp("Produced then quiet", true)
	hinted := makeExp("Hint only", true)
	recentFinished := makeExp("Recent finished", true)
	shortFinished := makeExp("Short finished", false)
	fresh := makeExp("Fresh assignment", false)
	makeExp("Todo", false)
	cancelledTodo := makeExp("Cancelled todo", false)
	finish(cancelledTodo)
	addFinding(t, s, productive)
	addFinding(t, s, recentFinished)
	clock.Advance(1200 * time.Second)
	finish(oldFinished)
	clock.Advance(600 * time.Second)
	addFinding(t, s, productive)
	if _, err := s.AssignExploration(ctx, shortFinished, "short", "output://short"); err != nil {
		t.Fatal(err)
	}
	clock.Advance(600 * time.Second)
	finish(recentFinished)
	finish(shortFinished)
	clock.Advance(400 * time.Second)
	if _, err := s.AssignExploration(ctx, fresh, "fresh", "output://fresh"); err != nil {
		t.Fatal(err)
	}
	clock.Advance(200 * time.Second)
	addUserHint(t, s, hinted, false)
	result, err := s.QuietExplorations(ctx, 1200, false)
	if err != nil {
		t.Fatal(err)
	}
	quiet := result.Data.(QuietExplorations)
	if len(quiet.RunningExplorations) != 3 || len(quiet.FinishedExplorations) != 1 || quiet.RunningExplorations[0].ID != running || quiet.RunningExplorations[1].ID != productive || quiet.RunningExplorations[2].ID != hinted || quiet.FinishedExplorations[0].ID != recentFinished {
		t.Fatalf("incorrect quiet selection: %#v", quiet)
	}
	if quiet.RunningExplorations[0].NoOutputDurationSeconds != 3000 || quiet.RunningExplorations[1].NoOutputDurationSeconds != 1200 || quiet.RunningExplorations[1].DerivedCognitionCount != 2 || quiet.FinishedExplorations[0].NoOutputDurationSeconds != 2400 {
		t.Fatalf("incorrect quiet duration/count: %#v", quiet)
	}
	for _, group := range [][]QuietExploration{quiet.RunningExplorations, quiet.FinishedExplorations} {
		for _, item := range group {
			encoded, _ := json.Marshal(item)
			var fields map[string]any
			_ = json.Unmarshal(encoded, &fields)
			if _, ok := fields["derived_cognition_count"]; ok != (item.DerivedCognitionCount > 0) {
				t.Fatalf("zero count not omitted: %s", encoded)
			}
			if (fields["content"] != nil) != (item.FinishedAt == nil) || (fields["title"] != nil) != (item.FinishedAt != nil) || fields["assigned_at"] == "" {
				t.Fatalf("incorrect per-status fields: %s", encoded)
			}
		}
	}
	result, err = s.QuietExplorations(ctx, 1200, true)
	if err != nil || len(result.Data.(QuietExplorations).FinishedExplorations) != 0 || len(result.Data.(QuietExplorations).RunningExplorations) != 3 {
		t.Fatalf("running-only ignored: %#v %v", result, err)
	}
}

func TestNewExplorationsCreationWindowAcrossStates(t *testing.T) {
	ctx := context.Background()
	s, _, root := protocolWorkspace(t)
	clock := s.Clock.(*testClock)
	old := addExplorationForTest(t, s, root, "Old creation, recent assignment")
	clock.Advance(time.Nanosecond)
	todo := addExplorationForTest(t, s, root, "Boundary todo")
	clock.Advance(time.Second)
	running := addExplorationForTest(t, s, root, "Running")
	finished := addExplorationForTest(t, s, root, "Finished")
	cancelled := addExplorationForTest(t, s, root, "Cancelled todo")
	// Assignment order differs from creation order.
	for _, id := range []string{finished, running} {
		if _, err := s.AssignExploration(ctx, id, id, "output://"+id); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{finished, cancelled} {
		if _, err := s.FinishExploration(ctx, id, "cancelled", "Done"); err != nil {
			t.Fatal(err)
		}
	}
	clock.Advance(1799 * time.Second)
	if _, err := s.AssignExploration(ctx, old, "late", "output://late"); err != nil {
		t.Fatal(err)
	}
	result, err := s.NewExplorations(ctx, 1800)
	if err != nil {
		t.Fatal(err)
	}
	items := result.Data.(NewExplorations).Explorations
	want := []string{todo, running, finished, cancelled}
	if len(items) != len(want) {
		t.Fatalf("incorrect creation window: %#v", items)
	}
	for i, item := range items {
		if item.ID != want[i] || item.CreatedAt == "" {
			t.Fatalf("incorrect creation order/timestamp: %#v", items)
		}
	}
	if items[0].AssignedAt != nil || items[1].AssignedAt == nil || items[2].FinishedAt == nil || items[3].AssignedAt != nil || items[3].FinishedAt == nil {
		t.Fatalf("incorrect execution timestamps: %#v", items)
	}
	encoded, _ := json.Marshal(items[0])
	var fields map[string]any
	_ = json.Unmarshal(encoded, &fields)
	if len(fields) != 3 || fields["created_at"] == nil {
		t.Fatalf("Todo must have creation time and omit execution timestamps: %s", encoded)
	}
	clock.Advance(time.Nanosecond)
	result, err = s.NewExplorations(ctx, 1800)
	if err != nil || len(result.Data.(NewExplorations).Explorations) != 3 || result.Data.(NewExplorations).Explorations[0].ID != running {
		t.Fatalf("fractional creation boundary: %#v %v", result, err)
	}
}

func TestProgressValidationAndFractionalBoundaries(t *testing.T) {
	ctx := context.Background()
	s, _, _ := protocolWorkspace(t)
	clock := s.Clock.(*testClock)
	clock.Advance(600*time.Second + time.Nanosecond)
	result, err := s.NewCognitions(ctx, 600)
	if err != nil || len(result.Data.(NewCognitions).Cognitions) != 0 {
		t.Fatalf("fractional boundary: %#v %v", result, err)
	}
	for _, seconds := range []int64{0, -1, math.MaxInt64} {
		for _, query := range []func(context.Context, int64) (Result, error){s.NewCognitions, s.NewExplorations, func(ctx context.Context, n int64) (Result, error) { return s.QuietExplorations(ctx, n, false) }} {
			if _, err := query(ctx, seconds); errorCode(err) != "INVALID_ARGUMENT" {
				t.Fatalf("invalid duration accepted: %d %v", seconds, err)
			}
		}
	}
	for _, filters := range []struct{ keys, matches []string }{{}, {keys: []string{"type"}, matches: []string{"type=x"}}, {keys: []string{""}}, {matches: []string{"type"}}, {matches: []string{"=x"}}} {
		if _, err := s.CognitionsByMeta(ctx, filters.keys, filters.matches); errorCode(err) != "INVALID_ARGUMENT" {
			t.Fatalf("invalid meta filter accepted: %#v %v", filters, err)
		}
	}
	if _, err := s.CloseTask(ctx, "cancelled", "Done"); err != nil {
		t.Fatal(err)
	}
	for _, query := range []func() (Result, error){
		func() (Result, error) { return s.NewCognitions(ctx, 600) },
		func() (Result, error) { return s.NewExplorations(ctx, 600) },
		func() (Result, error) { return s.QuietExplorations(ctx, 1200, false) },
	} {
		if _, err := query(); errorCode(err) != "NO_OPEN_TASK" {
			t.Fatalf("query without open Task accepted: %v", err)
		}
	}
}
