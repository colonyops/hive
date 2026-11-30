package app

import (
	"context"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/hive/pipeline"
	"github.com/colonyops/hive/internal/hive/pipeline/activity"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
)

// ActivityService validates and persists activity events and implements the
// fire-and-forget activity.Recorder port. Validation stays here because data
// stores must not import activity's enums.
type ActivityService struct {
	activity *pipeline.Activity
}

func newActivityService(store *stores.ActivityEventStore, bus *events.Bus, logger zerolog.Logger) *ActivityService {
	return &ActivityService{activity: pipeline.NewActivity(store, bus, logger)}
}

// List returns up to limit events with id < before, newest first. Pass
// before <= 0 to start from the most recent event.
func (s *ActivityService) List(ctx context.Context, before int64, limit int) ([]activity.Event, error) {
	return fromRefusal1(s.activity.List(ctx, before, limit))
}

// Append returns validation and persistence errors. Backend emitters that
// cannot fail use Record.
func (s *ActivityService) Append(ctx context.Context, e activity.Event) (activity.Event, error) {
	return fromRefusal1(s.activity.Append(ctx, e))
}

// Record implements activity.Recorder: an emit site should never fail or
// block because the audit log couldn't be written, so a persistence failure
// is logged and swallowed rather than returned.
func (s *ActivityService) Record(ctx context.Context, e activity.Event) {
	s.activity.Record(ctx, e)
}
