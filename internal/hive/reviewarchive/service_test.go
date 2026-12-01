package reviewarchive

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/internal/store"
	"github.com/colonyops/hive/internal/store/db"
)

func TestRecordClipsLargeDiffsOnALine(t *testing.T) {
	t.Parallel()
	svc := NewService(zerolog.Nop(), store.NewReviewArchiveStore(db.OpenForTest(t)))
	svc.now = func() time.Time { return time.Unix(100, 0) }

	big := strings.Repeat("+line of code\n", MaxDiffBytes/10)
	stored, err := svc.Record(t.Context(), review.ArchivedReview{
		Event: review.ArchiveEventSent, SessionID: "s1",
		Files: []review.ArchivedFile{{Path: "a.go", Comparison: "branch", Captured: review.ArchiveCaptureSeen, State: "text", Diff: big}},
	})
	require.NoError(t, err)
	assert.NotEmpty(t, stored.ID)
	assert.Equal(t, time.Unix(100, 0), stored.RecordedAt)

	got, err := svc.List(t.Context(), review.ArchiveFilter{WithDiffs: true})
	require.NoError(t, err)
	require.Len(t, got, 1)
	f := got[0].Files[0]
	assert.True(t, f.Clipped)
	assert.LessOrEqual(t, len(f.Diff), MaxDiffBytes)
	assert.True(t, strings.HasSuffix(f.Diff, "\n"), "clipped on a line boundary")
}

func TestClipKeepsWholeRunes(t *testing.T) {
	t.Parallel()
	got, clipped := clip(strings.Repeat("é", 10), 5)
	assert.True(t, clipped)
	assert.True(t, utf8.ValidString(got))
	assert.Equal(t, "éé", got)
}

func TestPruneRemovesOnlyOlderRecords(t *testing.T) {
	t.Parallel()
	svc := NewService(zerolog.Nop(), store.NewReviewArchiveStore(db.OpenForTest(t)))
	for _, at := range []int64{10, 30} {
		svc.now = func() time.Time { return time.Unix(at, 0) }
		_, err := svc.Record(t.Context(), review.ArchivedReview{Event: review.ArchiveEventSent, SessionID: "s1"})
		require.NoError(t, err)
	}
	n, err := svc.Prune(t.Context(), time.Unix(20, 0))
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}
