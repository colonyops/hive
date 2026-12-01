package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/internal/ops"
)

func TestReviewArchiveListPrintsOneRecordPerLine(t *testing.T) {
	a := testApp(t)
	ctx := t.Context()
	record := func(outcome review.ArchiveOutcome, text string) {
		t.Helper()
		_, err := a.ReviewArchive().Record(ctx, review.ArchivedReview{
			Event: review.ArchiveEventSent, SessionID: "s1", SessionName: "feature", Remote: "git@github.com:colonyops/hive.git",
			CodeAgent: "claude",
			Comments: []review.ArchivedComment{{
				Key: text, Source: review.ArchiveSourceHuman, Outcome: outcome, Author: "you", Kind: review.DiffCommentFile,
				Path: "a.go", Comparison: "branch", Text: text,
			}},
			Files: []review.ArchivedFile{{Path: "a.go", Comparison: "branch", Captured: review.ArchiveCaptureSeen, State: "text", Diff: "+x"}},
		})
		require.NoError(t, err)
	}
	record(review.ArchiveOutcomeDismissed, "rejected")
	record(review.ArchiveOutcomeSent, "mine")

	out, err := runRoot(t, driveRoot(a), "review", "archive", "list", "--outcome", "dismissed", "--repo", "colonyops/hive", "--limit", "1")
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	require.Len(t, lines, 1)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &got))
	assert.Equal(t, "claude", got["codeAgent"])
	assert.NotContains(t, got, "files", "diffs only on request")
	comments := got["comments"].([]any)
	require.Len(t, comments, 1)
	assert.Equal(t, "rejected", comments[0].(map[string]any)["text"])

	out, err = runRoot(t, driveRoot(a), "review", "archive", "list", "--with-diffs")
	require.NoError(t, err)
	assert.Len(t, strings.Split(strings.TrimSpace(out), "\n"), 2)
	assert.Contains(t, out, `"captured":"seen"`)
}

func TestReviewArchiveListRefusesABadSince(t *testing.T) {
	_, err := runRoot(t, driveRoot(testApp(t)), "review", "archive", "list", "--since", "last week")
	require.Error(t, err)
	assert.Equal(t, ops.KindInvalid, ErrorKind(err))
}
