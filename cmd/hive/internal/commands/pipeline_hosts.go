package commands

import (
	"context"
	"errors"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/colonyops/hive/internal/hive/chatapi"
	"github.com/colonyops/hive/internal/hive/daemon/wire"
	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/engineops"
	"github.com/colonyops/hive/internal/hive/inboxapi"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/chats"
)

// pipelineHosts reach the inbox and the chats through the hive daemon when
// its Hello lists them, and through the running desktop otherwise. daemon is
// nil with experimental.daemon off. The daemon is asked on every call,
// because the process that owns the pipeline can change while this one runs.
func pipelineHosts(desktop *DesktopClient, daemon *daemonclient.Client) engineops.Hosts {
	caller := desktopForward{client: desktop}
	hosts := func(ctx context.Context, capability string) bool {
		if daemon == nil {
			return false
		}
		info, err := daemon.Hello(ctx)
		return err == nil && info.Has(capability)
	}
	return engineops.Hosts{
		Inbox: func(ctx context.Context) (inboxapi.API, error) {
			if hosts(ctx, wire.CapabilityPipeline) {
				return inboxapi.NewDaemon(daemon), nil
			}
			return inboxapi.NewDesktopForward(caller), nil
		},
		Chats: func(ctx context.Context) (chatapi.API, error) {
			if hosts(ctx, wire.CapabilityChats) {
				return chatapi.NewDaemon(daemon), nil
			}
			return chatapi.NewDesktopForward(caller), nil
		},
	}
}

// desktopForward reports a desktop that cannot be reached as unavailable,
// as the forwarded desktop tools do.
type desktopForward struct{ client *DesktopClient }

func (d desktopForward) Call(ctx context.Context, mcpPath, tool string, args map[string]any) (*mcp.CallToolResult, error) {
	res, err := d.client.Call(ctx, mcpPath, tool, args)
	var unreachable *desktopUnreachableError
	switch {
	case err == nil:
		return res, nil
	case errors.As(err, new(*ops.Error)):
		return nil, err
	case errors.As(err, &desktopNotRunningError{}):
		return nil, ops.Errorf(ops.KindUnavailable, "Hive Desktop is not running")
	case errors.As(err, &unreachable):
		return nil, ops.Errorf(ops.KindUnavailable, "%s", err.Error())
	}
	return nil, err
}

// fillChatToken gives chat.end the token of the chat this process runs in
// when the caller passed none, so `hive chat end` needs no argument.
func fillChatToken(info ops.Info, args map[string]any) {
	if info.Name != chats.ChatEnd.Name {
		return
	}
	if token, _ := args["token"].(string); token == "" {
		if env := os.Getenv(chats.TokenEnv); env != "" {
			args["token"] = env
		}
	}
}
