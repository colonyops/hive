package daemon_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/chatapi"
	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/engineops"
	"github.com/colonyops/hive/internal/hive/inboxapi"
	"github.com/colonyops/hive/internal/ops"
	actionops "github.com/colonyops/hive/internal/ops/actions"
	"github.com/colonyops/hive/internal/ops/chats"
	"github.com/colonyops/hive/internal/ops/inbox"
	"github.com/colonyops/hive/internal/ops/workspaces"
)

// hostingDaemon is a daemon that hosts the pipeline, ready for calls.
func hostingDaemon(t *testing.T) *daemonclient.Client {
	t.Helper()
	client := pipelineDaemon(t, true, nil)
	require.Eventually(t, func() bool { return hosting(t, client) }, 10*time.Second, 50*time.Millisecond)
	return client
}

// desktopOver serves the engine table the way a desktop does, with hosts
// that reach the daemon, and answers a caller for it over an in-memory
// transport.
func desktopOver(t *testing.T, daemon *daemonclient.Client) mcpCaller {
	t.Helper()
	served := engineops.New(zerolog.Nop(), nil, engineops.WithHosts(engineops.Hosts{
		Inbox: func(context.Context) (inboxapi.API, error) { return inboxapi.NewDaemon(daemon), nil },
		Chats: func(context.Context) (chatapi.API, error) { return chatapi.NewDaemon(daemon), nil },
	}))
	srv := mcp.NewServer(&mcp.Implementation{Name: "desktop", Version: "test"}, nil)
	for _, op := range served.Ops() {
		if engineops.IsHosted(op.Spec.Info().Name) {
			op.Mount(srv, func(err error) error { return err })
		}
	}
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	_, err := srv.Connect(t.Context(), serverTransport, nil)
	require.NoError(t, err)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "test"}, nil).Connect(t.Context(), clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return mcpCaller{session: session}
}

type mcpCaller struct{ session *mcp.ClientSession }

func (c mcpCaller) Call(ctx context.Context, _, tool string, args map[string]any) (*mcp.CallToolResult, error) {
	return c.session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
}

func kindOf(t *testing.T, err error) ops.Kind {
	t.Helper()
	var opErr *ops.Error
	require.ErrorAs(t, err, &opErr)
	return opErr.Kind
}

// inboxContract holds for every inboxapi.API over a fresh pipeline in the
// feed mock mode.
func inboxContract(t *testing.T, api inboxapi.API) {
	t.Helper()
	ctx := t.Context()

	items, err := api.InboxList(ctx, inbox.InboxListIn{})
	require.NoError(t, err)
	assert.Empty(t, items.Items)
	assert.Equal(t, ops.DetailSummary, items.Detail)

	_, err = api.FeedList(ctx, inbox.FeedListIn{ProfileID: "nope"})
	assert.Equal(t, ops.KindNotFound, kindOf(t, err))

	_, err = api.InboxItemUpdate(ctx, inbox.InboxItemUpdateIn{ItemID: 404, Revision: 1, Unread: new(true)})
	assert.Equal(t, ops.KindNotFound, kindOf(t, err))

	catalog, err := api.ActionList(ctx)
	require.NoError(t, err)
	assert.True(t, catalog.Valid, catalog.Error)
	assert.Equal(t, "actions.yml", filepath.Base(catalog.Path))

	runs, err := api.ActionRunList(ctx, actionops.ActionRunListIn{})
	require.NoError(t, err)
	assert.Empty(t, runs.Runs)

	_, err = api.SourceRefresh(ctx)
	assert.Equal(t, ops.KindUnavailable, kindOf(t, err), "a mock mode has no producer")
}

// chatsContract holds for every chatapi.API over a fresh workspace root.
func chatsContract(t *testing.T, api chatapi.API) {
	t.Helper()
	ctx := t.Context()

	_, err := api.WorkspaceList(ctx)
	require.NoError(t, err)

	list, err := api.ChatList(ctx, chats.ChatListIn{})
	require.NoError(t, err)
	assert.Empty(t, list.Chats)

	_, err = api.ChatStart(ctx, chats.ChatIn{ID: "nope"})
	assert.Equal(t, ops.KindNotFound, kindOf(t, err))

	_, err = api.ScheduleList(ctx, workspaces.WorkspaceIn{Workspace: "nope"})
	assert.Equal(t, ops.KindNotFound, kindOf(t, err))
}

func TestInboxAndChatAPIsAgreeAcrossHosts(t *testing.T) {
	t.Parallel()
	daemon := hostingDaemon(t)
	desktop := desktopOver(t, daemon)

	t.Run("daemon", func(t *testing.T) {
		inboxContract(t, inboxapi.NewDaemon(daemon))
		chatsContract(t, chatapi.NewDaemon(daemon))
	})
	t.Run("desktop forward", func(t *testing.T) {
		inboxContract(t, inboxapi.NewDesktopForward(desktop))
		chatsContract(t, chatapi.NewDesktopForward(desktop))
	})
}
