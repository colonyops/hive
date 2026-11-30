package mcpops

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/colonyops/hive/internal/ops"
)

// Caller runs one tool on the MCP server at mcpPath of another process. An
// error means the call did not complete; a refused call is a result with
// IsError set.
type Caller interface {
	Call(ctx context.Context, mcpPath, tool string, args map[string]any) (*mcp.CallToolResult, error)
}

// Call runs s through c and reads the answer as Out, so a surface can call an
// operation another process mounts as if it ran here. A refused call is the
// *ops.Error it crossed as.
func Call[In, Out any](ctx context.Context, c Caller, s ops.Spec[In], in In) (Out, error) {
	var zero Out
	info := s.Info()
	raw, err := json.Marshal(in)
	if err != nil {
		return zero, ops.Errorf(ops.KindInvalid, "encode arguments: %v", err)
	}
	args := map[string]any{}
	if err := json.Unmarshal(raw, &args); err != nil {
		return zero, ops.Errorf(ops.KindInvalid, "encode arguments: %v", err)
	}
	res, err := c.Call(ctx, info.Toolset.MCPPath, info.ToolName, args)
	if err != nil {
		return zero, err
	}
	if res.IsError {
		return zero, Refusal(res, "")
	}
	return Decode[Out](res)
}

// Refusal is a refused tool result as the *ops.Error it crossed as. where,
// when set, names the process that refused it for an error with no kind.
func Refusal(res *mcp.CallToolResult, where string) *ops.Error {
	var parts []string
	for _, content := range res.Content {
		if text, ok := content.(*mcp.TextContent); ok && text.Text != "" {
			parts = append(parts, text.Text)
		}
	}
	text := strings.Join(parts, "\n")
	kind, ok := ops.ParseKind(text)
	if !ok {
		if text == "" {
			text = "the call failed"
		}
		if where != "" {
			text = where + ": " + text
		}
		return ops.Errorf(ops.KindInternal, "%s", text)
	}
	return ops.Errorf(kind, "%s", strings.TrimSpace(strings.TrimPrefix(text, string(kind)+":")))
}

// Decode reads a tool result as Out: the structured content, else the JSON
// text the SDK writes beside it.
func Decode[Out any](res *mcp.CallToolResult) (Out, error) {
	var out Out
	var raw []byte
	if res.StructuredContent != nil {
		encoded, err := json.Marshal(res.StructuredContent)
		if err != nil {
			return out, ops.Errorf(ops.KindInternal, "encode the server's answer: %v", err)
		}
		raw = encoded
	} else {
		for _, content := range res.Content {
			if text, ok := content.(*mcp.TextContent); ok {
				raw = []byte(text.Text)
				break
			}
		}
	}
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, ops.Errorf(ops.KindInternal, "decode the server's answer: %v", err)
	}
	return out, nil
}
