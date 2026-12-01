package reviewarchive

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/domain/review"
)

func newTestService(t *testing.T, at time.Time) *Service {
	t.Helper()
	svc := NewService(zerolog.Nop(), filepath.Join(t.TempDir(), "reviews"))
	svc.now = func() time.Time { return at }
	return svc
}

func readRecord(t *testing.T, path string) review.ArchivedReview {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var r review.ArchivedReview
	require.NoError(t, json.Unmarshal(data, &r))
	return r
}

func TestRecordWritesOneFilePerReviewUnderItsRepo(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 9, 30, 5, 0, time.UTC)
	svc := newTestService(t, at)

	path, err := svc.Record(t.Context(), review.ArchivedReview{
		Event: review.ArchiveEventSent, SessionID: "s1", Remote: "git@github.com:colonyops/hive.git",
		Comments: []review.ArchivedComment{{Key: "c1", Source: review.ArchiveSourceHuman, Outcome: review.ArchiveOutcomeSent, Text: "use a table test"}},
	})
	require.NoError(t, err)

	assert.Equal(t, filepath.Join(svc.Dir(), "colonyops", "hive"), filepath.Dir(path))
	assert.True(t, strings.HasPrefix(filepath.Base(path), "20261201T093005Z-"))
	got := readRecord(t, path)
	assert.NotEmpty(t, got.ID)
	assert.True(t, got.RecordedAt.Equal(at))
	assert.Equal(t, "use a table test", got.Comments[0].Text)
}

func TestRecordWithoutARepoGoesToUnknown(t *testing.T) {
	t.Parallel()
	svc := newTestService(t, time.Unix(100, 0))
	path, err := svc.Record(t.Context(), review.ArchivedReview{Event: review.ArchiveEventSent, SessionID: "s1"})
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(svc.Dir(), unknownRepoDir), filepath.Dir(path))
}

func TestRecordClipsLargeDiffsOnALine(t *testing.T) {
	t.Parallel()
	svc := newTestService(t, time.Unix(100, 0))

	big := strings.Repeat("+line of code\n", MaxDiffBytes/10)
	path, err := svc.Record(t.Context(), review.ArchivedReview{
		Event: review.ArchiveEventSent, SessionID: "s1",
		Files: []review.ArchivedFile{{Path: "a.go", Comparison: "branch", Captured: review.ArchiveCaptureSeen, State: "text", Diff: big}},
	})
	require.NoError(t, err)

	f := readRecord(t, path).Files[0]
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
	svc := newTestService(t, time.Unix(0, 0))
	var paths []string
	for _, at := range []int64{10, 30} {
		svc.now = func() time.Time { return time.Unix(at, 0) }
		path, err := svc.Record(t.Context(), review.ArchivedReview{Event: review.ArchiveEventSent, SessionID: "s1", Remote: "https://github.com/a/b"})
		require.NoError(t, err)
		paths = append(paths, path)
	}
	mine := filepath.Join(svc.Dir(), "a", "notes.json")
	require.NoError(t, os.WriteFile(mine, []byte("{}"), 0o600))

	n, err := svc.Prune(t.Context(), time.Unix(20, 0))
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.NoFileExists(t, paths[0])
	assert.FileExists(t, paths[1])
	assert.FileExists(t, mine, "a file Record did not write stays")
}

func TestPruneRemovesEmptiedRepoDirectories(t *testing.T) {
	t.Parallel()
	svc := newTestService(t, time.Unix(10, 0))
	_, err := svc.Record(t.Context(), review.ArchivedReview{Event: review.ArchiveEventSent, SessionID: "s1", Remote: "https://github.com/a/b"})
	require.NoError(t, err)

	n, err := svc.Prune(t.Context(), time.Unix(20, 0))
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.NoDirExists(t, filepath.Join(svc.Dir(), "a"))
	assert.DirExists(t, svc.Dir())
}

func TestPruneWithoutADirectoryIsANoOp(t *testing.T) {
	t.Parallel()
	svc := newTestService(t, time.Unix(0, 0))
	n, err := svc.Prune(t.Context(), time.Unix(20, 0))
	require.NoError(t, err)
	assert.Zero(t, n)
}
