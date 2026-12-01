package chatapi

import (
	"context"

	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/chats"
	"github.com/colonyops/hive/internal/ops/mcpops"
	"github.com/colonyops/hive/internal/ops/workspaces"
)

// NewDesktopForward reaches the chats through the running desktop's MCP
// servers, which run them until the daemon can.
func NewDesktopForward(c mcpops.Caller) API { return forward{c: c} }

type forward struct{ c mcpops.Caller }

func (f forward) ChatList(ctx context.Context, in chats.ChatListIn) (Chats, error) {
	return mcpops.Call[chats.ChatListIn, Chats](ctx, f.c, chats.ChatList, in)
}

func (f forward) ChatCreate(ctx context.Context, in chats.ChatCreateIn) (Chat, error) {
	return mcpops.Call[chats.ChatCreateIn, Chat](ctx, f.c, chats.ChatCreate, in)
}

func (f forward) ChatUpdate(ctx context.Context, in chats.ChatUpdateIn) (Chat, error) {
	return mcpops.Call[chats.ChatUpdateIn, Chat](ctx, f.c, chats.ChatUpdate, in)
}

func (f forward) ChatStart(ctx context.Context, in chats.ChatIn) (Chat, error) {
	return mcpops.Call[chats.ChatIn, Chat](ctx, f.c, chats.ChatStart, in)
}

func (f forward) ChatClose(ctx context.Context, in chats.ChatIn) (ChatClosed, error) {
	return mcpops.Call[chats.ChatIn, ChatClosed](ctx, f.c, chats.ChatClose, in)
}

func (f forward) ChatDelete(ctx context.Context, in chats.ChatIn) (ChatDeleted, error) {
	return mcpops.Call[chats.ChatIn, ChatDeleted](ctx, f.c, chats.ChatDelete, in)
}

func (f forward) ChatEnd(ctx context.Context, in chats.ChatEndIn) (ChatEnding, error) {
	return mcpops.Call[chats.ChatEndIn, ChatEnding](ctx, f.c, chats.ChatEnd, in)
}

func (f forward) ChatPinPut(ctx context.Context, in chats.ChatIn) (Chat, error) {
	return mcpops.Call[chats.ChatIn, Chat](ctx, f.c, chats.ChatPinPut, in)
}

func (f forward) ChatPinDelete(ctx context.Context, in chats.ChatIn) (Chat, error) {
	return mcpops.Call[chats.ChatIn, Chat](ctx, f.c, chats.ChatPinDelete, in)
}

func (f forward) WorkspaceList(ctx context.Context) (Workspaces, error) {
	return mcpops.Call[ops.NoInput, Workspaces](ctx, f.c, workspaces.WorkspaceList, ops.NoInput{})
}

func (f forward) WorkspaceCreate(ctx context.Context, in workspaces.WorkspaceCreateIn) (Workspace, error) {
	return mcpops.Call[workspaces.WorkspaceCreateIn, Workspace](ctx, f.c, workspaces.WorkspaceCreate, in)
}

func (f forward) ScheduleList(ctx context.Context, in workspaces.WorkspaceIn) (Schedules, error) {
	return mcpops.Call[workspaces.WorkspaceIn, Schedules](ctx, f.c, workspaces.ScheduleList, in)
}

func (f forward) SchedulePut(ctx context.Context, in workspaces.SchedulePutIn) (Schedule, error) {
	return mcpops.Call[workspaces.SchedulePutIn, Schedule](ctx, f.c, workspaces.SchedulePut, in)
}

func (f forward) ScheduleDelete(ctx context.Context, in workspaces.ScheduleIn) (ScheduleDeleted, error) {
	return mcpops.Call[workspaces.ScheduleIn, ScheduleDeleted](ctx, f.c, workspaces.ScheduleDelete, in)
}

func (f forward) SchedulePreview(ctx context.Context, in workspaces.SchedulePreviewIn) (SchedulePreview, error) {
	return mcpops.Call[workspaces.SchedulePreviewIn, SchedulePreview](ctx, f.c, workspaces.SchedulePreview, in)
}

func (f forward) ScheduleRunList(ctx context.Context, in workspaces.ScheduleRunListIn) (ScheduleRuns, error) {
	return mcpops.Call[workspaces.ScheduleRunListIn, ScheduleRuns](ctx, f.c, workspaces.ScheduleRunList, in)
}

// NewDaemon reaches the chats through the hive daemon, for a daemon whose
// Hello lists wire.CapabilityChats.
func NewDaemon(c *daemonclient.Client) API { return forward{c: c.EngineCaller()} }
