package pipeline

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/pipeline/store/queries"
)

type startupCompactorStub struct {
	result queries.CompactionResult
	err    error
	called bool
}

func (s *startupCompactorStub) Compact(context.Context, queries.CompactionPolicy) (queries.CompactionResult, error) {
	s.called = true
	return s.result, s.err
}

func TestStartupCompactionFailureDoesNotPreventStartup(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "desktop-pipeline.db")
	require.NoError(t, os.WriteFile(path, []byte("database"), 0o600))
	var logs bytes.Buffer
	compactor := &startupCompactorStub{err: errors.New("vacuum unavailable")}

	compactAtStartup(t.Context(), compactor, path, zerolog.New(&logs))

	assert.True(t, compactor.called)
	assert.Contains(t, logs.String(), "pipeline compaction failed; startup continuing")
	assert.Contains(t, logs.String(), "vacuum unavailable")
}

func TestStartupCompactionContinuesWhenFileSizeCannotBeMeasured(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	compactor := &startupCompactorStub{}

	compactAtStartup(t.Context(), compactor, filepath.Join(t.TempDir(), "missing.db"), zerolog.New(&logs))

	assert.True(t, compactor.called)
	assert.Contains(t, logs.String(), "measure size before maintenance")
	assert.Contains(t, logs.String(), "measure size after maintenance")
}
