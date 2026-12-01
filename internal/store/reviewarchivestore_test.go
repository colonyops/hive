package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/internal/domain/session"
	"github.com/colonyops/hive/internal/store/db"
)

func archived(id string, at int64, outcomes ...review.ArchiveOutcome) review.ArchivedReview {
	r := review.ArchivedReview{
		ID: id, Event: review.ArchiveEventSent, SessionID: "s1", SessionName: "feature",
		Remote: "git@github.com:colonyops/hive.git", Branch: "feat/x", BaseRef: "main", Head: "abc",
		CodeAgent: "claude", RecordedAt: time.Unix(at, 0),
	}
	for i, o := range outcomes {
		c := review.ArchivedComment{
			Key: id + "-key", Source: review.ArchiveSourceHuman, Outcome: o, Author: "you",
			Path: "a.go", Comparison: "branch", StartSide: review.DiffSideAdditions, StartLine: i + 1,
			EndSide: review.DiffSideAdditions, EndLine: i + 1, Quote: "+x", Text: string(o),
		}
		if o != review.ArchiveOutcomeSent {
			c.Source, c.Author, c.ReviewerAgent, c.Severity = review.ArchiveSourceAgent, "codex", "codex", review.SeverityIssue
			c.Replies = []review.ArchivedReply{{Author: "you", Text: "no"}}
		}
		r.Comments = append(r.Comments, c)
	}
	return r
}

func TestReviewArchiveStoreRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	store := NewReviewArchiveStore(db.OpenForTest(t))

	in := archived("r1", 10, review.ArchiveOutcomeSent, review.ArchiveOutcomeAccepted)
	in.Files = []review.ArchivedFile{
		{Path: "a.go", Comparison: "branch", Captured: review.ArchiveCaptureSeen, State: "text", Diff: "@@ -1 +1 @@\n+x"},
		{Path: "b.go", Comparison: "commit", Commit: "def", Captured: review.ArchiveCaptureLate, State: "gone"},
	}
	require.NoError(t, store.InsertArchivedReview(ctx, in))

	got, err := store.ListArchivedReviews(ctx, review.ArchiveFilter{WithDiffs: true})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, in.Comments, got[0].Comments)
	assert.Equal(t, in.Files, got[0].Files)
	assert.Equal(t, in.RecordedAt.UnixNano(), got[0].RecordedAt.UnixNano())
	assert.Equal(t, "claude", got[0].CodeAgent)

	noDiffs, err := store.ListArchivedReviews(ctx, review.ArchiveFilter{})
	require.NoError(t, err)
	require.Len(t, noDiffs, 1)
	assert.Empty(t, noDiffs[0].Files)
}

func TestReviewArchiveStoreFilters(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	store := NewReviewArchiveStore(db.OpenForTest(t))

	old := archived("old", 10, review.ArchiveOutcomeSent)
	other := archived("other", 20, review.ArchiveOutcomeSent)
	other.Remote, other.CodeAgent = "https://github.com/acme/web", "codex"
	recent := archived("recent", 30, review.ArchiveOutcomeSent)
	for _, r := range []review.ArchivedReview{old, other, recent} {
		require.NoError(t, store.InsertArchivedReview(ctx, r))
	}

	ids := func(f review.ArchiveFilter) []string {
		t.Helper()
		got, err := store.ListArchivedReviews(ctx, f)
		require.NoError(t, err)
		out := []string{}
		for _, r := range got {
			out = append(out, r.ID)
		}
		return out
	}
	assert.Equal(t, []string{"recent", "other", "old"}, ids(review.ArchiveFilter{}), "newest first")
	assert.Equal(t, []string{"recent", "other"}, ids(review.ArchiveFilter{Since: time.Unix(20, 0)}))
	assert.Equal(t, []string{"recent", "old"}, ids(review.ArchiveFilter{Repo: "colonyops/hive"}))
	assert.Equal(t, []string{"other"}, ids(review.ArchiveFilter{CodeAgent: "codex"}))
	assert.Equal(t, []string{"recent"}, ids(review.ArchiveFilter{Limit: 1}))
	assert.Equal(t, []string{"other"}, ids(review.ArchiveFilter{Before: time.Unix(30, 0), Limit: 1}), "before pages back past the limit")
	assert.Equal(t, []string{"recent", "old"}, ids(review.ArchiveFilter{Repo: "ColonyOps/Hive"}), "repo ignores case")
	assert.Empty(t, ids(review.ArchiveFilter{Repo: "colonyops_hive"}), "repo is literal text, not a LIKE pattern")
	assert.Empty(t, ids(review.ArchiveFilter{Repo: "%"}))
}

// The outcome filter runs before LIMIT, so newer records without a match do not
// crowd out the older ones that have one.
func TestReviewArchiveStoreOutcomeFilterAppliesBeforeLimit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	store := NewReviewArchiveStore(db.OpenForTest(t))

	require.NoError(t, store.InsertArchivedReview(ctx, archived("d1", 10, review.ArchiveOutcomeDismissed)))
	require.NoError(t, store.InsertArchivedReview(ctx, archived("d2", 20, review.ArchiveOutcomeSent, review.ArchiveOutcomeDismissed)))
	for i, id := range []string{"s1", "s2", "s3"} {
		require.NoError(t, store.InsertArchivedReview(ctx, archived(id, int64(30+i), review.ArchiveOutcomeSent)))
	}

	got, err := store.ListArchivedReviews(ctx, review.ArchiveFilter{Outcome: review.ArchiveOutcomeDismissed, Limit: 2})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "d2", got[0].ID)
	assert.Equal(t, "d1", got[1].ID)
	require.Len(t, got[0].Comments, 1, "only the matching comments")
	assert.Equal(t, review.ArchiveOutcomeDismissed, got[0].Comments[0].Outcome)
	assert.Equal(t, []review.ArchivedReply{{Author: "you", Text: "no"}}, got[0].Comments[0].Replies)
}

func TestReviewArchiveStorePrunesBefore(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	store := NewReviewArchiveStore(db.OpenForTest(t))

	old := archived("old", 10, review.ArchiveOutcomeSent)
	old.Files = []review.ArchivedFile{{Path: "a.go", Comparison: "branch", Captured: review.ArchiveCaptureSeen, State: "text", Diff: "+x"}}
	require.NoError(t, store.InsertArchivedReview(ctx, old))
	require.NoError(t, store.InsertArchivedReview(ctx, archived("new", 30, review.ArchiveOutcomeSent)))

	n, err := store.DeleteArchivedReviewsBefore(ctx, time.Unix(20, 0))
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	got, err := store.ListArchivedReviews(ctx, review.ArchiveFilter{WithDiffs: true})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "new", got[0].ID)
}

func TestReviewArchiveStoreOutlivesTheSession(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := db.OpenForTest(t)
	sessions := NewSessionStore(database)
	store := NewReviewArchiveStore(database)
	now := time.Now()
	require.NoError(t, sessions.Save(ctx, session.Session{
		ID: "s1", Name: "feature", Slug: "feature", Path: "/tmp/s1", State: session.StateActive, CreatedAt: now, UpdatedAt: now,
	}))
	require.NoError(t, store.InsertArchivedReview(ctx, archived("r1", 10, review.ArchiveOutcomeSent)))

	require.NoError(t, sessions.Delete(ctx, "s1"))

	got, err := store.ListArchivedReviews(ctx, review.ArchiveFilter{})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "feature", got[0].SessionName)
}
