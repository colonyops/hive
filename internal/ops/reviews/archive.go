package reviews

import (
	"time"

	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/internal/ops"
)

const (
	DefaultArchiveLimit = 100
	MaxArchiveLimit     = 1000
)

type ReviewArchiveListIn struct {
	Since     string `json:"since,omitempty"     jsonschema:"Only records at or after this time: RFC 3339, or a duration back from now such as 168h."`
	Before    string `json:"before,omitempty"    jsonschema:"Only records before this time, in the same forms as since. Set it to the oldest recordedAt of the previous page to page back."`
	Repo      string `json:"repo,omitempty"      jsonschema:"Only records whose repository remote contains this text, ignoring case, such as colonyops/hive."`
	CodeAgent string `json:"codeAgent,omitempty" jsonschema:"Only records about code written by this agent, such as claude, codex or pi."`
	Outcome   string `json:"outcome,omitempty"   jsonschema:"Only records with a comment of this outcome, and only those comments: sent (a human's own comment), accepted (an agent comment the human sent on) or dismissed (an agent comment the human rejected)."`
	WithDiffs bool   `json:"withDiffs,omitempty" jsonschema:"Include the diff of each commented file. Large; ask for it when you read the code the comments are about."`
	Limit     int    `json:"limit,omitempty"     jsonschema:"At most this many records, newest first. Default 100, at most 1000."`
}

var ReviewArchiveList = ops.Spec[ReviewArchiveListIn]{
	Name: "review_archive.list", Owner: ops.OwnerEngine, Effect: ops.EffectRead, Toolset: Toolset,
	Summary: "Read the review feedback humans gave on agents' code",
	Guidance: "List the review feedback Hive Desktop kept from its Diff view, newest first, to find what humans correct " +
		"again and again in agent-written code and turn it into lint rules, tests or tooling. A sent record is a review " +
		"the human sent to the session's agent: their own comments (outcome sent) and the agent review comments they " +
		"passed on (accepted). A dismissed record holds agent review comments the human rejected, with any replies. " +
		"Each record names the repository, branch and the coding agent whose code it reviewed. With withDiffs, files " +
		"hold each commented file's diff: captured seen is the diff the human looked at, late was read after the " +
		"agent got the review and may include its fixes. Hive Desktop records on its own machine, kept for as long as " +
		"its Keep sent reviews setting says, so the list is empty elsewhere or with the setting off. Page back with before.",
	Fields: ops.Constraints{"outcome": {Enum: []string{
		string(review.ArchiveOutcomeSent), string(review.ArchiveOutcomeAccepted), string(review.ArchiveOutcomeDismissed),
	}}},
}

type ReviewArchiveListOut struct {
	Reviews []ReviewArchiveOut `json:"reviews"`
}

// JSONLines prints one review per line on the CLI.
func (o ReviewArchiveListOut) JSONLines() []any {
	out := make([]any, len(o.Reviews))
	for i, r := range o.Reviews {
		out[i] = r
	}
	return out
}

type ReviewArchiveOut struct {
	ID          string                    `json:"id"`
	Event       string                    `json:"event"                 jsonschema:"sent or dismissed."`
	SessionID   string                    `json:"sessionId"`
	SessionName string                    `json:"sessionName,omitempty"`
	Remote      string                    `json:"remote,omitempty"`
	Branch      string                    `json:"branch,omitempty"`
	BaseRef     string                    `json:"baseRef,omitempty"     jsonschema:"The ref the branch was compared with."`
	Head        string                    `json:"head,omitempty"        jsonschema:"The session's HEAD commit when the record was made, if known."`
	CodeAgent   string                    `json:"codeAgent,omitempty"   jsonschema:"The coding agent whose code was reviewed, if known."`
	RecordedAt  time.Time                 `json:"recordedAt"`
	Comments    []ReviewArchiveCommentOut `json:"comments"`
	Files       []ReviewArchiveFileOut    `json:"files,omitempty"`
}

type ReviewArchiveCommentOut struct {
	Key           string                 `json:"key"                     jsonschema:"The comment's id where it was made. A review sent again repeats it."`
	Source        string                 `json:"source"                  jsonschema:"human or agent."`
	Outcome       string                 `json:"outcome"`
	Author        string                 `json:"author"`
	ReviewerAgent string                 `json:"reviewerAgent,omitempty"`
	Severity      string                 `json:"severity,omitempty"`
	Kind          string                 `json:"kind"                    jsonschema:"lines, file or review (about the changes as a whole)."`
	Path          string                 `json:"path,omitempty"`
	Comparison    string                 `json:"comparison,omitempty"    jsonschema:"What the lines count in: branch, uncommitted, staged, unstaged or commit."`
	Against       string                 `json:"against,omitempty"       jsonschema:"The ref a branch comparison chose, when not the default branch."`
	Commit        string                 `json:"commit,omitempty"`
	StartSide     string                 `json:"startSide,omitempty"`
	StartLine     int                    `json:"startLine,omitempty"`
	EndSide       string                 `json:"endSide,omitempty"`
	EndLine       int                    `json:"endLine,omitempty"`
	Quote         string                 `json:"quote,omitempty"`
	Text          string                 `json:"text"`
	Replies       []review.ArchivedReply `json:"replies,omitempty"`
}

type ReviewArchiveFileOut struct {
	Path       string `json:"path"`
	Comparison string `json:"comparison"`
	Against    string `json:"against,omitempty"`
	Commit     string `json:"commit,omitempty"`
	Captured   string `json:"captured"          jsonschema:"seen: the diff the human looked at. late: read after delivery."`
	State      string `json:"state"             jsonschema:"text, or why there is no diff: binary, truncated, unavailable, gone or error."`
	Diff       string `json:"diff,omitempty"`
	Clipped    bool   `json:"clipped,omitempty" jsonschema:"The diff was cut short to fit the archive."`
}

func ArchiveOutOf(r review.ArchivedReview) ReviewArchiveOut {
	comments := make([]ReviewArchiveCommentOut, 0, len(r.Comments))
	for _, c := range r.Comments {
		kind := string(c.Kind)
		if c.Kind == review.DiffCommentLines {
			kind = KindLines
		}
		comments = append(comments, ReviewArchiveCommentOut{
			Key: c.Key, Source: string(c.Source), Outcome: string(c.Outcome), Author: c.Author,
			ReviewerAgent: c.ReviewerAgent, Severity: string(c.Severity), Kind: kind, Path: c.Path,
			Comparison: c.Comparison, Against: c.Against, Commit: c.Commit,
			StartSide: string(c.StartSide), StartLine: c.StartLine, EndSide: string(c.EndSide), EndLine: c.EndLine,
			Quote: c.Quote, Text: c.Text, Replies: c.Replies,
		})
	}
	var files []ReviewArchiveFileOut
	for _, f := range r.Files {
		files = append(files, ReviewArchiveFileOut{
			Path: f.Path, Comparison: f.Comparison, Against: f.Against, Commit: f.Commit, Captured: string(f.Captured),
			State: f.State, Diff: f.Diff, Clipped: f.Clipped,
		})
	}
	return ReviewArchiveOut{
		ID: r.ID, Event: string(r.Event), SessionID: r.SessionID, SessionName: r.SessionName,
		Remote: r.Remote, Branch: r.Branch, BaseRef: r.BaseRef, Head: r.Head, CodeAgent: r.CodeAgent,
		RecordedAt: r.RecordedAt, Comments: comments, Files: files,
	}
}
