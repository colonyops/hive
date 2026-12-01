package app

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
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
)

type fakeSnapshots struct {
	mu    sync.Mutex
	err   error
	block chan struct{}
	// reached closes when a read first waits on block.
	reached     chan struct{}
	reachedOnce sync.Once
	diffs       map[string]gitstatus.FileDiff
	read        []string
	targets     []gitstatus.DiffTarget
}

func (f *fakeSnapshots) wait(ctx context.Context) {
	if f.block != nil {
		if f.reached != nil {
			f.reachedOnce.Do(func() { close(f.reached) })
		}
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
	archive *reviewarchive.Service
	snaps   *fakeSnapshots

	keepMu  sync.Mutex
	keep    settings.KeepSent
	keepErr error
}

func (f *recorderFixture) setKeep(k settings.KeepSent) {
	f.keepMu.Lock()
	defer f.keepMu.Unlock()
	f.keep = k
}

func newRecorderFixture(t *testing.T) *recorderFixture {
	t.Helper()
	f := &recorderFixture{
		snaps: &fakeSnapshots{diffs: map[string]gitstatus.FileDiff{}},
		keep:  settings.KeepSent90d,
	}
	f.archive = reviewarchive.NewService(zerolog.Nop(), filepath.Join(t.TempDir(), "reviews"))
	f.rec = newReviewRecorder(reviewRecorderDeps{
		Archive:  func() *reviewarchive.Service { return f.archive },
		Sessions: f.snaps,
		Head: func(_ context.Context, _ string, _ session.Session, changes gitstatus.Changes) string {
			return changes.Commits[0].ID
		},
		CodeAgent: func(context.Context, string) string { return "codex" },
		Keep: func(context.Context) (settings.KeepSent, error) {
			f.keepMu.Lock()
			defer f.keepMu.Unlock()
			return f.keep, f.keepErr
		},
		Logger: zerolog.Nop(),
	})
	t.Cleanup(f.rec.Stop)
	return f
}

// list waits for queued records and reads every archived review file, newest
// first.
func (f *recorderFixture) list(t *testing.T) []review.ArchivedReview {
	t.Helper()
	f.rec.pending.Wait()
	var got []review.ArchivedReview
	err := filepath.WalkDir(f.archive.Dir(), func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() || filepath.Ext(path) != ".json" {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var r review.ArchivedReview
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		got = append(got, r)
		return nil
	})
	require.NoError(t, err)
	sort.Slice(got, func(i, j int) bool { return got[i].RecordedAt.After(got[j].RecordedAt) })
	return got
}

// seed writes a record made at a time in the past, named as Record names it.
func (f *recorderFixture) seed(t *testing.T, id string, at time.Time) {
	t.Helper()
	dir := filepath.Join(f.archive.Dir(), "_unknown")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	data, err := json.Marshal(review.ArchivedReview{ID: id, Event: review.ArchiveEventSent, SessionID: "s1", RecordedAt: at})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, at.UTC().Format("20060102T150405Z")+"-"+id+".json"), data, 0o600))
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
	overall := DiffCommentInput{Kind: "review", Text: "overall", ID: "h4", Base: "branch"}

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

func TestReviewRecorderDropsARecordQueuedBeforeOff(t *testing.T) {
	f := newRecorderFixture(t)
	f.snaps.block, f.snaps.reached = make(chan struct{}), make(chan struct{})
	f.rec.Record(t.Context(), review.ArchiveEventSent, "s1", "claude", []DiffCommentInput{diffComment("x")}, nil)
	<-f.snaps.reached

	f.setKeep(settings.KeepSentOff)
	require.NoError(t, f.rec.Prune(t.Context()))
	close(f.snaps.block)

	assert.Empty(t, f.list(t), "Off deletes a record still being read")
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
// Stop waits for the write, so the app can exit after it.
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

	assert.Len(t, f.list(t), 1)

	f.rec.Record(t.Context(), review.ArchiveEventSent, "s1", "claude", []DiffCommentInput{diffComment("late")}, nil)
	assert.Len(t, f.list(t), 1, "nothing is recorded after Stop")
}

func TestReviewRecorderPrunesToTheSetting(t *testing.T) {
	f := newRecorderFixture(t)
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	f.rec.now = func() time.Time { return now }
	count := func() int { return len(f.list(t)) }
	f.seed(t, "a", now.AddDate(0, 0, -400))
	f.seed(t, "b", now.AddDate(0, 0, -100))
	f.seed(t, "c", now.AddDate(0, 0, -10))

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

func TestReviewRecorderKeepsADismissedAgentCommentAsDismissed(t *testing.T) {
	f := newRecorderFixture(t)
	f.rec.Record(t.Context(), review.ArchiveEventDismissed, "s1", "", []DiffCommentInput{agentInputComment("c1", ReplyInput{Author: "you", Text: "wrong"})}, nil)

	got := f.list(t)
	require.Len(t, got, 1)
	require.Len(t, got[0].Comments, 1)
	assert.Equal(t, review.ArchiveOutcomeDismissed, got[0].Comments[0].Outcome)
	assert.Equal(t, []review.ArchivedReply{{Author: "you", Text: "wrong"}}, got[0].Comments[0].Replies)
}

// A user comment against a chosen ref and an agent comment on the default
// branch can name the same file: both diffs are kept, each under its ref.
func TestReviewRecorderKeepsTheChosenAgainstRef(t *testing.T) {
	f := newRecorderFixture(t)
	f.snaps.diffs["a.go"] = gitstatus.FileDiff{Path: "a.go", State: gitstatus.FileDiffStateText, Text: "+default"}
	human := diffComment("against release")
	human.ID, human.Base, human.Against = "h1", "branch", "origin/release"
	agent := agentInputComment("c1")
	seen := []SeenDiff{{Path: "a.go", Base: "branch", Against: "origin/release", State: "text", Text: "+release"}}
	f.rec.Record(t.Context(), review.ArchiveEventSent, "s1", "claude", []DiffCommentInput{human, agent}, seen)

	got := f.list(t)
	require.Len(t, got, 1)
	assert.Equal(t, "origin/release", got[0].BaseRef)
	assert.Equal(t, "origin/release", got[0].Comments[0].Against)
	assert.Empty(t, got[0].Comments[1].Against)
	require.Len(t, got[0].Files, 2)
	files := map[string]review.ArchivedFile{}
	for _, file := range got[0].Files {
		files[file.Against] = file
	}
	assert.Equal(t, review.ArchiveCaptureSeen, files["origin/release"].Captured)
	assert.Equal(t, "+release", files["origin/release"].Diff)
	assert.Equal(t, review.ArchiveCaptureLate, files[""].Captured)
	assert.Equal(t, "+default", files[""].Diff)
}

// An unreadable settings.yaml must not fall back to a preset: Off would
// record and Forever would be pruned to 90 days.
func TestReviewRecorderDoesNothingWhenTheSettingCannotBeRead(t *testing.T) {
	f := newRecorderFixture(t)
	f.seed(t, "old", time.Now().AddDate(-2, 0, 0))
	f.keepErr = errors.New("settings.yaml: review.labels: too many")

	require.Error(t, f.rec.Prune(t.Context()))
	f.rec.Record(t.Context(), review.ArchiveEventSent, "s1", "claude", []DiffCommentInput{diffComment("x")}, nil)

	got := f.list(t)
	require.Len(t, got, 1)
	assert.Equal(t, "old", got[0].ID)
}
