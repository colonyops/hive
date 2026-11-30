package mcpops_test

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/mcpops"
)

func refused(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func TestRefusalKeepsTheKindItCrossedAs(t *testing.T) {
	t.Parallel()
	err := mcpops.Refusal(refused("conflict: item 3 is stale"), "server a")
	assert.Equal(t, ops.KindConflict, err.Kind)
	assert.Equal(t, "item 3 is stale", err.Msg)

	err = mcpops.Refusal(refused("it broke"), "server a")
	assert.Equal(t, ops.KindInternal, err.Kind)
	assert.Equal(t, "server a: it broke", err.Msg)

	err = mcpops.Refusal(refused(""), "")
	assert.Equal(t, "the call failed", err.Msg)
}

func TestDecodeReadsStructuredContentOrText(t *testing.T) {
	t.Parallel()
	type out struct {
		ID string `json:"id"`
	}
	got, err := mcpops.Decode[out](&mcp.CallToolResult{StructuredContent: map[string]any{"id": "a"}})
	require.NoError(t, err)
	assert.Equal(t, out{ID: "a"}, got)

	got, err = mcpops.Decode[out](&mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"id":"b"}`}}})
	require.NoError(t, err)
	assert.Equal(t, out{ID: "b"}, got)
}
