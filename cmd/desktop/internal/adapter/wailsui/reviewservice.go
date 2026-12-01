package wailsui

import (
	"context"

	"github.com/rs/zerolog"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/colonyops/hive/cmd/desktop/internal/app"
	"github.com/colonyops/hive/internal/platform/observe"
	"github.com/colonyops/hive/pkg/logutils"
)

// ReviewService exposes comments on Drive Markdown documents and their
// delivery as feedback, to the clipboard or to a running agent, and agents'
// reviews of a session's diff. space and path name a document the way
// DriveService does.
type ReviewService struct {
	review *app.ReviewService
	diffs  *app.DiffReviewsService
	logger zerolog.Logger
}

func NewReviewService(r *app.ReviewService, diffs *app.DiffReviewsService, logger zerolog.Logger) *ReviewService {
	return &ReviewService{review: r, diffs: diffs, logger: logutils.Component(logger, "wails.review")}
}

func (s *ReviewService) Review(ctx context.Context, space, path string) (DocumentReviewWire, error) {
	r, err := s.review.Review(ctx, space, path)
	if err != nil {
		return DocumentReviewWire{}, s.fail(ctx, "review", err)
	}
	return documentReviewWireOf(r), nil
}

func (s *ReviewService) AddComment(ctx context.Context, space, path string, in app.CommentInput) (_ CommentWire, err error) {
	ctx, span := startReviewCommand(ctx, "add-comment", space, path)
	defer observe.End(span, &err)
	c, err := s.review.AddComment(ctx, space, path, in)
	if err != nil {
		return CommentWire{}, s.fail(ctx, "add-comment", err)
	}
	return commentWireOf(c), nil
}

func (s *ReviewService) UpdateComment(ctx context.Context, space, path, id, text string) (err error) {
	ctx, span := startReviewCommand(ctx, "update-comment", space, path)
	defer observe.End(span, &err)
	return s.fail(ctx, "update-comment", s.review.UpdateComment(ctx, space, path, id, text))
}

func (s *ReviewService) DeleteComment(ctx context.Context, space, path, id string) (err error) {
	ctx, span := startReviewCommand(ctx, "delete-comment", space, path)
	defer observe.End(span, &err)
	return s.fail(ctx, "delete-comment", s.review.DeleteComment(ctx, space, path, id))
}

// Feedback is the open review as the text an agent reads, with note leading.
func (s *ReviewService) Feedback(ctx context.Context, space, path, note string) (string, error) {
	text, err := s.review.Feedback(ctx, space, path, note)
	return text, s.fail(ctx, "feedback", err)
}

func (s *ReviewService) Clear(ctx context.Context, space, path string) (err error) {
	ctx, span := startReviewCommand(ctx, "clear", space, path)
	defer observe.End(span, &err)
	return s.fail(ctx, "clear", s.review.Clear(ctx, space, path))
}

// AgentTargets lists the agents Send can deliver to.
func (s *ReviewService) AgentTargets(ctx context.Context) ([]app.AgentTarget, error) {
	targets, err := s.review.AgentTargets(ctx)
	if err != nil {
		return nil, s.fail(ctx, "agent-targets", err)
	}
	return targets, nil
}

// Send pastes the feedback into the agent's pane, submits it, and clears the
// review. The review stays when delivery fails.
func (s *ReviewService) Send(ctx context.Context, space, path, note string, to app.AgentTargetRef) (err error) {
	ctx, span := startReviewCommand(ctx, "send", space, path)
	defer observe.End(span, &err)
	return s.fail(ctx, "send", s.review.Send(ctx, space, path, note, to))
}

// ChangesTargets lists the agents of one Code session.
func (s *ReviewService) ChangesTargets(ctx context.Context, sessionID string) ([]app.AgentTarget, error) {
	targets, err := s.review.ChangesTargets(ctx, sessionID)
	if err != nil {
		return nil, s.fail(ctx, "changes-targets", err)
	}
	return targets, nil
}

// ChangesFeedback builds the text SendChanges delivers, for the clipboard.
func (s *ReviewService) ChangesFeedback(ctx context.Context, comments []app.DiffCommentInput) (string, error) {
	text, err := s.review.ChangesFeedback(ctx, comments)
	if err != nil {
		return "", s.fail(ctx, "changes-feedback", err)
	}
	return text, nil
}

// SendChanges pastes feedback on a session's changes into its agent's pane and
// submits it. seen is the diffs the view showed of the commented files.
func (s *ReviewService) SendChanges(ctx context.Context, sessionID, pane string, comments []app.DiffCommentInput, seen []app.SeenDiff) (err error) {
	ctx, span := startReviewCommand(ctx, "send-changes", "", sessionID)
	defer observe.End(span, &err)
	return s.fail(ctx, "send-changes", s.review.SendChanges(ctx, sessionID, pane, comments, seen))
}

// DiffReviews lists the agent reviews of a session's branch diff, oldest first.
func (s *ReviewService) DiffReviews(ctx context.Context, sessionID string) ([]DiffReviewWire, error) {
	list, err := s.diffs.List(ctx, sessionID)
	if err != nil {
		return nil, s.fail(ctx, "diff-reviews", err)
	}
	out := make([]DiffReviewWire, 0, len(list))
	for _, r := range list {
		out = append(out, diffReviewWireOf(r))
	}
	return out, nil
}

// DismissDiffComment removes an agent comment the user rejected, and keeps it
// in the review archive.
func (s *ReviewService) DismissDiffComment(ctx context.Context, sessionID string, comment app.DiffCommentInput) (err error) {
	ctx, span := startReviewCommand(ctx, "dismiss-diff-comment", "", sessionID)
	if comment.Agent != nil {
		span.SetAttributes(attribute.String("review.comment_id", comment.Agent.CommentID))
	}
	defer observe.End(span, &err)
	return s.fail(ctx, "dismiss-diff-comment", s.diffs.Dismiss(ctx, sessionID, comment))
}

// DropDiffComment removes an agent comment that Send delivered.
func (s *ReviewService) DropDiffComment(ctx context.Context, sessionID, commentID string) (err error) {
	ctx, span := startReviewCommand(ctx, "drop-diff-comment", "", sessionID)
	span.SetAttributes(attribute.String("review.comment_id", commentID))
	defer observe.End(span, &err)
	return s.fail(ctx, "drop-diff-comment", s.diffs.Drop(ctx, sessionID, commentID))
}

// DismissDiffReview removes one agent review of the session with all its
// comments. comments are those the view shows, for the review archive.
func (s *ReviewService) DismissDiffReview(ctx context.Context, sessionID, reviewID string, comments []app.DiffCommentInput) (err error) {
	ctx, span := startReviewCommand(ctx, "dismiss-diff-review", "", sessionID)
	span.SetAttributes(attribute.String("review.id", reviewID))
	defer observe.End(span, &err)
	return s.fail(ctx, "dismiss-diff-review", s.diffs.DismissReview(ctx, sessionID, reviewID, comments))
}

func startReviewCommand(ctx context.Context, command, space, path string) (context.Context, trace.Span) {
	return startCommand(ctx, "review "+command, space, path)
}

func (s *ReviewService) fail(ctx context.Context, command string, err error) error {
	if err == nil {
		return nil
	}
	if kind := app.KindOf(err); kind != app.KindInternal {
		s.logger.Debug().Ctx(ctx).Err(err).Str("command", command).Str("kind", string(kind)).Msg("review call refused")
		return err
	}
	s.logger.Error().Ctx(ctx).Err(err).Str("command", command).Msg("review call failed")
	return err
}
