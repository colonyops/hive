package commands

import (
	"context"
	"errors"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/colonyops/hive/internal/hive/chatapi"
	"github.com/colonyops/hive/internal/hive/engineops"
	"github.com/colonyops/hive/internal/hive/inboxapi"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/chats"
)

// desktopHosts reach the inbox and the chats through the running desktop,
// which runs them.
func desktopHosts(client *DesktopClient) engineops.Hosts {
	caller := desktopForward{client: client}
	return engineops.Hosts{
		Inbox: func(context.Context) (inboxapi.API, error) { return inboxapi.NewDesktopForward(caller), nil },
		Chats: func(context.Context) (chatapi.API, error) { return chatapi.NewDesktopForward(caller), nil },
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
