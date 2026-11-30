package app

import (
	"context"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/hive/pipeline"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
	"github.com/colonyops/hive/internal/hive/pipeline/jobs"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
)

// JobService persists jobs and implements jobs.Recorder for background work.
type JobService struct {
	jobs *pipeline.Jobs
}

func newJobService(store *stores.JobStore, bus *events.Bus, logger zerolog.Logger) *JobService {
	return &JobService{jobs: pipeline.NewJobs(store, bus, logger)}
}

func (s *JobService) CancelCommand(ctx context.Context, commandID int64) error {
	return fromRefusal(s.jobs.CancelCommand(ctx, commandID))
}

// List defaults limits outside 1..1000 to 200.
func (s *JobService) List(ctx context.Context, before int64, limit int) ([]jobs.Job, error) {
	return fromRefusal1(s.jobs.List(ctx, before, limit))
}

// ListActive returns non-terminal jobs plus terminal jobs completed within
// the lingering window, so a just-finished run stays visible briefly.
func (s *JobService) ListActive(ctx context.Context) ([]jobs.Job, error) {
	return fromRefusal1(s.jobs.ListActive(ctx))
}

// Persistence failures are logged and return zero.
func (s *JobService) Begin(ctx context.Context, label, actionID, target string) int64 {
	return s.jobs.Begin(ctx, label, actionID, target)
}

// Running links the job to its output command. A zero job ID is a no-op.
func (s *JobService) Running(ctx context.Context, id int64, commandID int64) {
	s.jobs.Running(ctx, id, commandID)
}

// Missing jobs and lookup failures return zero; failures are logged.
func (s *JobService) Resume(ctx context.Context, commandID int64) int64 {
	return s.jobs.Resume(ctx, commandID)
}

// A zero ID is a no-op.
func (s *JobService) Done(ctx context.Context, id int64) {
	s.jobs.Done(ctx, id)
}

// A zero ID is a no-op.
func (s *JobService) Fail(ctx context.Context, id int64, reason string) {
	s.jobs.Fail(ctx, id, reason)
}

// A zero ID is a no-op.
func (s *JobService) Cancel(ctx context.Context, id int64, reason string) {
	s.jobs.Cancel(ctx, id, reason)
}

// Track starts fn asynchronously on a context detached from caller
// cancellation. Persistence failures do not stop fn.
//
// Do not call Track inside Stores.WithinTx: context.WithoutCancel preserves
// transaction values, which must not cross into Track's goroutine.
func (s *JobService) Track(ctx context.Context, label, actionID, target string, fn func(context.Context) error) int64 {
	return s.jobs.Track(ctx, label, actionID, target, fn)
}

func (s *JobService) setCommandCanceller(cancel func(int64) bool) { s.jobs.SetCommandCanceller(cancel) }
