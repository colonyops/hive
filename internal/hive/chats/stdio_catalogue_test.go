package chats_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/chats"
	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/chats/mcpcatalog"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/catalog"
)

// The daemon runs the same on a laptop and a server, so the .mcp.json it
// writes names engine operations only: no layout, flows, diagnostics or
// applets, which exist only in a desktop window.
func TestStdioCatalogueServesEngineToolsetsOnly(t *testing.T) {
	t.Parallel()
	store := agentws.NewStore(t.TempDir())
	require.NoError(t, store.Reload())
	entries := chats.StdioCatalogue{Hive: "/usr/local/bin/hive", DataDir: "/data"}.
		Resolve(t.Context(), agentws.Catalogue(t.Context(), store.Library().Library, nil))

	engineToolsets := map[string]bool{}
	desktopOnly := map[string]bool{}
	for _, op := range catalog.All() {
		info := op.Info()
		if info.Owner == ops.OwnerEngine {
			engineToolsets[info.Toolset.Name] = true
		}
	}
	for _, op := range catalog.All() {
		if name := op.Info().Toolset.Name; !engineToolsets[name] {
			desktopOnly[name] = true
		}
	}
	require.NotEmpty(t, desktopOnly)

	byID := map[string]mcpcatalog.Server{}
	for _, e := range entries {
		byID[e.ID] = e.Server
	}
	served := map[string]bool{}
	for _, id := range []string{"hive-desktop", "hive-drive", "hive-chats", "hive-sessions"} {
		server := byID[id]
		require.Equal(t, mcpcatalog.TransportStdio, server.Transport, id)
		assert.Equal(t, "/usr/local/bin/hive", server.Command, id)
		assert.Equal(t, chats.EngineOnlyFlag, server.Args[len(server.Args)-1], id)
		i := slices.Index(server.Args, "--toolset")
		require.GreaterOrEqual(t, i, 0, id)
		for name := range strings.SplitSeq(server.Args[i+1], ",") {
			assert.True(t, engineToolsets[name], "%s serves %s", id, name)
			served[name] = true
		}
	}
	assert.Equal(t, engineToolsets, served, "every engine toolset reaches a daemon chat")
	assert.Equal(t, map[string]bool{"diagnostics": true, "flows": true, "layout": true}, desktopOnly)
}
