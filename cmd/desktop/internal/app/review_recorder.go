package app

import (
	"context"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/cmd/desktop/internal/app/settings"
	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/internal/domain/session"
	"github.com/colonyops/hive/internal/hive/gitstatus"
	"github.com/colonyops/hive/internal/hive/reviewarchive"
	"github.com/colonyops/hive/pkg/logutils"
)

const (
	reviewPruneInterval = time.Hour
	// recordTimeout bounds one record's reads and write. A server that stops
	// answering must not keep a goroutine alive until shutdown.
	recordTimeout = 30 * time.Second
)

// SeenDiff is a file diff the Diff view held when the user acted: its entry
// for a path in the comparison on screen. It is what the user reviewed, so the
// archive keeps it instead of reading the file again after the agent has it.
type SeenDiff struct {
	Path    string `json:"path"`
	Base    string `json:"base"`
	Against string `json:"against,omitempty"`
	Commit  string `json:"commit,omitempty"`
	State   string `json:"state"`
	Text    string `json:"text"`
}

// reviewArchiver records review feedback. ReviewService and DiffReviewsService
// call it after the user's action succeeded; it never reports a failure back.
type reviewArchiver interface {
	Record(ctx context.Context, event review.ArchiveEvent, sessionID, codeAgent string, comments []DiffCommentInput, seen []SeenDiff)
}

type reviewSnapshots interface {
	SessionDetail(ctx context.Context, id string) (session.Session, error)
	SessionChanges(ctx context.Context, id string, target gitstatus.DiffTarget) (gitstatus.Changes, error)
	SessionFileDiffs(ctx context.Context, id string, target gitstatus.DiffTarget, paths []string) ([]gitstatus.FileDiff, error)
}

type reviewRecorderDeps struct {
	// Archive is nil while the Hive runtime is closed.
	Archive  func() *reviewarchive.Service
	Sessions reviewSnapshots
	// Head is the session's HEAD commit, or "" when it cannot be read.
	Head func(ctx context.Context, sessionID string, sess session.Session, changes gitstatus.Changes) string
	// CodeAgent is the tool of the session's agent pane, for a record that
	// has no pane of its own.
	CodeAgent func(ctx context.Context, sessionID string) string
	// Keep reads review.keep_sent. On an error the recorder neither records
	// nor prunes: a fallback preset could delete what Forever keeps.
	Keep   func(ctx context.Context) (settings.KeepSent, error)
	Logger zerolog.Logger
}

// reviewRecorder keeps what the user sends from the Diff view and the agent
// comments they dismiss in the review archive, for as long as
// review.keep_sent says. It records in the background, so the action that
// triggers it waits on nothing.
type reviewRecorder struct {
	deps reviewRecorderDeps
	now  func() time.Time
	log  zerolog.Logger

	// writeMu holds the setting check and the write of a record against
	// Prune, so a record queued before Off cannot land after Off's delete.
	writeMu sync.Mutex

	mu       sync.Mutex
	started  bool
	stopped  bool
	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
	pending  sync.WaitGroup
}

func newReviewRecorder(d reviewRecorderDeps) *reviewRecorder {
	return &reviewRecorder{
		deps: d, now: time.Now, log: logutils.Component(d.Logger, "review-archive"),
		stop: make(chan struct{}), done: make(chan struct{}),
	}
}

func (r *reviewRecorder) keep(ctx context.Context) (settings.KeepSent, error) {
	if r.deps.Keep == nil {
		return settings.DefaultKeepSent, nil
	}
	return r.deps.Keep(ctx)
}

func (r *reviewRecorder) enabled(ctx context.Context) (bool, error) {
	keep, err := r.keep(ctx)
	if err != nil {
		return false, Wrap(err, KindInternal, "reading review.keep_sent")
	}
	return keep.Enabled(), nil
}

// Record queues one record. codeAgent may be empty; the recorder then looks it
// up. Nothing is recorded with the setting off or after Stop. The setting is
// read in the background too, because it is a file read and Send waits on
// nothing new. The record outlives ctx's cancellation, because the request
// that triggered it has already returned by the time it runs.
func (r *reviewRecorder) Record(ctx context.Context, event review.ArchiveEvent, sessionID, codeAgent string, comments []DiffCommentInput, seen []SeenDiff) {
	if len(comments) == 0 {
		return
	}
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return
	}
	r.pending.Add(1)
	r.mu.Unlock()
	go func() {
		defer r.pending.Done()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
		defer cancel()
		if err := r.record(ctx, event, sessionID, codeAgent, comments, seen); err != nil {
			r.log.Warn().Err(err).Str("session", sessionID).Str("event", string(event)).Msg("review not archived")
		}
	}()
}

func (r *reviewRecorder) record(ctx context.Context, event review.ArchiveEvent, sessionID, codeAgent string, comments []DiffCommentInput, seen []SeenDiff) error {
	if on, err := r.enabled(ctx); !on {
		return err
	}
	archive := r.deps.Archive()
	if archive == nil {
		return Errorf(KindUnavailable, "the Hive runtime is not open")
	}
	rec := review.ArchivedReview{Event: event, SessionID: sessionID, CodeAgent: codeAgent}
	rec.Comments = archivedComments(event, comments)
	rec.Files = r.files(ctx, sessionID, comments, seen)

	sess, err := r.deps.Sessions.SessionDetail(ctx, sessionID)
	if err != nil {
		r.log.Debug().Err(err).Str("session", sessionID).Msg("archiving a review without its session details")
	}
	rec.SessionName, rec.Remote = sess.Name, sess.Remote
	changes, err := r.deps.Sessions.SessionChanges(ctx, sessionID, gitstatus.DiffTarget{Base: gitstatus.DiffBaseBranch})
	if err != nil {
		r.log.Debug().Err(err).Str("session", sessionID).Msg("archiving a review without its branch")
	}
	rec.Branch, rec.BaseRef = changes.Branch, chosenAgainst(comments)
	if rec.BaseRef == "" {
		rec.BaseRef = changes.DefaultBranch
	}
	if r.deps.Head != nil && err == nil {
		rec.Head = r.deps.Head(ctx, sessionID, sess, changes)
	}
	if rec.CodeAgent == "" && r.deps.CodeAgent != nil {
		rec.CodeAgent = r.deps.CodeAgent(ctx, sessionID)
	}

	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	if on, err := r.enabled(ctx); !on {
		return err
	}
	_, err = archive.Record(ctx, rec)
	return err
}

// chosenAgainst is the ref the user compared the branch with, when they chose
// one over the default branch. The branch read above uses the default.
func chosenAgainst(comments []DiffCommentInput) string {
	for _, c := range comments {
		if c.Against != "" {
			return c.Against
		}
	}
	return ""
}

func archivedComments(event review.ArchiveEvent, comments []DiffCommentInput) []review.ArchivedComment {
	out := make([]review.ArchivedComment, 0, len(comments))
	for _, c := range comments {
		ac := review.ArchivedComment{
			Key: c.ID, Source: review.ArchiveSourceHuman, Outcome: review.ArchiveOutcomeSent, Author: reviewUserAuthor,
			Kind: review.DiffCommentKind(c.Kind), Path: c.Path, Comparison: comparisonOf(c), Against: c.Against, Commit: c.Commit,
			StartSide: review.DiffSide(c.StartSide), StartLine: c.StartLine,
			EndSide: review.DiffSide(c.EndSide), EndLine: c.EndLine, Quote: c.Quote, Text: c.Text,
		}
		if a := c.Agent; a != nil {
			ac.Key, ac.Source, ac.Author, ac.ReviewerAgent = a.CommentID, review.ArchiveSourceAgent, a.Author, a.Agent
			ac.Severity, ac.Text = review.Severity(a.Severity), a.Text
			ac.Outcome = review.ArchiveOutcomeAccepted
			if event == review.ArchiveEventDismissed {
				ac.Outcome = review.ArchiveOutcomeDismissed
			}
			for _, reply := range a.Replies {
				ac.Replies = append(ac.Replies, review.ArchivedReply(reply))
			}
		}
		out = append(out, ac)
	}
	return out
}

// reviewUserAuthor names the user as the author of their own comments, as the Diff
// view's threads do.
const reviewUserAuthor = "you"

// comparisonOf is the diff base a comment's lines count in. An agent comment
// is always on the branch comparison.
func comparisonOf(c DiffCommentInput) string {
	switch {
	case c.Base != "":
		return c.Base
	case c.Kind == string(review.DiffCommentReview):
		return ""
	case c.Agent != nil:
		return string(gitstatus.DiffBaseBranch)
	case c.Commit != "":
		return string(gitstatus.DiffBaseCommit)
	case c.Staged:
		return string(gitstatus.DiffBaseStaged)
	default:
		return ""
	}
}

type diffKey struct{ base, against, commit string }

// files keeps the diff of each commented file once per comparison: the one
// the view showed when there is one, else one read now and marked late.
func (r *reviewRecorder) files(ctx context.Context, sessionID string, comments []DiffCommentInput, seen []SeenDiff) []review.ArchivedFile {
	type seenKey struct {
		diffKey
		path string
	}
	shown := make(map[seenKey]SeenDiff, len(seen))
	for _, s := range seen {
		shown[seenKey{diffKey{s.Base, s.Against, s.Commit}, s.Path}] = s
	}

	var out []review.ArchivedFile
	done := map[seenKey]bool{}
	missing := map[diffKey][]string{}
	var order []diffKey
	for _, c := range comments {
		base := comparisonOf(c)
		if c.Path == "" || base == "" {
			continue
		}
		k := seenKey{diffKey{base, c.Against, c.Commit}, c.Path}
		if done[k] {
			continue
		}
		done[k] = true
		if s, ok := shown[k]; ok {
			out = append(out, archivedFile(s.Path, k.diffKey, review.ArchiveCaptureSeen, s.State, s.Text))
			continue
		}
		if _, ok := missing[k.diffKey]; !ok {
			order = append(order, k.diffKey)
		}
		missing[k.diffKey] = append(missing[k.diffKey], c.Path)
	}

	for _, k := range order {
		base, err := gitstatus.ParseDiffBase(k.base)
		if err != nil {
			r.log.Debug().Str("base", k.base).Msg("archiving a comment from an unknown comparison without its diff")
			continue
		}
		diffs, err := r.deps.Sessions.SessionFileDiffs(ctx, sessionID, gitstatus.DiffTarget{Base: base, Against: k.against, Commit: k.commit}, missing[k])
		if err != nil {
			r.log.Debug().Err(err).Str("session", sessionID).Msg("archiving comments without the diffs the view did not hold")
			continue
		}
		for _, d := range diffs {
			out = append(out, archivedFile(d.Path, k, review.ArchiveCaptureLate, string(d.State), d.Text))
		}
	}
	return out
}

func archivedFile(path string, k diffKey, captured review.ArchiveCapture, state, text string) review.ArchivedFile {
	if state != string(gitstatus.FileDiffStateText) {
		text = ""
	}
	return review.ArchivedFile{Path: path, Comparison: k.base, Against: k.against, Commit: k.commit, Captured: captured, State: state, Diff: text}
}

// Prune deletes what the setting no longer keeps: everything when it is off,
// nothing when it is forever.
func (r *reviewRecorder) Prune(ctx context.Context) error {
	archive := r.deps.Archive()
	if archive == nil {
		return nil
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	keep, err := r.keep(ctx)
	if err != nil {
		return Wrap(err, KindInternal, "reading review.keep_sent")
	}
	before, prune := keep.PruneBefore(r.now())
	if !prune {
		return nil
	}
	_, err = archive.Prune(ctx, before)
	return err
}

// Start prunes at once, then every reviewPruneInterval, until Stop.
func (r *reviewRecorder) Start(ctx context.Context) {
	r.mu.Lock()
	if r.started || r.stopped {
		r.mu.Unlock()
		return
	}
	r.started = true
	r.mu.Unlock()

	go func() {
		defer close(r.done)
		ticker := time.NewTicker(reviewPruneInterval)
		defer ticker.Stop()
		for {
			if err := r.Prune(ctx); err != nil {
				r.log.Warn().Err(err).Msg("review archive: prune failed")
			}
			select {
			case <-ctx.Done():
				return
			case <-r.stop:
				return
			case <-ticker.C:
			}
		}
	}()
}

// Stop ends the prune loop and waits for queued records, so the caller can
// close hive.db after it.
func (r *reviewRecorder) Stop() {
	if r == nil {
		return
	}
	r.mu.Lock()
	started := r.started
	r.stopped = true
	r.mu.Unlock()
	if started {
		r.stopOnce.Do(func() { close(r.stop) })
		<-r.done
	}
	r.pending.Wait()
}

// buildReviewRecorder reads sessions through SessionsService, so a server's
// session is read on its server, and the setting live from settings.yaml.
func (a *App) buildReviewRecorder(logger zerolog.Logger) *reviewRecorder {
	return newReviewRecorder(reviewRecorderDeps{
		Archive: func() *reviewarchive.Service {
			if a.hive == nil {
				return nil
			}
			return a.hive.ReviewArchive()
		},
		Sessions: a.Sessions,
		Head: func(ctx context.Context, sessionID string, sess session.Session, changes gitstatus.Changes) string {
			if ref, err := session.ParseRef(sessionID, session.LocalServer); err == nil && ref.Server == session.LocalServer && a.hive != nil && sess.Path != "" {
				head, err := a.hive.Git().ResolveCommit(ctx, sess.Path, "HEAD")
				if err == nil {
					return head
				}
				logger.Debug().Err(err).Str("session", sessionID).Msg("archiving a review without its HEAD")
			}
			if len(changes.Commits) > 0 {
				return changes.Commits[0].ID
			}
			return ""
		},
		CodeAgent: func(ctx context.Context, sessionID string) string {
			targets, err := a.Review.codeTargets(ctx, sessionID)
			if err != nil {
				logger.Debug().Err(err).Str("session", sessionID).Msg("archiving a review without its coding agent")
				return ""
			}
			for _, t := range targets {
				if t.tool != "" {
					return t.tool
				}
			}
			return ""
		},
		Keep:   a.Settings.ReviewKeepSent,
		Logger: logger,
	})
}
