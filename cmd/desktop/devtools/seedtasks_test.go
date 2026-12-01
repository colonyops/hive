package main

import (
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/domain/hc"
	hcsvc "github.com/colonyops/hive/internal/hive/hc"
	"github.com/colonyops/hive/internal/store"
	"github.com/colonyops/hive/internal/store/db"
)

func TestSeedTasksWritesTheFixtureOnce(t *testing.T) {
	tools, _, _ := testDevtools(t)
	require.NoError(t, tools.seedTasks(t.Context()))
	require.NoError(t, tools.seedTasks(t.Context()), "a rerun is a no-op")

	database, err := db.Open(filepath.Join(tools.instanceDir, "hive"), db.DefaultOpenOptions())
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	items, err := hcsvc.NewService(zerolog.Nop(), store.NewHCStore(database)).ListItems(t.Context(), hc.ListFilter{})
	require.NoError(t, err)

	byTitle := map[string]hc.Item{}
	for _, item := range items {
		byTitle[item.Title] = item
	}
	require.Len(t, byTitle, len(items), "a rerun added no duplicates")

	assert.Equal(t, hc.StatusInProgress, byTitle["Checkout redesign"].Status)
	assert.Equal(t, "seed-orchestrator", byTitle["Checkout redesign"].SessionID)
	assert.True(t, byTitle["Rate limiting"].HasAllTags([]string{"orchestrator"}))
	assert.True(t, byTitle["Payment form validation"].Blocked, "the open cart task blocks it")
	assert.Equal(t, hc.StatusCancelled, byTitle["New screenshots"].Status)
	assert.Equal(t, hc.StatusDone, byTitle["Upgrade the Go toolchain"].Status)
	assert.Equal(t, "example/api", byTitle["Token bucket middleware"].RepoKey)
}
