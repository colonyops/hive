package engineops

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/colonyops/hive/internal/hive/chatapi"
	"github.com/colonyops/hive/internal/hive/inboxapi"
	"github.com/colonyops/hive/internal/ops"
	actionops "github.com/colonyops/hive/internal/ops/actions"
	"github.com/colonyops/hive/internal/ops/chats"
	"github.com/colonyops/hive/internal/ops/inbox"
	"github.com/colonyops/hive/internal/ops/mcpops"
	"github.com/colonyops/hive/internal/ops/workspaces"
)

// Hosts reach the processes that serve the inbox and the chats. A host is
// read on every call, because the process that owns them can change while a
// client runs. A nil host makes its operations unavailable here.
type Hosts struct {
	Inbox func(context.Context) (inboxapi.API, error)
	Chats func(context.Context) (chatapi.API, error)
}

// WithHosts serves the inbox and chat operations through hosts.
func WithHosts(hosts Hosts) Option {
	return func(h *Handlers) { h.hosts = hosts }
}

func via[API, In, Out any](host func(context.Context) (API, error), what string, call func(API, context.Context, In) (Out, error)) func(context.Context, In) (Out, error) {
	return func(ctx context.Context, in In) (Out, error) {
		var zero Out
		if host == nil {
			return zero, ops.Errorf(ops.KindUnavailable, "this process does not serve %s", what)
		}
		api, err := host(ctx)
		if err != nil {
			return zero, err
		}
		return call(api, ctx, in)
	}
}

func viaInbox[In, Out any](h *Handlers, call func(inboxapi.API, context.Context, In) (Out, error)) func(context.Context, In) (Out, error) {
	return via(h.hosts.Inbox, "the inbox", call)
}

func viaChats[In, Out any](h *Handlers, call func(chatapi.API, context.Context, In) (Out, error)) func(context.Context, In) (Out, error) {
	return via(h.hosts.Chats, "the chats", call)
}

func (h *Handlers) hostedOps() []Op {
	return []Op{
		hosted(inbox.FeedList, viaInbox(h, inboxapi.API.FeedList), true),
		hosted(inbox.InboxList, viaInbox(h, inboxapi.API.InboxList), false),
		hosted(inbox.InboxEventList, viaInbox(h, inboxapi.API.InboxEventList), false),
		hosted(inbox.InboxSessionList, viaInbox(h, inboxapi.API.InboxSessionList), false),
		hosted(inbox.InboxItemUpdate, viaInbox(h, inboxapi.API.InboxItemUpdate), false),
		hosted(inbox.SourceRefresh, viaInbox(h, func(a inboxapi.API, ctx context.Context, _ ops.NoInput) (inboxapi.Refresh, error) {
			return a.SourceRefresh(ctx)
		}), true),
		hosted(actionops.ActionList, viaInbox(h, func(a inboxapi.API, ctx context.Context, _ ops.NoInput) (inboxapi.ActionCatalog, error) {
			return a.ActionList(ctx)
		}), false),
		hosted(actionops.ActionRunList, viaInbox(h, inboxapi.API.ActionRunList), true),
		hosted(actionops.ActionRunGet, viaInbox(h, inboxapi.API.ActionRunGet), true),

		hosted(workspaces.WorkspaceList, viaChats(h, func(a chatapi.API, ctx context.Context, _ ops.NoInput) (chatapi.Workspaces, error) {
			return a.WorkspaceList(ctx)
		}), true),
		hosted(workspaces.WorkspaceCreate, viaChats(h, chatapi.API.WorkspaceCreate), true),
		hosted(workspaces.ScheduleList, viaChats(h, chatapi.API.ScheduleList), true),
		hosted(workspaces.SchedulePut, viaChats(h, chatapi.API.SchedulePut), true),
		hosted(workspaces.ScheduleDelete, viaChats(h, chatapi.API.ScheduleDelete), true),
		hosted(workspaces.SchedulePreview, viaChats(h, chatapi.API.SchedulePreview), true),
		hosted(workspaces.ScheduleRunList, viaChats(h, chatapi.API.ScheduleRunList), true),

		hosted(chats.ChatList, viaChats(h, chatapi.API.ChatList), true),
		hosted(chats.ChatCreate, viaChats(h, chatapi.API.ChatCreate), true),
		hosted(chats.ChatUpdate, viaChats(h, chatapi.API.ChatUpdate), true),
		hosted(chats.ChatStart, viaChats(h, chatapi.API.ChatStart), true),
		hosted(chats.ChatClose, viaChats(h, chatapi.API.ChatClose), true),
		hosted(chats.ChatDelete, viaChats(h, chatapi.API.ChatDelete), true),
		hosted(chats.ChatEnd, viaChats(h, chatapi.API.ChatEnd), true),
		hosted(chats.ChatPinPut, viaChats(h, chatapi.API.ChatPinPut), true),
		hosted(chats.ChatPinDelete, viaChats(h, chatapi.API.ChatPinDelete), true),
	}
}

// hosted binds an operation that runs on its host, not on the engine. typed
// false advertises no output schema, for an answer that embeds a store view:
// the SDK's inferrer rejects the jsonschema tags those views carry.
func hosted[In, Out any](s ops.Spec[In], h func(context.Context, In) (Out, error), typed bool) Op {
	op := newOp(s, h)
	if !typed {
		op.Mount = func(srv *mcp.Server, mapErr func(error) error) {
			mcpops.Mount(srv, s, func(ctx context.Context, in In) (any, error) { return h(ctx, in) }, mapErr)
		}
	}
	return op
}

var hostedNames = func() map[string]bool {
	names := map[string]bool{}
	for _, op := range (&Handlers{}).hostedOps() {
		names[op.Spec.Info().Name] = true
	}
	return names
}()

// IsHosted reports whether the named operation runs on a host rather than on
// the engine, so a surface can serve it without opening one.
func IsHosted(name string) bool { return hostedNames[name] }
