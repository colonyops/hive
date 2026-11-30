package app

import (
	"github.com/colonyops/hive/internal/hive/chatapi"
	"github.com/colonyops/hive/internal/hive/inboxapi"
)

// InboxAPI serves the inbox operations from this process, which owns the
// pipeline.
func (a *App) InboxAPI() inboxapi.API {
	return inboxapi.NewLocal(inboxapi.LocalDeps{
		Inbox:        a.inbox,
		ActionRuns:   a.actionRuns,
		ItemSessions: a.Sessions.ItemSessionLister(),
		Flows:        a.flowStore,
		Actions:      a.actionStore,
		ActionsPath:  a.paths.ActionsPath,
		Sources:      a.pipeline,
	})
}

// ChatsAPI serves the chat operations from this process, which runs the chats.
func (a *App) ChatsAPI() chatapi.API { return a.chatsAPI }
