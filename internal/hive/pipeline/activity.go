package pipeline

import (
	"context"

	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/hive/pipeline/activity"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
)

const (
	activityDefaultListLimit = 200
	activityMaxListLimit     = 1000
)

// Activity validates and persists activity events and implements the
// fire-and-forget activity.Recorder port. Validation stays here because data
// stores must not import activity's enums.
type Activity struct {
	store  *stores.ActivityEventStore
	events *events.Bus
	log    zerolog.Logger
}

func NewActivity(store *stores.ActivityEventStore, bus *events.Bus, logger zerolog.Logger) *Activity {
	return &Activity{store: store, events: bus, log: logger}
}

// List returns up to limit events with id < before, newest first. Pass
// before <= 0 to start from the most recent event.
func (s *Activity) List(ctx context.Context, before int64, limit int) ([]activity.Event, error) {
	if limit <= 0 || limit > activityMaxListLimit {
		limit = activityDefaultListLimit
	}
	rows, err := s.store.List(ctx, before, limit)
	if err != nil {
		return nil, refusal.Wrap(err, ops.KindInternal, "listing activity events")
	}
	out := make([]activity.Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, activityEventFromStore(row))
	}
	return out, nil
}

// Append returns validation and persistence errors. Backend emitters that
// cannot fail use Record.
func (s *Activity) Append(ctx context.Context, e activity.Event) (activity.Event, error) {
	if e.Title == "" {
		return activity.Event{}, refusal.Errorf(ops.KindInvalid, "activity event requires a title")
	}
	if e.Category == "" {
		e.Category = activity.CategorySystem
	}
	if e.Severity == "" {
		e.Severity = activity.SeverityInfo
	}
	if !e.Category.IsValid() {
		return activity.Event{}, refusal.Errorf(ops.KindInvalid, "invalid activity category %q", e.Category)
	}
	if !e.Severity.IsValid() {
		return activity.Event{}, refusal.Errorf(ops.KindInvalid, "invalid activity severity %q", e.Severity)
	}

	stored, err := s.store.Append(ctx, stores.ActivityEventCreate{
		Category: e.Category.String(),
		Severity: e.Severity.String(),
		Title:    e.Title,
		Body:     e.Body,
		Source:   e.Source,
		Metadata: e.Metadata,
	})
	if err != nil {
		return activity.Event{}, refusal.Wrap(err, ops.KindInternal, "recording an activity event")
	}
	s.events.Publish(ctx, events.ActivityAppended{ID: stored.ID})
	return activityEventFromStore(stored), nil
}

// Record implements activity.Recorder: an emit site should never fail or
// block because the audit log couldn't be written, so a persistence failure
// is logged and swallowed rather than returned.
func (s *Activity) Record(ctx context.Context, e activity.Event) {
	if _, err := s.Append(ctx, e); err != nil {
		s.log.Warn().Ctx(ctx).Err(err).Str("title", e.Title).Msg("recording activity event failed")
	}
}

func activityEventFromStore(row stores.ActivityEvent) activity.Event {
	return activity.Event{
		ID:        row.ID,
		CreatedAt: row.CreatedAt,
		Category:  activity.Category(row.Category),
		Severity:  activity.Severity(row.Severity),
		Title:     row.Title,
		Body:      row.Body,
		Source:    row.Source,
		Metadata:  row.Metadata,
	}
}
