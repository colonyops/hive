package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/cmd/desktop/internal/app/settings"
	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/internal/domain/session"
	"github.com/colonyops/hive/internal/hive/gitstatus"
	"github.com/colonyops/hive/internal/hive/reviewarchive"
	"github.com/colonyops/hive/internal/platform/git"
	"github.com/colonyops/hive/internal/store"
	"github.com/colonyops/hive/internal/store/db"
)

type fakeSnapshots struct {
	mu      sync.Mutex
	err     error
	block   chan struct{}
	diffs   map[string]gitstatus.FileDiff
	read    []string
	targets []gitstatus.DiffTarget
}

func (f *fakeSnapshots) wait(ctx context.Context) {
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
		}
	}
}

func (f *fakeSnapshots) SessionDetail(ctx context.Context, id string) (session.Session, error) {
	f.wait(ctx)
	if f.err != nil {
		return session.Session{}, f.err
	}
	return session.Session{ID: id, Name: "feature", Remote: "git@github.com:colonyops/hive.git", Path: "/tmp/s1"}, nil
}

func (f *fakeSnapshots) SessionChanges(_ context.Context, _ string, _ gitstatus.DiffTarget) (gitstatus.Changes, error) {
	if f.err != nil {
		return gitstatus.Changes{}, f.err
	}
	return gitstatus.Changes{Branch: "feat/x", DefaultBranch: "main", Commits: []git.CommitInfo{{ID: "c0ffee"}}}, nil
}

func (f *fakeSnapshots) SessionFileDiffs(_ context.Context, _ string, target gitstatus.DiffTarget, paths []string) ([]gitstatus.FileDiff, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.read = append(f.read, paths...)
	f.targets = append(f.targets, target)
	if f.err != nil {
		return nil, f.err
	}
	out := make([]gitstatus.FileDiff, 0, len(paths))
	for _, p := range paths {
		d, ok := f.diffs[p]
		if !ok {
			d = gitstatus.FileDiff{Path: p, State: gitstatus.FileDiffStateGone}
		}
		out = append(out, d)
	}
	return out, nil
}

type recorderFixture struct {
	rec     *reviewRecorder
	store   *store.ReviewArchiveStore
	archive *reviewarchive.Service
	snaps   *fakeSnapshots
	keep    settings.KeepSent
}

func newRecorderFixture(t *testing.T) *recorderFixture {
	t.Helper()
	f := &recorderFixture{
		store: store.NewReviewArchiveStore(db.OpenForTest(t)),
		snaps: &fakeSnapshots{diffs: map[string]gitstatus.FileDiff{}},
		keep:  settings.KeepSent90d,
	}
	f.archive = reviewarchive.NewService(zerolog.Nop(), f.store)
	f.rec = newReviewRecorder(reviewRecorderDeps{
		Archive:  func() *reviewarchive.Service { return f.archive },
		Sessions: f.snaps,
		Head: func(_ context.Context, _ string, _ session.Session, changes gitstatus.Changes) string {
			return changes.Commits[0].ID
		},
		CodeAgent: func(context.Context, string) string { return "codex" },
		Keep:      func(context.Context) settings.KeepSent { return f.keep },
		Logger:    zerolog.Nop(),
	})
	t.Cleanup(f.rec.Stop)
	return f
}

func (f *recorderFixture) list(t *testing.T) []review.ArchivedReview {
	t.Helper()
	f.rec.pending.Wait()
	got, err := f.archive.List(t.Context(), review.ArchiveFilter{WithDiffs: true})
	require.NoError(t, err)
	return got
}

func TestReviewRecorderKeepsWhatTheViewShowedAndReadsTheRestLate(t *testing.T) {
	f := newRecorderFixture(t)
	f.snaps.diffs["b.go"] = gitstatus.FileDiff{Path: "b.go", State: gitstatus.FileDiffStateText, Text: "+late"}

	human := diffComment("rename this")
	human.ID, human.Base = "h1", "branch"
	other := diffComment("and this")
	other.Path, other.ID, other.Base = "b.go", "h2", "branch"
	staged := diffComment("staged one")
	staged.Path, staged.ID, staged.Base, staged.Staged = "c.go", "h3", "staged", true
	agent := agentInputComment("c1", ReplyInput{Author: "you", Text: "yes"})
	overall := DiffCommentInput{Kind: "review", Text: "overall", ID: "h4"}

	seen := []SeenDiff{{Path: "a.go", Base: "branch", State: "text", Text: "+seen"}}
	f.rec.Record(t.Context(), review.ArchiveEventSent, "s1", "claude", []DiffCommentInput{human, other, staged, agent, overall}, seen)

	got := f.list(t)
	require.Len(t, got, 1)
	r := got[0]
	assert.Equal(t, review.ArchiveEventSent, r.Event)
	assert.Equal(t, "feature", r.SessionName)
	assert.Equal(t, "git@github.com:colonyops/hive.git", r.Remote)
	assert.Equal(t, "feat/x", r.Branch)
	assert.Equal(t, "main", r.BaseRef)
	assert.Equal(t, "c0ffee", r.Head)
	assert.Equal(t, "claude", r.CodeAgent, "the pane's tool wins over the lookup")

	require.Len(t, r.Comments, 5)
	assert.Equal(t, review.ArchiveOutcomeSent, r.Comments[0].Outcome)
	assert.Equal(t, "you", r.Comments[0].Author)
	a := r.Comments[3]
	assert.Equal(t, review.ArchiveSourceAgent, a.Source)
	assert.Equal(t, review.ArchiveOutcomeAccepted, a.Outcome)
	assert.Equal(t, "c1", a.Key)
	assert.Equal(t, "bad", a.Text, "the agent's words, not the formatted lead")
	assert.Equal(t, review.SeverityIssue, a.Severity)
	assert.Equal(t, []review.ArchivedReply{{Author: "you", Text: "yes"}}, a.Replies)
	assert.Empty(t, r.Comments[4].Comparison, "an overall comment has no comparison")

	files := map[string]review.ArchivedFile{}
	for _, file := range r.Files {
		files[file.Path+"@"+file.Comparison] = file
	}
	assert.Equal(t, review.ArchiveCaptureSeen, files["a.go@branch"].Captured)
	assert.Equal(t, "+seen", files["a.go@branch"].Diff)
	assert.Equal(t, review.ArchiveCaptureLate, files["b.go@branch"].Captured)
	assert.Equal(t, "+late", files["b.go@branch"].Diff)
	assert.Equal(t, "gone", files["c.go@staged"].State)
	assert.Empty(t, files["c.go@staged"].Diff)
	assert.NotContains(t, f.snaps.read, "a.go", "a diff the view showed is never read again")
	assert.ElementsMatch(t, []string{"b.go", "c.go"}, f.snaps.read)
}

func TestReviewRecorderOffRecordsNothing(t *testing.T) {
	f := newRecorderFixture(t)
	f.keep = settings.KeepSentOff
	f.rec.Record(t.Context(), review.ArchiveEventSent, "s1", "claude", []DiffCommentInput{diffComment("x")}, nil)
	assert.Empty(t, f.list(t))
}

func TestReviewRecorderKeepsTheCommentsWhenTheSessionCannotBeRead(t *testing.T) {
	f := newRecorderFixture(t)
	f.snaps.err = errors.New("ssh: connection refused")
	c := diffComment("x")
	c.Base = "branch"
	f.rec.Record(t.Context(), review.ArchiveEventDismissed, "box:s1", "", []DiffCommentInput{c}, nil)

	got := f.list(t)
	require.Len(t, got, 1)
	assert.Empty(t, got[0].Remote)
	assert.Empty(t, got[0].Head)
	assert.Empty(t, got[0].Files)
	assert.Equal(t, "codex", got[0].CodeAgent, "a record with no pane looks its agent up")
	require.Len(t, got[0].Comments, 1)
	assert.Equal(t, "x", got[0].Comments[0].Text)
}

// Record returns before the reads finish, so Send waits on none of them, and
// Stop waits for the write, so hive.db can close after it.
func TestReviewRecorderRecordsInTheBackgroundAndStopWaits(t *testing.T) {
	f := newRecorderFixture(t)
	f.snaps.block = make(chan struct{})

	returned := make(chan struct{})
	go func() {
		f.rec.Record(t.Context(), review.ArchiveEventSent, "s1", "claude", []DiffCommentInput{diffComment("x")}, nil)
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("Record waited on the session read")
	}

	stopped := make(chan struct{})
	go func() {
		f.rec.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("Stop returned before the queued record was written")
	case <-time.After(50 * time.Millisecond):
	}
	close(f.snaps.block)
	<-stopped

	got, err := f.archive.List(t.Context(), review.ArchiveFilter{})
	require.NoError(t, err)
	assert.Len(t, got, 1)

	f.rec.Record(t.Context(), review.ArchiveEventSent, "s1", "claude", []DiffCommentInput{diffComment("late")}, nil)
	f.rec.pending.Wait()
	got, err = f.archive.List(t.Context(), review.ArchiveFilter{})
	require.NoError(t, err)
	assert.Len(t, got, 1, "nothing is recorded after Stop")
}

func TestReviewRecorderPrunesToTheSetting(t *testing.T) {
	f := newRecorderFixture(t)
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	f.rec.now = func() time.Time { return now }
	record := func(id string, at time.Time) {
		t.Helper()
		require.NoError(t, f.store.InsertArchivedReview(t.Context(), review.ArchivedReview{
			ID: id, Event: review.ArchiveEventSent, SessionID: "s1", RecordedAt: at,
		}))
	}
	count := func() int {
		got, err := f.archive.List(t.Context(), review.ArchiveFilter{})
		require.NoError(t, err)
		return len(got)
	}
	record("a", now.AddDate(0, 0, -400))
	record("b", now.AddDate(0, 0, -100))
	record("c", now.AddDate(0, 0, -10))

	f.keep = settings.KeepSentForever
	require.NoError(t, f.rec.Prune(t.Context()))
	assert.Equal(t, 3, count(), "forever prunes nothing")

	f.keep = settings.KeepSent365d
	require.NoError(t, f.rec.Prune(t.Context()))
	assert.Equal(t, 2, count())

	f.keep = settings.KeepSent90d
	require.NoError(t, f.rec.Prune(t.Context()))
	assert.Equal(t, 1, count())

	f.keep = settings.KeepSentOff
	require.NoError(t, f.rec.Prune(t.Context()))
	assert.Equal(t, 0, count(), "off deletes what is kept")
}
