package app

import (
	"context"
	"strings"
	"time"

	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/internal/domain/terminal"
)

// DiffCommentInput is a comment on rows of a session's diff, on one file as a
// whole, or on the changes as a whole, as Kind says. Unlike a Drive comment it
// stays in the frontend until it is sent: the lines it points at move whenever
// the agent edits the file, so nothing here keeps it in hive.db.
type DiffCommentInput struct {
	Kind      string `json:"kind,omitempty"` // "" (rows) | file | review
	Path      string `json:"path"`
	StartSide string `json:"startSide"` // additions | deletions
	StartLine int    `json:"startLine"`
	EndSide   string `json:"endSide"` // additions | deletions
	EndLine   int    `json:"endLine"`
	Quote     string `json:"quote"`
	Text      string `json:"text"`
	Commit    string `json:"commit,omitempty"`
	Staged    bool   `json:"staged,omitempty"`
	// ID is the comment's id in the frontend. The review archive keys it by
	// this; delivery does not read it, nor Base, Against or Agent.
	ID string `json:"id,omitempty"`
	// Base is the comparison the comment was made in, a gitstatus.DiffBase,
	// and Against the ref a branch comparison chose.
	Base    string `json:"base,omitempty"`
	Against string `json:"against,omitempty"`
	// Agent is set on an agent's comment. Text then holds the lead and replies
	// the session's agent reads, and Agent the parts apart.
	Agent *AgentCommentOrigin `json:"agent,omitempty"`
}

// AgentCommentOrigin is an agent review comment as the review archive keeps
// it: the reviewer's words, and the thread the user wrote under them.
type AgentCommentOrigin struct {
	CommentID string       `json:"commentId"`
	Author    string       `json:"author"`
	Agent     string       `json:"agent,omitempty"`
	Severity  string       `json:"severity"`
	Text      string       `json:"text"`
	Replies   []ReplyInput `json:"replies,omitempty"`
}

type ReplyInput struct {
	Author string `json:"author"`
	Text   string `json:"text"`
}

// ChangesTargets lists the agents of one Code session.
func (s *ReviewService) ChangesTargets(ctx context.Context, sessionID string) ([]AgentTarget, error) {
	code, err := s.codeTargets(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	targets := make([]AgentTarget, 0, len(code))
	for _, t := range code {
		targets = append(targets, t.AgentTarget)
	}
	return targets, nil
}

// ChangesFeedback formats comments on a session's changes, for the clipboard
// when they cannot be delivered. It reads nothing of the session, so it still
// works for one that has been deleted.
func (s *ReviewService) ChangesFeedback(_ context.Context, comments []DiffCommentInput) (string, error) {
	converted, err := diffComments(comments)
	if err != nil {
		return "", err
	}
	return review.DiffFeedback(converted), nil
}

// SendChanges pastes the feedback into one of the session's agent panes and
// submits it. The frontend clears its comments only when this succeeds. seen
// is the diffs the view showed of the commented files; the review archive
// keeps them, in the background, once the paste has landed.
func (s *ReviewService) SendChanges(ctx context.Context, sessionID, pane string, comments []DiffCommentInput, seen []SeenDiff) error {
	text, err := s.ChangesFeedback(ctx, comments)
	if err != nil {
		return err
	}
	if text == "" {
		return Errorf(KindInvalid, "there is no feedback to send")
	}
	target, err := s.deliver(ctx, AgentTargetRef{Kind: AgentTargetSession, ID: sessionID, Pane: pane}, text)
	if err != nil {
		return err
	}
	if s.archive != nil {
		s.archive.Record(ctx, review.ArchiveEventSent, sessionID, target.tool, comments, seen)
	}
	return nil
}

// deliver resolves the target again, because the pick may be minutes old, and
// refuses an agent on a prompt, because the Enter would answer it.
func (s *ReviewService) deliver(ctx context.Context, to AgentTargetRef, text string) (resolvedTarget, error) {
	target, err := s.resolveTarget(ctx, to)
	if err != nil {
		return resolvedTarget{}, err
	}
	if target.Status == string(terminal.StatusApproval) {
		return resolvedTarget{}, Errorf(KindConflict, "%s is waiting on a prompt", target.Label)
	}
	if target.server == "" {
		return target, Wrap(s.input.SendText(ctx, target.deliverTo, []byte(text), s.submitDelay), KindInternal, "sending the feedback to %s", target.Label)
	}
	input, err := s.servers.Input(ctx, target.server)
	if err != nil {
		return resolvedTarget{}, err
	}
	// ssh to a frozen server blocks until its keepalive gives up, and the
	// Send button waits on this call.
	ctx, cancel := context.WithTimeout(ctx, serverSendTimeout+s.submitDelay)
	defer cancel()
	if err := input.SendText(ctx, target.deliverTo, []byte(text), s.submitDelay); err != nil {
		return resolvedTarget{}, serverError(err, KindUnavailable, "sending the feedback to %s on server %q", target.Label, target.server)
	}
	return target, nil
}

// serverSendTimeout bounds the three tmux commands of a send over ssh.
const serverSendTimeout = 15 * time.Second

func diffComments(comments []DiffCommentInput) ([]review.DiffComment, error) {
	converted := make([]review.DiffComment, 0, len(comments))
	for _, c := range comments {
		text := strings.TrimSpace(c.Text)
		kind := review.DiffCommentKind(c.Kind)
		switch kind {
		case review.DiffCommentReview:
			if text == "" {
				return nil, Errorf(KindInvalid, "an overall comment needs text")
			}
			converted = append(converted, review.DiffComment{Kind: kind, Text: text})
			continue
		case review.DiffCommentFile, review.DiffCommentLines:
		default:
			return nil, Errorf(KindInvalid, "a comment has an unknown kind %q", c.Kind)
		}
		switch {
		case c.Path == "":
			return nil, Errorf(KindInvalid, "a comment needs a file")
		case text == "":
			return nil, Errorf(KindInvalid, "a comment on %s needs text", c.Path)
		case kind == review.DiffCommentFile:
			converted = append(converted, review.DiffComment{Kind: kind, Path: c.Path, Text: text, Commit: c.Commit, Staged: c.Staged})
			continue
		case c.StartLine < 1 || c.EndLine < 1:
			return nil, Errorf(KindInvalid, "lines %d-%d of %s are not a range", c.StartLine, c.EndLine, c.Path)
		case !validDiffSide(review.DiffSide(c.StartSide)) || !validDiffSide(review.DiffSide(c.EndSide)):
			return nil, Errorf(KindInvalid, "a comment on %s has an unknown diff side", c.Path)
		}
		converted = append(converted, review.DiffComment{
			Path:      c.Path,
			StartSide: review.DiffSide(c.StartSide),
			StartLine: c.StartLine,
			EndSide:   review.DiffSide(c.EndSide),
			EndLine:   c.EndLine,
			Quote:     c.Quote,
			Text:      text,
			Commit:    c.Commit,
			Staged:    c.Staged,
		})
	}
	return converted, nil
}

func validDiffSide(side review.DiffSide) bool {
	return side == review.DiffSideAdditions || side == review.DiffSideDeletions
}
