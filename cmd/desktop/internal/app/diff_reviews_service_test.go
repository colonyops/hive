package app

import (
	"context"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/internal/hive"
)

type fakeServerReviews struct {
	reviews   map[string][]review.DiffReview
	dismissed []string
	err       error
}

func (f *fakeServerReviews) DiffReviews(_ context.Context, id string) ([]review.DiffReview, error) {
	return f.reviews[id], f.err
}

func (f *fakeServerReviews) DismissDiffComment(_ context.Context, commentID string) error {
	f.dismissed = append(f.dismissed, "comment:"+commentID)
	return f.err
}

func (f *fakeServerReviews) DismissDiffReview(_ context.Context, reviewID string) error {
	f.dismissed = append(f.dismissed, "review:"+reviewID)
	return f.err
}

type archivedCall struct {
	event     review.ArchiveEvent
	sessionID string
	codeAgent string
	comments  []DiffCommentInput
	seen      []SeenDiff
}

type fakeArchiver struct{ calls []archivedCall }

func (f *fakeArchiver) Record(_ context.Context, event review.ArchiveEvent, sessionID, codeAgent string, comments []DiffCommentInput, seen []SeenDiff) {
	f.calls = append(f.calls, archivedCall{event, sessionID, codeAgent, comments, seen})
}

func agentInputComment(id string, replies ...ReplyInput) DiffCommentInput {
	return DiffCommentInput{
		Path: "a.go", StartSide: "additions", StartLine: 3, EndSide: "additions", EndLine: 3, Base: "branch",
		Text:  "claude (issue): bad\n\nMy reply: no",
		Agent: &AgentCommentOrigin{CommentID: id, Author: "claude", Agent: "claude", Severity: "issue", Text: "bad", Replies: replies},
	}
}

func serverReviewsService(servers map[string]*fakeServerReviews, archive ...reviewArchiver) *DiffReviewsService {
	var a reviewArchiver
	if len(archive) > 0 {
		a = archive[0]
	}
	return newDiffReviewsService(DiffReviewsDeps{
		Archive: a,
		Engine:  func() *hive.Engine { return nil },
		Servers: func(name string) (serverDiffReviews, error) {
			if srv, ok := servers[name]; ok {
				return srv, nil
			}
			return nil, Errorf(KindNotFound, "server %q is not under servers: in config.yaml", name)
		},
		Logger: zerolog.Nop(),
	})
}

func TestDiffReviewsOfAServerSessionComeFromTheServer(t *testing.T) {
	srv := &fakeServerReviews{reviews: map[string][]review.DiffReview{"s1": {{ID: "r1", SessionID: "s1", Author: "claude"}}}}
	svc := serverReviewsService(map[string]*fakeServerReviews{"box": srv})

	got, err := svc.List(t.Context(), "box:s1")
	require.NoError(t, err)
	assert.Equal(t, []review.DiffReview{{ID: "r1", SessionID: "s1", Author: "claude"}}, got)

	require.NoError(t, svc.Dismiss(t.Context(), "box:s1", agentInputComment("c1")))
	require.NoError(t, svc.DismissReview(t.Context(), "box:s1", "r1", nil))
	require.NoError(t, svc.Drop(t.Context(), "box:s1", "c2"))
	assert.Equal(t, []string{"comment:c1", "review:r1", "comment:c2"}, srv.dismissed)

	_, err = svc.List(t.Context(), "nowhere:s1")
	assert.Equal(t, KindNotFound, KindOf(err))
}

func TestDiffReviewsOnAServerClassifyItsFailures(t *testing.T) {
	srv := &fakeServerReviews{err: review.ErrDiffReviewNotFound}
	svc := serverReviewsService(map[string]*fakeServerReviews{"box": srv})
	assert.Equal(t, KindNotFound, KindOf(svc.Dismiss(t.Context(), "box:s1", agentInputComment("c1"))), "a comment dismissed elsewhere is gone, not a fault")

	srv.err = errors.New("ssh: connection refused")
	_, err := svc.List(t.Context(), "box:s1")
	assert.Equal(t, KindUnavailable, KindOf(err))
	assert.ErrorContains(t, err, "connection refused", "the server's cause reaches the user")
}

// A dismissal is the user rejecting the comment, so the archive keeps it; a
// drop after Send is not, because SendChanges already archived it as accepted.
func TestDiffReviewsArchiveDismissalsButNotDrops(t *testing.T) {
	srv := &fakeServerReviews{}
	archive := &fakeArchiver{}
	svc := serverReviewsService(map[string]*fakeServerReviews{"box": srv}, archive)

	reply := ReplyInput{Author: "you", Text: "this is fine"}
	require.NoError(t, svc.Dismiss(t.Context(), "box:s1", agentInputComment("c1", reply)))
	require.NoError(t, svc.Drop(t.Context(), "box:s1", "c2"))
	require.NoError(t, svc.DismissReview(t.Context(), "box:s1", "r1", []DiffCommentInput{agentInputComment("c3"), agentInputComment("c4")}))

	require.Len(t, archive.calls, 2)
	assert.Equal(t, review.ArchiveEventDismissed, archive.calls[0].event)
	assert.Equal(t, "box:s1", archive.calls[0].sessionID)
	require.Len(t, archive.calls[0].comments, 1)
	assert.Equal(t, []ReplyInput{reply}, archive.calls[0].comments[0].Agent.Replies)
	assert.Len(t, archive.calls[1].comments, 2, "a dismissed review keeps every comment the view showed")

	srv.err = review.ErrDiffReviewNotFound
	require.Error(t, svc.Dismiss(t.Context(), "box:s1", agentInputComment("c5")))
	assert.Len(t, archive.calls, 2, "a failed dismissal records nothing")

	assert.Equal(t, KindInvalid, KindOf(svc.Dismiss(t.Context(), "box:s1", DiffCommentInput{Path: "a.go"})))
}

func TestDiffReviewsOfALocalSessionStayOffTheServers(t *testing.T) {
	svc := newDiffReviewsService(DiffReviewsDeps{
		Engine: func() *hive.Engine { return nil },
		Servers: func(string) (serverDiffReviews, error) {
			t.Fatal("asked a server for a local session")
			return nil, nil
		},
		Logger: zerolog.Nop(),
	})
	_, err := svc.List(t.Context(), "s1")
	assert.Equal(t, KindUnavailable, KindOf(err), "the closed engine answers, not a server")
}
