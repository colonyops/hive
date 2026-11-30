package engineops_test

import (
	"context"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/chatapi"
	"github.com/colonyops/hive/internal/hive/engineops"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/chats"
)

func TestAHostedOperationWithNoHostIsUnavailable(t *testing.T) {
	t.Parallel()
	h := engineops.New(zerolog.Nop(), nil)
	for _, name := range []string{"chat.list", "inbox.list", "workspace.list"} {
		_, err := opNamed(t, h, name).Call(t.Context(), map[string]any{})
		var opErr *ops.Error
		require.ErrorAs(t, err, &opErr, name)
		assert.Equal(t, ops.KindUnavailable, opErr.Kind, name)
	}
}

type hostChats struct {
	chatapi.API
	ended string
}

func (f *hostChats) ChatEnd(_ context.Context, in chats.ChatEndIn) (chatapi.ChatEnding, error) {
	f.ended = in.Token
	return chatapi.ChatEnding{ID: "chat-1", EndsAt: time.UnixMilli(1_700_000_000_000).UTC()}, nil
}

func (f *hostChats) ChatStart(_ context.Context, in chats.ChatIn) (chatapi.Chat, error) {
	return chatapi.Chat{}, ops.Errorf(ops.KindNotFound, "session %q not found", in.ID)
}

// mcpCaller calls a server over an in-memory transport, standing in for the
// desktop client.
type mcpCaller struct{ session *mcp.ClientSession }

func (c mcpCaller) Call(ctx context.Context, _, tool string, args map[string]any) (*mcp.CallToolResult, error) {
	return c.session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
}

// A client's handlers forward to the process that hosts the chats, and the
// answer and the refusal kind come back as the host gave them.
func TestAForwardedOperationReturnsTheHostsAnswerAndRefusal(t *testing.T) {
	t.Parallel()
	host := &hostChats{}
	served := engineops.New(zerolog.Nop(), nil, engineops.WithHosts(engineops.Hosts{
		Chats: func(context.Context) (chatapi.API, error) { return host, nil },
	}))
	srv := mcp.NewServer(&mcp.Implementation{Name: "host", Version: "test"}, nil)
	for _, op := range served.Ops() {
		if op.Spec.Info().Toolset == chats.Toolset {
			op.Mount(srv, func(err error) error { return err })
		}
	}
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	_, err := srv.Connect(t.Context(), serverTransport, nil)
	require.NoError(t, err)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "test"}, nil).Connect(t.Context(), clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })

	client := engineops.New(zerolog.Nop(), nil, engineops.WithHosts(engineops.Hosts{
		Chats: func(context.Context) (chatapi.API, error) { return chatapi.NewDesktopForward(mcpCaller{session}), nil },
	}))

	out, err := opNamed(t, client, chats.ChatEnd.Name).Call(t.Context(), map[string]any{"token": "tok-1"})
	require.NoError(t, err)
	assert.Equal(t, "tok-1", host.ended)
	assert.Equal(t, chatapi.ChatEnding{ID: "chat-1", EndsAt: time.UnixMilli(1_700_000_000_000).UTC()}, out)

	_, err = opNamed(t, client, chats.ChatStart.Name).Call(t.Context(), map[string]any{"id": "nope"})
	var opErr *ops.Error
	require.ErrorAs(t, err, &opErr, "a refusal crosses as an *ops.Error")
	assert.Equal(t, ops.KindNotFound, opErr.Kind)
	assert.Contains(t, opErr.Msg, `session "nope" not found`)
}
