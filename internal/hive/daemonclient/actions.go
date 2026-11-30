package daemonclient

import (
	"context"
	"encoding/json"
	"fmt"

	"connectrpc.com/connect"

	daemonv1 "github.com/colonyops/hive/internal/hive/daemon/gen/hive/daemon/v1"
	"github.com/colonyops/hive/internal/hive/daemon/wire"
	"github.com/colonyops/hive/internal/hive/pipeline/dispatch"
)

// InvokeAction runs an inbox action the user confirmed, in the pipeline the
// daemon hosts. A refusal comes back as a *refusal.Error with its kind; a
// daemon from before the call answers ErrInvokeActionUnsupported. It never
// retries: the action may have run.
func (c *Client) InvokeAction(ctx context.Context, actionID string, itemID int64, input dispatch.ActionInvocationInput) (dispatch.ActionRunView, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return dispatch.ActionRunView{}, fmt.Errorf("encode the action input: %w", err)
	}
	resp, err := c.control.InvokeAction(ctx, connect.NewRequest(&daemonv1.InvokeActionRequest{
		ActionId: actionID,
		ItemId:   itemID,
		Input:    raw,
	}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeUnimplemented {
			return dispatch.ActionRunView{}, ErrInvokeActionUnsupported
		}
		return dispatch.ActionRunView{}, wire.RefusalFromConnect(err)
	}
	var run dispatch.ActionRunView
	if err := json.Unmarshal(resp.Msg.GetRun(), &run); err != nil {
		return dispatch.ActionRunView{}, fmt.Errorf("decode the action run: %w", err)
	}
	return run, nil
}
