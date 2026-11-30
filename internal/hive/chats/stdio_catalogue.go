package chats

import (
	"context"
	"slices"
	"strings"

	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/chats/mcpcatalog"
	"github.com/colonyops/hive/internal/ops/catalog"
)

// ServeToolsets lists the toolsets `hive mcp serve` serves for servePath,
// read from the operation catalogue so a new toolset needs no edit here.
func ServeToolsets(servePath string) []string {
	var names []string
	for _, op := range catalog.All() {
		toolset := op.Info().Toolset
		if toolset.MCPPath == servePath {
			names = append(names, toolset.Name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// ServeArgs are the arguments that run `hive mcp serve` for toolsets on the
// engine of dataDir.
func ServeArgs(dataDir string, toolsets []string) []string {
	return []string{"--data-dir", dataDir, "mcp", "serve", "--toolset", strings.Join(toolsets, ",")}
}

// StdioCatalogue resolves every app-hosted entry to `hive mcp serve` over
// stdio, for a host with no loopback HTTP server: the daemon. hive mcp serve
// serves the engine toolsets itself and forwards the desktop ones, so an
// entry works whether or not the desktop runs.
type StdioCatalogue struct {
	Hive    string
	DataDir string
}

func (c StdioCatalogue) Resolve(_ context.Context, entries []agentws.CatalogueEntry) []agentws.CatalogueEntry {
	for i, entry := range entries {
		descriptor, ok := mcpcatalog.Lookup(entry.ID)
		// Shipped is false for a user entry shadowing this id, and the user's
		// own server is then what they asked for.
		if !ok || !entry.Shipped || !descriptor.RuntimeURL {
			continue
		}
		entries[i].Server = mcpcatalog.Server{
			Transport: mcpcatalog.TransportStdio,
			Command:   c.Hive,
			Args:      ServeArgs(c.DataDir, ServeToolsets(descriptor.RuntimePath)),
		}
	}
	return entries
}
