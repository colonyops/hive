package engineops

import (
	"context"
	"strings"
	"time"

	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/reviews"
)

func (h *Handlers) ReviewArchiveList(ctx context.Context, in reviews.ReviewArchiveListIn) (reviews.ReviewArchiveListOut, error) {
	now := time.Now()
	since, err := parseTimeBack("since", in.Since, now)
	if err != nil {
		return reviews.ReviewArchiveListOut{}, err
	}
	before, err := parseTimeBack("before", in.Before, now)
	if err != nil {
		return reviews.ReviewArchiveListOut{}, err
	}
	outcome := review.ArchiveOutcome(in.Outcome)
	if outcome != "" && !outcome.Valid() {
		return reviews.ReviewArchiveListOut{}, ops.Errorf(ops.KindInvalid, "outcome %q is not one of sent, accepted, dismissed", in.Outcome)
	}
	limit := in.Limit
	switch {
	case limit < 0:
		return reviews.ReviewArchiveListOut{}, ops.Errorf(ops.KindInvalid, "limit must not be negative")
	case limit == 0:
		limit = reviews.DefaultArchiveLimit
	case limit > reviews.MaxArchiveLimit:
		limit = reviews.MaxArchiveLimit
	}
	list, err := h.engine.ReviewArchive().List(ctx, review.ArchiveFilter{
		Since: since, Before: before, Repo: strings.TrimSpace(in.Repo), CodeAgent: strings.TrimSpace(in.CodeAgent),
		Outcome: outcome, WithDiffs: in.WithDiffs, Limit: limit,
	})
	if err != nil {
		return reviews.ReviewArchiveListOut{}, opError(err, "list archived reviews")
	}
	out := reviews.ReviewArchiveListOut{Reviews: make([]reviews.ReviewArchiveOut, 0, len(list))}
	for _, r := range list {
		out.Reviews = append(out.Reviews, reviews.ArchiveOutOf(r))
	}
	return out, nil
}

// parseTimeBack reads an RFC 3339 time, or a duration back from now.
func parseTimeBack(field, value string, now time.Time) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil || d < 0 {
		return time.Time{}, ops.Errorf(ops.KindInvalid, "%s %q is neither an RFC 3339 time nor a duration such as 168h", field, value)
	}
	return now.Add(-d), nil
}
