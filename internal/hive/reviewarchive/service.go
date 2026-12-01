// Package reviewarchive keeps the review feedback humans give on agents' code,
// for agents that read it to improve tooling. Hive Desktop records it; any
// surface reads it.
package reviewarchive

import (
	"context"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/pkg/logutils"
)

// MaxDiffBytes caps one archived file diff. The diff is there to show what a
// comment was about, and a generated file can run to megabytes.
const MaxDiffBytes = 256 << 10

const maxTextBytes = 16 << 10

type Service struct {
	logger zerolog.Logger
	store  review.ArchiveStore
	now    func() time.Time
}

func NewService(logger zerolog.Logger, store review.ArchiveStore) *Service {
	return &Service{logger: logutils.Component(logger, "reviewarchive"), store: store, now: time.Now}
}

// Record stores r under a new id, stamped now. It clips each diff to
// MaxDiffBytes and each comment and quote to a fixed size.
func (s *Service) Record(ctx context.Context, r review.ArchivedReview) (review.ArchivedReview, error) {
	r.ID = uuid.NewString()
	r.RecordedAt = s.now()
	for i := range r.Comments {
		c := &r.Comments[i]
		c.Text, _ = clip(c.Text, maxTextBytes)
		c.Quote, _ = clip(c.Quote, maxTextBytes)
		for j := range c.Replies {
			c.Replies[j].Text, _ = clip(c.Replies[j].Text, maxTextBytes)
		}
	}
	for i := range r.Files {
		var clipped bool
		r.Files[i].Diff, clipped = clip(r.Files[i].Diff, MaxDiffBytes)
		r.Files[i].Clipped = r.Files[i].Clipped || clipped
	}
	if err := s.store.InsertArchivedReview(ctx, r); err != nil {
		return review.ArchivedReview{}, err
	}
	return r, nil
}

func (s *Service) List(ctx context.Context, f review.ArchiveFilter) ([]review.ArchivedReview, error) {
	return s.store.ListArchivedReviews(ctx, f)
}

// Prune removes every review recorded before the time and returns how many.
func (s *Service) Prune(ctx context.Context, before time.Time) (int, error) {
	n, err := s.store.DeleteArchivedReviewsBefore(ctx, before)
	if err == nil && n > 0 {
		s.logger.Debug().Int("removed", n).Time("before", before).Msg("pruned archived reviews")
	}
	return n, err
}

// clip cuts s to at most max bytes on a line boundary when one is near, so a
// clipped diff still reads as whole lines.
func clip(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	cut := s[:max]
	for i := len(cut) - 1; i >= max/2; i-- {
		if cut[i] == '\n' {
			return cut[:i+1], true
		}
	}
	for len(cut) > 0 {
		if r, size := utf8.DecodeLastRuneInString(cut); r != utf8.RuneError || size > 1 {
			break
		}
		cut = cut[:len(cut)-1]
	}
	return cut, true
}
