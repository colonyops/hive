package daemonclient

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/colonyops/hive/internal/hive/daemon/wire"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/catalog"
	"github.com/colonyops/hive/internal/ops/mcpops"
)

// EngineCaller runs an operation on the daemon's /mcp as an mcpops.Caller, so
// an API that forwards its operations can reach the daemon as it reaches the
// desktop. The daemon serves every engine operation at one path, so the
// caller ignores mcpPath. A daemon that cannot be reached or does not serve
// the operation is unavailable.
func (c *Client) EngineCaller() mcpops.Caller { return engineCaller{c: c} }

type engineCaller struct{ c *Client }

func (e engineCaller) Call(ctx context.Context, _, tool string, args map[string]any) (*mcp.CallToolResult, error) {
	res, err := e.c.CallEngine(ctx, EngineCall{Tool: tool, Args: args, Read: reads[tool]})
	switch {
	case err == nil:
		return res, nil
	case errors.As(err, new(*wire.UnreachableError)), errors.As(err, new(*wire.CatalogError)),
		errors.As(err, new(*wire.IncompatibleError)), errors.As(err, new(*wire.UnknownToolError)):
		return nil, ops.Wrap(ops.KindUnavailable, err, "%v", err)
	}
	return nil, err
}

// reads are the tools a call bounds as reads.
var reads = func() map[string]bool {
	m := map[string]bool{}
	for _, op := range catalog.All() {
		if info := op.Info(); info.Effect == ops.EffectRead {
			m[info.ToolName] = true
		}
	}
	return m
}()
