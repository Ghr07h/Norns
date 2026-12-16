package app

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Ghr07h/norns/norns/internal/domain"
)

// Progress queries use one validated read snapshot and one observation time.
type Progress struct {
	TaskID  string `json:"task_id"`
	AsOf    string `json:"as_of"`
	Since   string `json:"since"`
	Seconds int64  `json:"seconds"`
}

type NewCognition struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Origin    string `json:"origin"`
	CreatedAt string `json:"created_at"`
}

type NewCognitions struct {
	Progress
	Cognitions []NewCognition `json:"cognitions"`
}

type NewExploration struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	AssignedAt string  `json:"assigned_at"`
	FinishedAt *string `json:"finished_at,omitempty"`
}

type NewExplorations struct {
	Progress
	Explorations []NewExploration `json:"explorations"`
}

type QuietExploration struct {
	ID                      string  `json:"id"`
	Content                 *string `json:"content,omitempty"`
	Title                   *string `json:"title,omitempty"`
	AssignedAt              string  `json:"assigned_at"`
	FinishedAt              *string `json:"finished_at,omitempty"`
	NoOutputDurationSeconds int64   `json:"no_output_duration_seconds"`
	DerivedCognitionCount   int64   `json:"derived_cognition_count,omitempty"`
}

type QuietExplorations struct {
	Progress
	RunningOnly          bool               `json:"running_only"`
	RunningExplorations  []QuietExploration `json:"running_explorations"`
	FinishedExplorations []QuietExploration `json:"finished_explorations"`
}

func (s *Service) progressRead(ctx context.Context, seconds int64, fn func(*sql.Tx, domain.Task, time.Time, time.Time) error) error {
	if seconds <= 0 || seconds > math.MaxInt64/int64(time.Second) {
		return domain.NewError("INVALID_ARGUMENT", "seconds must be a positive integer within the supported duration range")
	}
	return s.shared(ctx, func(ctx context.Context) error {
		return s.Store.Read(ctx, func(tx *sql.Tx) error {
			task, err := openTask(ctx, tx)
			if err != nil {
				return err
			}
			now := s.Clock.Now()
			return fn(tx, task, now, now.Add(-time.Duration(seconds)*time.Second))
		})
	})
}

func progressInfo(task domain.Task, now, since time.Time, seconds int64) Progress {
	return Progress{TaskID: task.ID, AsOf: domain.TimeText(now), Since: domain.TimeText(since), Seconds: seconds}
}

func inWindow(timestamp string, since, until time.Time) bool {
	t, err := domain.ParseTime(timestamp)
	return err == nil && !t.Before(since) && !t.After(until)
}

func (s *Service) NewCognitions(ctx context.Context, seconds int64) (Result, error) {
	out := NewCognitions{Cognitions: []NewCognition{}}
	err := s.progressRead(ctx, seconds, func(tx *sql.Tx, task domain.Task, now, since time.Time) error {
		out.Progress = progressInfo(task, now, since, seconds)
		cognitions, err := taskCognitions(ctx, tx, task.ID)
		if err != nil {
			return err
		}
		for _, c := range cognitions {
			if inWindow(c.CreatedAt, since, now) {
				out.Cognitions = append(out.Cognitions, NewCognition{c.ID, c.Title, c.Origin, c.CreatedAt})
			}
		}
		return nil
	})
	return Result{Data: out, Message: "New Cognitions retrieved"}, err
}

func (s *Service) NewExplorations(ctx context.Context, seconds int64) (Result, error) {
	out := NewExplorations{Explorations: []NewExploration{}}
	err := s.progressRead(ctx, seconds, func(tx *sql.Tx, task domain.Task, now, since time.Time) error {
		out.Progress = progressInfo(task, now, since, seconds)
		explorations, err := taskExplorations(ctx, tx, task.ID)
		if err != nil {
			return err
		}
		for _, e := range explorations {
			if e.AssignedAt != nil && inWindow(*e.AssignedAt, since, now) {
				out.Explorations = append(out.Explorations, NewExploration{e.ID, e.Title, *e.AssignedAt, e.FinishedAt})
			}
		}
		sort.Slice(out.Explorations, func(i, j int) bool {
			return timestampIDLess(out.Explorations[i].AssignedAt, out.Explorations[i].ID, out.Explorations[j].AssignedAt, out.Explorations[j].ID)
		})
		return nil
	})
	return Result{Data: out, Message: "New Explorations retrieved"}, err
}

func (s *Service) QuietExplorations(ctx context.Context, seconds int64, runningOnly bool) (Result, error) {
	out := QuietExplorations{RunningOnly: runningOnly, RunningExplorations: []QuietExploration{}, FinishedExplorations: []QuietExploration{}}
	err := s.progressRead(ctx, seconds, func(tx *sql.Tx, task domain.Task, now, since time.Time) error {
		out.Progress = progressInfo(task, now, since, seconds)
		cognitions, err := taskCognitions(ctx, tx, task.ID)
		if err != nil {
			return err
		}
		counts := map[string]int64{}
		latest := map[string]time.Time{}
		for _, c := range cognitions {
			if c.Origin != "exploration" || c.OriginExplorationID == nil {
				continue
			}
			id := *c.OriginExplorationID
			counts[id]++
			created, _ := domain.ParseTime(c.CreatedAt) // validated by Store.Read
			if created.After(latest[id]) {
				latest[id] = created
			}
		}
		explorations, err := taskExplorations(ctx, tx, task.ID)
		if err != nil {
			return err
		}
		for _, e := range explorations {
			if e.AssignedAt == nil || (e.Status != "running" && (runningOnly || e.Status != "finished" || e.FinishedAt == nil || !inWindow(*e.FinishedAt, since, now))) {
				continue
			}
			start, _ := domain.ParseTime(*e.AssignedAt)
			if latest[e.ID].After(start) {
				start = latest[e.ID]
			}
			end := now
			if e.Status == "finished" {
				end, _ = domain.ParseTime(*e.FinishedAt)
			}
			quiet := end.Sub(start)
			if quiet < time.Duration(seconds)*time.Second {
				continue
			}
			item := QuietExploration{ID: e.ID, AssignedAt: *e.AssignedAt, FinishedAt: e.FinishedAt, NoOutputDurationSeconds: int64(quiet / time.Second), DerivedCognitionCount: counts[e.ID]}
			if e.Status == "running" {
				content := e.Content
				item.Content = &content
				out.RunningExplorations = append(out.RunningExplorations, item)
			} else {
				title := e.Title
				item.Title = &title
				out.FinishedExplorations = append(out.FinishedExplorations, item)
			}
		}
		return nil
	})
	return Result{Data: out, Message: "Quiet Explorations retrieved"}, err
}

func taskCognitions(ctx context.Context, tx *sql.Tx, taskID string) ([]domain.Cognition, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+cognitionColumns+` FROM cognitions WHERE task_id=? OR (task_id IS NULL AND origin='user' AND origin_task_id=?)`, taskID, taskID)
	if err != nil {
		return nil, dbErr(err)
	}
	defer rows.Close()
	out := []domain.Cognition{}
	for rows.Next() {
		c, err := scanCognition(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return timestampIDLess(out[i].CreatedAt, out[i].ID, out[j].CreatedAt, out[j].ID) })
	return out, dbErr(rows.Err())
}

func taskExplorations(ctx context.Context, tx *sql.Tx, taskID string) ([]domain.Exploration, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+explorationColumns+` FROM explorations WHERE task_id=?`, taskID)
	if err != nil {
		return nil, dbErr(err)
	}
	defer rows.Close()
	out := []domain.Exploration{}
	for rows.Next() {
		e, err := scanExploration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return timestampIDLess(out[i].CreatedAt, out[i].ID, out[j].CreatedAt, out[j].ID) })
	return out, dbErr(rows.Err())
}

func timestampIDLess(firstTime, firstID, secondTime, secondID string) bool {
	first, _ := domain.ParseTime(firstTime)
	second, _ := domain.ParseTime(secondTime)
	if first.Equal(second) {
		return domain.IDLess(firstID, secondID)
	}
	return first.Before(second)
}

type MetaCognition struct {
	ID            string            `json:"id"`
	Content       string            `json:"content"`
	CreatedAt     string            `json:"created_at"`
	Meta          map[string]string `json:"meta"`
	ExplorationID *string           `json:"exploration_id"`
}

type MetaCognitions struct {
	TaskID     string          `json:"task_id"`
	Cognitions []MetaCognition `json:"cognitions"`
}

func (s *Service) CognitionsByMeta(ctx context.Context, keys, matches []string) (Result, error) {
	if (len(keys) == 0) == (len(matches) == 0) {
		return Result{}, domain.NewError("INVALID_ARGUMENT", "specify either key or match filters, but not both")
	}
	for _, key := range keys {
		if key == "" {
			return Result{}, domain.NewError("INVALID_ARGUMENT", "meta key must not be empty")
		}
	}
	pairs := make([][2]string, 0, len(matches))
	for _, match := range matches {
		key, value, ok := strings.Cut(match, "=")
		if !ok || key == "" {
			return Result{}, domain.NewError("INVALID_ARGUMENT", "match must have the form KEY=VALUE with a nonempty key")
		}
		pairs = append(pairs, [2]string{key, value})
	}
	out := MetaCognitions{Cognitions: []MetaCognition{}}
	err := s.shared(ctx, func(ctx context.Context) error {
		return s.Store.Read(ctx, func(tx *sql.Tx) error {
			task, err := openTask(ctx, tx)
			if err != nil {
				return err
			}
			out.TaskID = task.ID
			cognitions, err := taskCognitions(ctx, tx, task.ID)
			if err != nil {
				return err
			}
			for _, c := range cognitions {
				if metaMatches(c.Meta, keys, pairs) {
					out.Cognitions = append(out.Cognitions, MetaCognition{c.ID, c.Content, c.CreatedAt, c.Meta, c.OriginExplorationID})
				}
			}
			return nil
		})
	})
	return Result{Data: out, Message: "Cognitions filtered by meta"}, err
}

func metaMatches(meta map[string]string, keys []string, pairs [][2]string) bool {
	for _, key := range keys {
		if _, exists := meta[key]; !exists {
			return false
		}
	}
	for _, pair := range pairs {
		if value, exists := meta[pair[0]]; !exists || value != pair[1] {
			return false
		}
	}
	return true
}
