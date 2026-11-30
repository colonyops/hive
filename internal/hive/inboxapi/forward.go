package inboxapi

import (
	"context"

	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/ops"
	actionops "github.com/colonyops/hive/internal/ops/actions"
	"github.com/colonyops/hive/internal/ops/inbox"
	"github.com/colonyops/hive/internal/ops/mcpops"
)

// NewDesktopForward reaches the inbox through the running desktop's MCP
// server, which owns the pipeline until the daemon can.
func NewDesktopForward(c mcpops.Caller) API { return forward{c: c} }

type forward struct{ c mcpops.Caller }

func (f forward) FeedList(ctx context.Context, in inbox.FeedListIn) (Feeds, error) {
	return mcpops.Call[inbox.FeedListIn, Feeds](ctx, f.c, inbox.FeedList, in)
}

func (f forward) InboxList(ctx context.Context, in inbox.InboxListIn) (Items, error) {
	return mcpops.Call[inbox.InboxListIn, Items](ctx, f.c, inbox.InboxList, in)
}

func (f forward) InboxEventList(ctx context.Context, in inbox.InboxEventListIn) (Events, error) {
	return mcpops.Call[inbox.InboxEventListIn, Events](ctx, f.c, inbox.InboxEventList, in)
}

func (f forward) InboxSessionList(ctx context.Context, in inbox.InboxSessionListIn) (ItemSessions, error) {
	return mcpops.Call[inbox.InboxSessionListIn, ItemSessions](ctx, f.c, inbox.InboxSessionList, in)
}

func (f forward) InboxItemUpdate(ctx context.Context, in inbox.InboxItemUpdateIn) (stores.InboxItem, error) {
	return mcpops.Call[inbox.InboxItemUpdateIn, stores.InboxItem](ctx, f.c, inbox.InboxItemUpdate, in)
}

func (f forward) SourceRefresh(ctx context.Context) (Refresh, error) {
	return mcpops.Call[ops.NoInput, Refresh](ctx, f.c, inbox.SourceRefresh, ops.NoInput{})
}

func (f forward) ActionList(ctx context.Context) (ActionCatalog, error) {
	return mcpops.Call[ops.NoInput, ActionCatalog](ctx, f.c, actionops.ActionList, ops.NoInput{})
}

func (f forward) ActionRunList(ctx context.Context, in actionops.ActionRunListIn) (ActionRuns, error) {
	return mcpops.Call[actionops.ActionRunListIn, ActionRuns](ctx, f.c, actionops.ActionRunList, in)
}

func (f forward) ActionRunGet(ctx context.Context, in actionops.ActionRunGetIn) (ActionRun, error) {
	return mcpops.Call[actionops.ActionRunGetIn, ActionRun](ctx, f.c, actionops.ActionRunGet, in)
}

// NewDaemon reaches the inbox through the hive daemon, for a daemon whose
// Hello lists wire.CapabilityPipeline.
func NewDaemon(c *daemonclient.Client) API { return forward{c: c.EngineCaller()} }
