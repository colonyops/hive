package pipeline

import (
	"path/filepath"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/hive/pipeline/actions"
	"github.com/colonyops/hive/internal/hive/pipeline/dirwatch"
	"github.com/colonyops/hive/internal/hive/pipeline/flow"
)

// OpenActions seeds and loads actions.yml eagerly, so a broken file is logged
// at startup instead of surfacing as "no actions found", and watches it.
// onReload runs after each reload with the action count now in effect. A nil
// watcher means no hot reload: edits need a restart.
func OpenActions(path string, logger zerolog.Logger, onReload func(count int)) (*actions.ActionStore, *dirwatch.Watcher) {
	if _, err := actions.SeedDefaultsIfMissing(path); err != nil {
		logger.Warn().Err(err).Msg("actions seed failed")
	}
	store := actions.NewActionStore(path)
	if err := store.Reload(); err != nil {
		logger.Warn().Err(err).Msg("actions.yml load failed; using last-good (likely empty) action set")
	}

	name := filepath.Base(path)
	watcher, err := dirwatch.New(filepath.Dir(path), func(p string) bool { return filepath.Base(p) == name }, func() {
		if err := store.Reload(); err != nil {
			logger.Warn().Err(err).Msg("actions.yml reload failed")
		}
		onReload(len(store.List()))
	}, logger, dirwatch.WithComponent("actions-watcher"))
	if err != nil {
		logger.Warn().Err(err).Msg("actions.yml hot-reload unavailable")
		return store, nil
	}
	return store, watcher
}

// OpenFlows builds the flow store over dir and watches it. It must run before
// the producer, which resolves enabled flow ids live from the store. order is
// the rail order from settings.yaml, which the flow package does not read.
// onReload runs after each reload, the host's own writes included. A nil
// watcher means no hot reload.
func OpenFlows(dir string, refs *actions.ActionStore, order []string, logger zerolog.Logger, onReload func()) (*flow.FlowStore, *dirwatch.Watcher) {
	store := flow.NewFlowStore(dir, actions.NewRefs(refs))
	store.SetOrder(order)
	watcher, err := dirwatch.New(dir, flow.IsFlowFile, func() {
		if err := store.Reload(); err != nil {
			logger.Warn().Err(err).Msg("flows reload failed")
		}
		onReload()
	}, logger, dirwatch.WithComponent("flows-watcher"))
	if err != nil {
		logger.Warn().Err(err).Msg("flows hot-reload unavailable")
		return store, nil
	}
	return store, watcher
}
