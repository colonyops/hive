package chats

import (
	"context"
	"slices"
	"strings"

	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/chats/mcpcatalog"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/catalog"
)

// EngineOnlyFlag makes `hive mcp serve` serve the engine operations only,
// and run all of them on the engine, session control included.
const EngineOnlyFlag = "--engine-only"

// ServeToolsets lists the toolsets `hive mcp serve` serves for servePath,
// read from the operation catalogue so a new toolset needs no edit here.
func ServeToolsets(servePath string) []string {
	return toolsets(servePath, func(ops.Info) bool { return true })
}

// EngineToolsets lists the toolsets at servePath that hold an engine
// operation: what a hive daemon can serve wherever it runs.
func EngineToolsets(servePath string) []string {
	return toolsets(servePath, func(info ops.Info) bool { return info.Owner == ops.OwnerEngine })
}

func toolsets(servePath string, keep func(ops.Info) bool) []string {
	var names []string
	for _, op := range catalog.All() {
		info := op.Info()
		if info.Toolset.MCPPath == servePath && keep(info) {
			names = append(names, info.Toolset.Name)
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

// StdioCatalogue resolves every app-hosted entry to `hive mcp serve
// --engine-only` over stdio, for the hive daemon. A daemon runs the same way
// on a laptop and on a server, and the desktop operations (layout, flows,
// diagnostics, applets) exist only in a desktop window, so a chat the daemon
// launches gets the engine operations only. A chat Hive Desktop launches gets
// the desktop ones through the desktop's own catalogue.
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
		toolsets := EngineToolsets(descriptor.RuntimePath)
		if len(toolsets) == 0 {
			entries[i].Problem = "serves Hive Desktop tools only, and a chat the hive daemon starts has no desktop window"
			continue
		}
		entries[i].Server = mcpcatalog.Server{
			Transport: mcpcatalog.TransportStdio,
			Command:   c.Hive,
			Args:      append(ServeArgs(c.DataDir, toolsets), EngineOnlyFlag),
		}
	}
	return entries
}
