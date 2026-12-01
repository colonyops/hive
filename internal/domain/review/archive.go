package review

import "time"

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
// as a JSON file for agents that learn from it. The JSON field names are the
// file format agents read. It outlives the session: the session fields are
// copies, and any of them may be empty when they could not be read.
type ArchivedReview struct {
	ID          string       `json:"id"`
	Event       ArchiveEvent `json:"event"`
	SessionID   string       `json:"sessionId"`
	SessionName string       `json:"sessionName,omitempty"`
	Remote      string       `json:"remote,omitempty"`
	Branch      string       `json:"branch,omitempty"`
	// BaseRef is the ref the branch comparison used, by name.
	BaseRef string `json:"baseRef,omitempty"`
	// Head is the session's HEAD commit when the record was made.
	Head string `json:"head,omitempty"`
	// CodeAgent is the coding agent of the session (claude, codex, pi): the
	// one whose code the review is about.
	CodeAgent  string            `json:"codeAgent,omitempty"`
	RecordedAt time.Time         `json:"recordedAt"`
	Comments   []ArchivedComment `json:"comments"`
	Files      []ArchivedFile    `json:"files,omitempty"`
}

// ArchivedComment is one comment of an archived review. Key is the comment's
// id where it was made, so a review that was restored and sent again repeats
// its keys. Text is the comment alone; Replies is the thread under an agent
// comment.
type ArchivedComment struct {
	Key           string          `json:"key"`
	Source        ArchiveSource   `json:"source"`
	Outcome       ArchiveOutcome  `json:"outcome"`
	Author        string          `json:"author,omitempty"`
	ReviewerAgent string          `json:"reviewerAgent,omitempty"`
	Severity      Severity        `json:"severity,omitempty"`
	Kind          DiffCommentKind `json:"kind,omitempty"`
	Path          string          `json:"path,omitempty"`
	// Comparison is the gitstatus diff base the comment's lines count in, and
	// Against the ref a branch comparison chose instead of the default branch.
	Comparison string          `json:"comparison,omitempty"`
	Against    string          `json:"against,omitempty"`
	Commit     string          `json:"commit,omitempty"`
	StartSide  DiffSide        `json:"startSide,omitempty"`
	StartLine  int             `json:"startLine,omitempty"`
	EndSide    DiffSide        `json:"endSide,omitempty"`
	EndLine    int             `json:"endLine,omitempty"`
	Quote      string          `json:"quote,omitempty"`
	Text       string          `json:"text"`
	Replies    []ArchivedReply `json:"replies,omitempty"`
}

type ArchivedReply struct {
	Author string `json:"author"`
	Text   string `json:"text"`
}

// ArchivedFile is the diff of one commented file in one comparison. State is
// the gitstatus file diff state; Diff is empty unless it is text. Clipped says
// Diff was cut to fit the archive.
type ArchivedFile struct {
	Path       string         `json:"path"`
	Comparison string         `json:"comparison"`
	Against    string         `json:"against,omitempty"`
	Commit     string         `json:"commit,omitempty"`
	Captured   ArchiveCapture `json:"captured"`
	State      string         `json:"state"`
	Diff       string         `json:"diff,omitempty"`
	Clipped    bool           `json:"clipped,omitempty"`
}
