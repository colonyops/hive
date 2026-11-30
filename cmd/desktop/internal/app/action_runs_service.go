package app

import (
	"context"

	"github.com/colonyops/hive/internal/hive/pipeline"
)

// ActionRunsService reads what output commands did: the run history and the
// log each attempt wrote. Terminal-target actions have no durable command and
// so no run here. pipeline.ActionRuns does the work.
type ActionRunsService struct {
	runs *pipeline.ActionRuns
}

func newActionRunsService(runs *pipeline.ActionRuns) *ActionRunsService {
	return &ActionRunsService{runs: runs}
}

type ActionRunSummary struct {
	ID         int64  `json:"id"`
	ActionID   string `json:"actionId"`
	Label      string `json:"label"`
	Type       string `json:"type,omitempty"`
	Status     string `json:"status"`
	Attempts   int64  `json:"attempts"`
	Lane       string `json:"lane"`
	Rerun      bool   `json:"rerun"`
	Key        string `json:"key"`
	CreatedAt  int64  `json:"createdAt"`
	StartedAt  int64  `json:"startedAt,omitempty"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
	Error      string `json:"error,omitempty"`
	ProfileID  string `json:"profileId,omitempty"`
	ItemID     int64  `json:"itemId,omitempty"`
	ItemTitle  string `json:"itemTitle,omitempty"`
}

type ActionRunLogLine struct {
	ID      int64  `json:"id"`
	Attempt int64  `json:"attempt"`
	Stream  string `json:"stream"`
	Text    string `json:"text"`
	At      int64  `json:"at"`
}

// ActionRunLogPage is one read of a run's log. NextAfterID is what the next
// read passes to continue; More reports lines past this page.
type ActionRunLogPage struct {
	Lines       []ActionRunLogLine `json:"lines"`
	NextAfterID int64              `json:"nextAfterId"`
	More        bool               `json:"more"`
}

// List returns runs newest first, before the given run id (zero for the
// newest). Limits outside 1..500 default to 100.
func (s *ActionRunsService) List(ctx context.Context, beforeID int64, limit int) ([]ActionRunSummary, error) {
	runs, err := s.runs.List(ctx, beforeID, limit)
	if err != nil {
		return nil, fromRefusal(err)
	}
	out := make([]ActionRunSummary, 0, len(runs))
	for _, run := range runs {
		out = append(out, ActionRunSummary(run))
	}
	return out, nil
}

func (s *ActionRunsService) Get(ctx context.Context, commandID int64) (ActionRunSummary, error) {
	run, err := s.runs.Get(ctx, commandID)
	return ActionRunSummary(run), fromRefusal(err)
}

// Log reads lines after afterID, oldest first.
func (s *ActionRunsService) Log(ctx context.Context, commandID, afterID int64, limit int) (ActionRunLogPage, error) {
	page, err := s.runs.Log(ctx, commandID, afterID, limit)
	return logPage(page), fromRefusal(err)
}

// Tail reads the last lines of a run's log, for a reader that wants where it
// ended rather than where it began.
func (s *ActionRunsService) Tail(ctx context.Context, commandID int64, lines int) (ActionRunLogPage, error) {
	page, err := s.runs.Tail(ctx, commandID, lines)
	return logPage(page), fromRefusal(err)
}

func logPage(p pipeline.ActionRunLogPage) ActionRunLogPage {
	out := ActionRunLogPage{Lines: make([]ActionRunLogLine, 0, len(p.Lines)), NextAfterID: p.NextAfterID, More: p.More}
	for _, line := range p.Lines {
		out.Lines = append(out.Lines, ActionRunLogLine(line))
	}
	return out
}
