package mcpsrv

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog"

	"github.com/colonyops/hive/cmd/desktop/internal/app"
	"github.com/colonyops/hive/internal/hive/chatapi"
	"github.com/colonyops/hive/internal/hive/engineops"
	"github.com/colonyops/hive/internal/hive/inboxapi"
)

// registerEngine mounts the engine operations whose toolset this server
// serves. They run on the same engine the hive CLI opens, so a task an agent
// claims here is the task `hive hc next` hands out. This process owns the
// inbox pipeline and runs the chats, so it is their host.
func (ctrl *Controller) registerEngine(srv *mcp.Server, path string) {
	mountEngine(srv, ctrl.core, ctrl.log, path, ctrl.toolError)
}

func mountEngine(srv *mcp.Server, core *app.App, log zerolog.Logger, path string, mapErr func(error) error) {
	hosts := engineops.Hosts{
		Inbox: func(context.Context) (inboxapi.API, error) { return core.InboxAPI(), nil },
		Chats: func(context.Context) (chatapi.API, error) { return core.ChatsAPI(), nil },
	}
	for _, op := range engineops.New(log, core.Engine(), engineops.WithFleet(core.HiveServers), engineops.WithHosts(hosts)).Ops() {
		if op.Spec.Info().Toolset.MCPPath == path {
			op.Mount(srv, mapErr)
		}
	}
}
