package pipeline_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
)

// A mock mode builds no producer, so both entry points report that rather
// than panicking on the nil the mode leaves behind.
func TestRefreshWithoutAProducerIsUnavailable(t *testing.T) {
	t.Parallel()
	n := newNode(t, t.TempDir(), true)

	_, err := n.runner.RefreshSources(t.Context())
	require.Error(t, err)
	assert.Equal(t, ops.KindUnavailable, refusal.KindOf(err))

	_, err = n.runner.RunSources(t.Context())
	require.Error(t, err)
	assert.Equal(t, ops.KindUnavailable, refusal.KindOf(err))
}

func TestRefreshNamesTheOwnerWhenPaused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	newNode(t, dir, false)
	reader := newNode(t, dir, false)

	_, err := reader.runner.RunSources(t.Context())
	require.Error(t, err)
	assert.Equal(t, ops.KindUnavailable, refusal.KindOf(err))
	assert.Contains(t, err.Error(), "owned by")
}
