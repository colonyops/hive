package daemonclient

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/colonyops/hive/internal/hive/chats"
	"github.com/colonyops/hive/internal/hive/chats/chatwire"
	daemonv1 "github.com/colonyops/hive/internal/hive/daemon/gen/hive/daemon/v1"
	"github.com/colonyops/hive/internal/hive/daemon/wire"
)

// ErrChatCallUnsupported is a daemon whose hive predates ChatCall.
var ErrChatCallUnsupported = errors.New("the daemon's hive is too old to show its chats in Hive Desktop; update hive and restart its daemon")

// Chats is the chats this daemon hosts, as a chats.Backend. A refusal comes
// back as a *refusal.Error with its kind. It never retries: a call such as
// StartSession may have run.
func (c *Client) Chats() chats.Backend {
	return chatwire.NewClient(c.logger, func(ctx context.Context, method string, input []byte) ([]byte, error) {
		resp, err := c.control.ChatCall(ctx, connect.NewRequest(&daemonv1.ChatCallRequest{Method: method, Input: input}))
		if err != nil {
			if connect.CodeOf(err) == connect.CodeUnimplemented {
				return nil, ErrChatCallUnsupported
			}
			return nil, wire.RefusalFromConnect(err)
		}
		return resp.Msg.GetOutput(), nil
	})
}
