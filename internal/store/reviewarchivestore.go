package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/internal/store/db"
)

// ReviewArchiveStore implements review.ArchiveStore using SQLite.
type ReviewArchiveStore struct {
	db *db.DB
}

var _ review.ArchiveStore = (*ReviewArchiveStore)(nil)

func NewReviewArchiveStore(db *db.DB) *ReviewArchiveStore {
	return &ReviewArchiveStore{db: db}
}

func (s *ReviewArchiveStore) InsertArchivedReview(ctx context.Context, r review.ArchivedReview) error {
	return s.db.WithinTx(ctx, func(ctx context.Context, tx *db.DB) error {
		err := tx.InsertReviewArchive(ctx, db.InsertReviewArchiveParams{
			ID: r.ID, Event: string(r.Event), SessionID: r.SessionID, SessionName: r.SessionName,
			Remote: r.Remote, Branch: r.Branch, BaseRef: r.BaseRef, Head: r.Head,
			CodeAgent: r.CodeAgent, RecordedAt: r.RecordedAt.UnixNano(),
		})
		if err != nil {
			return fmt.Errorf("insert archived review: %w", err)
		}
		for i, c := range r.Comments {
			replies := c.Replies
			if replies == nil {
				replies = []review.ArchivedReply{}
			}
			encoded, err := json.Marshal(replies)
			if err != nil {
				return fmt.Errorf("encode replies: %w", err)
			}
			err = tx.InsertReviewArchiveComment(ctx, db.InsertReviewArchiveCommentParams{
				ID: fmt.Sprintf("%s-%d", r.ID, i), ArchiveID: r.ID, Position: int64(i), CommentKey: c.Key,
				Source: string(c.Source), Outcome: string(c.Outcome), Author: c.Author,
				ReviewerAgent: c.ReviewerAgent, Severity: string(c.Severity), Kind: string(c.Kind),
				Path: c.Path, Comparison: c.Comparison, Against: c.Against, CommitID: c.Commit,
				StartSide: string(c.StartSide), StartLine: int64(c.StartLine),
				EndSide: string(c.EndSide), EndLine: int64(c.EndLine),
				Quote: c.Quote, Text: c.Text, Replies: string(encoded),
			})
			if err != nil {
				return fmt.Errorf("insert archived comment: %w", err)
			}
		}
		for _, f := range r.Files {
			err := tx.InsertReviewArchiveFile(ctx, db.InsertReviewArchiveFileParams{
				ArchiveID: r.ID, Path: f.Path, Comparison: f.Comparison, Against: f.Against, CommitID: f.Commit,
				Captured: string(f.Captured), State: f.State, Diff: f.Diff, Clipped: boolInt(f.Clipped),
			})
			if err != nil {
				return fmt.Errorf("insert archived file: %w", err)
			}
		}
		return nil
	})
}

func (s *ReviewArchiveStore) ListArchivedReviews(ctx context.Context, f review.ArchiveFilter) ([]review.ArchivedReview, error) {
	q := s.db.Ctx(ctx)
	var since int64
	var before int64
	if !f.Before.IsZero() {
		before = f.Before.UnixNano()
	}
	if !f.Since.IsZero() {
		since = f.Since.UnixNano()
	}
	limit := int64(f.Limit)
	if limit <= 0 {
		limit = math.MaxInt64
	}
	rows, err := q.ListReviewArchive(ctx, db.ListReviewArchiveParams{
		Since: since, Before: before, Repo: f.Repo, CodeAgent: f.CodeAgent, Outcome: string(f.Outcome), Lim: limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list archived reviews: %w", err)
	}
	if len(rows) == 0 {
		return []review.ArchivedReview{}, nil
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}

	commentRows, err := q.ListReviewArchiveComments(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list archived comments: %w", err)
	}
	comments := make(map[string][]review.ArchivedComment, len(rows))
	for _, c := range commentRows {
		if f.Outcome != "" && review.ArchiveOutcome(c.Outcome) != f.Outcome {
			continue
		}
		var replies []review.ArchivedReply
		if err := json.Unmarshal([]byte(c.Replies), &replies); err != nil {
			return nil, fmt.Errorf("decode replies of archived comment %s: %w", c.ID, err)
		}
		if len(replies) == 0 {
			replies = nil
		}
		comments[c.ArchiveID] = append(comments[c.ArchiveID], review.ArchivedComment{
			Key: c.CommentKey, Source: review.ArchiveSource(c.Source), Outcome: review.ArchiveOutcome(c.Outcome),
			Author: c.Author, ReviewerAgent: c.ReviewerAgent, Severity: review.Severity(c.Severity),
			Kind: review.DiffCommentKind(c.Kind), Path: c.Path, Comparison: c.Comparison, Against: c.Against, Commit: c.CommitID,
			StartSide: review.DiffSide(c.StartSide), StartLine: int(c.StartLine),
			EndSide: review.DiffSide(c.EndSide), EndLine: int(c.EndLine),
			Quote: c.Quote, Text: c.Text, Replies: replies,
		})
	}

	files := map[string][]review.ArchivedFile{}
	if f.WithDiffs {
		fileRows, err := q.ListReviewArchiveFiles(ctx, ids)
		if err != nil {
			return nil, fmt.Errorf("list archived files: %w", err)
		}
		for _, fr := range fileRows {
			files[fr.ArchiveID] = append(files[fr.ArchiveID], review.ArchivedFile{
				Path: fr.Path, Comparison: fr.Comparison, Against: fr.Against, Commit: fr.CommitID,
				Captured: review.ArchiveCapture(fr.Captured), State: fr.State, Diff: fr.Diff, Clipped: fr.Clipped != 0,
			})
		}
	}

	out := make([]review.ArchivedReview, 0, len(rows))
	for _, r := range rows {
		out = append(out, review.ArchivedReview{
			ID: r.ID, Event: review.ArchiveEvent(r.Event), SessionID: r.SessionID, SessionName: r.SessionName,
			Remote: r.Remote, Branch: r.Branch, BaseRef: r.BaseRef, Head: r.Head, CodeAgent: r.CodeAgent,
			RecordedAt: time.Unix(0, r.RecordedAt), Comments: comments[r.ID], Files: files[r.ID],
		})
	}
	return out, nil
}

func (s *ReviewArchiveStore) DeleteArchivedReviewsBefore(ctx context.Context, before time.Time) (int, error) {
	n, err := s.db.Ctx(ctx).DeleteReviewArchiveBefore(ctx, before.UnixNano())
	if err != nil {
		return 0, fmt.Errorf("prune archived reviews: %w", err)
	}
	return int(n), nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
