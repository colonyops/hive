package review

import (
	"context"
	"time"
)

// ArchiveEvent says what put a review in the archive.
type ArchiveEvent string

const (
	// ArchiveEventSent is a review the user sent to the session's agent.
	ArchiveEventSent ArchiveEvent = "sent"
	// ArchiveEventDismissed is agent comments the user dismissed.
	ArchiveEventDismissed ArchiveEvent = "dismissed"
)

// ArchiveSource says who wrote an archived comment.
type ArchiveSource string

const (
	ArchiveSourceHuman ArchiveSource = "human"
	ArchiveSourceAgent ArchiveSource = "agent"
)

// ArchiveOutcome is what became of an archived comment: a human's own comment
// is sent, and an agent's is accepted (sent on by the user) or dismissed.
type ArchiveOutcome string

const (
	ArchiveOutcomeSent      ArchiveOutcome = "sent"
	ArchiveOutcomeAccepted  ArchiveOutcome = "accepted"
	ArchiveOutcomeDismissed ArchiveOutcome = "dismissed"
)

func (o ArchiveOutcome) Valid() bool {
	return o == ArchiveOutcomeSent || o == ArchiveOutcomeAccepted || o == ArchiveOutcomeDismissed
}

// ArchiveCapture says where an archived file diff came from.
type ArchiveCapture string

const (
	// ArchiveCaptureSeen is the diff the Diff view showed when the user acted.
	ArchiveCaptureSeen ArchiveCapture = "seen"
	// ArchiveCaptureLate was read after delivery, so it may hold the agent's
	// later edits.
	ArchiveCaptureLate ArchiveCapture = "late"
)

// ArchivedReview is review feedback a human gave on a session's changes, kept
// for agents that learn from it. It outlives the session: the session fields
// are copies, and any of them may be empty when they could not be read.
type ArchivedReview struct {
	ID          string
	Event       ArchiveEvent
	SessionID   string
	SessionName string
	Remote      string
	Branch      string
	// BaseRef is the ref the branch comparison used, by name.
	BaseRef string
	// Head is the session's HEAD commit when the record was made.
	Head string
	// CodeAgent is the coding agent of the session (claude, codex, pi): the
	// one whose code the review is about.
	CodeAgent  string
	RecordedAt time.Time
	Comments   []ArchivedComment
	Files      []ArchivedFile
}

// ArchivedComment is one comment of an archived review. Key is the comment's
// id where it was made, so a review that was restored and sent again repeats
// its keys. Text is the comment alone; Replies is the thread under an agent
// comment.
type ArchivedComment struct {
	Key           string
	Source        ArchiveSource
	Outcome       ArchiveOutcome
	Author        string
	ReviewerAgent string
	Severity      Severity
	Kind          DiffCommentKind
	Path          string
	// Comparison is the gitstatus diff base the comment's lines count in, and
	// Against the ref a branch comparison chose instead of the default branch.
	Comparison string
	Against    string
	Commit     string
	StartSide  DiffSide
	StartLine  int
	EndSide    DiffSide
	EndLine    int
	Quote      string
	Text       string
	Replies    []ArchivedReply
}

type ArchivedReply struct {
	Author string `json:"author"`
	Text   string `json:"text"`
}

// ArchivedFile is the diff of one commented file in one comparison. State is
// the gitstatus file diff state; Diff is empty unless it is text. Clipped says
// Diff was cut to fit the archive.
type ArchivedFile struct {
	Path       string
	Comparison string
	Against    string
	Commit     string
	Captured   ArchiveCapture
	State      string
	Diff       string
	Clipped    bool
}

// ArchiveFilter selects archived reviews, newest first. Zero fields select
// everything. Repo matches any part of the remote. Outcome keeps only reviews
// with a comment of that outcome, and only those comments.
type ArchiveFilter struct {
	Since time.Time
	// Before, when set, keeps only records made before it, to page back
	// from the oldest record of the previous page.
	Before    time.Time
	Repo      string
	CodeAgent string
	Outcome   ArchiveOutcome
	WithDiffs bool
	Limit     int
}

type ArchiveStore interface {
	// InsertArchivedReview stores r with its comments and files in one
	// transaction.
	InsertArchivedReview(ctx context.Context, r ArchivedReview) error

	ListArchivedReviews(ctx context.Context, f ArchiveFilter) ([]ArchivedReview, error)

	// DeleteArchivedReviewsBefore removes every review recorded before the
	// time and returns how many.
	DeleteArchivedReviewsBefore(ctx context.Context, before time.Time) (int, error)
}
