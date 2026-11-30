package commands

import (
	"context"
	"errors"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/hive/chatapi"
	"github.com/colonyops/hive/internal/hive/daemon/wire"
	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/engineops"
	"github.com/colonyops/hive/internal/hive/inboxapi"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/chats"
	"github.com/colonyops/hive/internal/ops/mcpops"
)

// pipelineHosts reach the inbox and the chats through the hive daemon when
// its Hello lists them, and through the running desktop otherwise. A nil
// daemon always means the desktop. The daemon is asked on every call, because
// the process that owns the pipeline can change while this one runs.
func pipelineHosts(desktop *DesktopClient, daemon *daemonclient.Client) engineops.Hosts {
	caller := desktopForward{client: desktop}
	hosts := daemonHosts(daemon)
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

func daemonHosts(daemon *daemonclient.Client) func(context.Context, string) bool {
	return func(ctx context.Context, capability string) bool {
		if daemon == nil {
			return false
		}
		info, err := daemon.Hello(ctx)
		return err == nil && info.Has(capability)
	}
}

// chatHostCaller reaches the process that runs the chats, for a Drive call
// a chat makes: the chat records that file its documents live there.
func chatHostCaller(desktop *DesktopClient, daemon *daemonclient.Client) mcpops.Caller {
	return chatHost{desktop: desktopForward{client: desktop}, daemon: daemon, hosts: daemonHosts(daemon)}
}

type chatHost struct {
	desktop desktopForward
	daemon  *daemonclient.Client
	hosts   func(context.Context, string) bool
}

func (c chatHost) Call(ctx context.Context, mcpPath, tool string, args map[string]any) (*mcp.CallToolResult, error) {
	if c.hosts(ctx, wire.CapabilityChats) {
		return c.daemon.EngineCaller().Call(ctx, mcpPath, tool, args)
	}
	return c.desktop.Call(ctx, mcpPath, tool, args)
}

// callChatHost runs a chat's Drive call on the chat host and answers a
// refusal as a tool error.
func callChatHost(ctx context.Context, host mcpops.Caller, info ops.Info, args map[string]any, log zerolog.Logger) (*mcp.CallToolResult, error) {
	res, err := host.Call(ctx, info.Toolset.MCPPath, info.ToolName, args)
	if refused, ok := errors.AsType[*ops.Error](err); ok {
		log.Debug().Err(err).Str("tool", info.ToolName).Msg("the chat host refused the call")
		return refusal(refused.Kind, refused.Msg), nil
	}
	return res, err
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
