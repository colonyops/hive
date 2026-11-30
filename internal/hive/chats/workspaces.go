package chats

import (
	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/pipeline/dirwatch"
)

// OpenWorkspaces ensures the workspace root exists, seeds it, and loads it
// eagerly; onReload runs with the workspace count after each reload, even a
// failed one, so a reader sees the error. The Hive workspace is seeded only
// when the root is created.
//
// When the root cannot be created or opened (an unmounted volume, a file in
// its place), problem is the reason and nothing creates the root or anything
// under it: no seed and no watcher, because dirwatch.New's MkdirAll would
// recreate what EnsureRoot refused. The store is still built, empty, so the
// host has something to read. A nil watcher with no problem means no hot
// reload.
func OpenWorkspaces(root string, logger zerolog.Logger, onReload func(count int)) (store *agentws.Store, watcher *dirwatch.Watcher, problem string) {
	created, err := agentws.EnsureRoot(root)
	if err != nil {
		logger.Warn().Err(err).Str("root", root).Str("setting", "agent_workspaces.dir").Msg("agent workspace root unavailable")
		store = agentws.NewStore(root)
		if err := store.Reload(); err != nil {
			logger.Warn().Err(err).Msg("agent workspace root load failed; using last-good (likely empty) workspace set")
		}
		return store, nil, err.Error()
	}

	if err := agentws.SeedDefaultsIfMissing(root); err != nil {
		logger.Warn().Err(err).Msg("agent workspace defaults seed failed")
	}
	if created {
		if err := agentws.SeedHiveWorkspace(root); err != nil {
			logger.Warn().Err(err).Msg("hive workspace seed failed")
		}
	}

	store = agentws.NewStore(root)
	if err := store.Reload(); err != nil {
		logger.Warn().Err(err).Msg("agent workspace root load failed; using last-good (likely empty) workspace set")
	}

	// One level of subdirectories reaches each agent-workspace.yaml. Agent
	// writes into docs/ and the generator's output sit deeper and never reload.
	watcher, err = dirwatch.New(root, agentws.IsWatchedFile, func() {
		if err := store.Reload(); err != nil {
			logger.Warn().Err(err).Msg("agent workspace reload failed")
		}
		onReload(len(store.Statuses()))
	}, logger, dirwatch.WithSubdirectories(), dirwatch.WithComponent("agentws-watcher"))
	if err != nil {
		logger.Warn().Err(err).Msg("agent workspace hot-reload unavailable")
		return store, nil, ""
	}
	return store, watcher, ""
}
