package chats

import (
	"context"

	drivesvc "github.com/colonyops/hive/internal/hive/drive"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/ops"
)

// SessionGetter is the one store read a chat's Drive call starts with: the
// chat record is the authority on which workspace a document belongs to, so
// an agent never names the workspace itself.
type SessionGetter interface {
	Get(ctx context.Context, id string) (stores.AgentSession, error)
}

// DriveRecords gives the engine the chats it cannot look up itself, so a
// chat's Drive calls file under its workspace.
type DriveRecords struct{ Sessions SessionGetter }

func (c DriveRecords) Chat(ctx context.Context, id string) (drivesvc.Chat, error) {
	rec, err := c.Sessions.Get(ctx, id)
	if stores.IsNotFound(err) {
		return drivesvc.Chat{}, ops.Errorf(ops.KindNotFound, "session %q not found", id)
	}
	if err != nil {
		return drivesvc.Chat{}, err
	}
	return drivesvc.Chat{ID: rec.ID, Workspace: rec.Workspace}, nil
}
