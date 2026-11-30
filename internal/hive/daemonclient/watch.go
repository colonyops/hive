package daemonclient

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	daemonv1 "github.com/colonyops/hive/internal/hive/daemon/gen/hive/daemon/v1"
	"github.com/colonyops/hive/internal/hive/daemon/wire"
)

// WatchEvent is one change signal from the pipeline a daemon hosts. Payload
// is the event's JSON; events.Decode turns it back into its type.
type WatchEvent struct {
	Topic   string
	Seq     int64
	Payload []byte
}

var (
	// ErrWatchUnsupported is a daemon whose hive predates Watch.
	ErrWatchUnsupported = errors.New("the daemon's hive is too old to stream pipeline changes; update hive and restart its daemon")
	// ErrInvokeActionUnsupported is a daemon whose hive predates InvokeAction.
	ErrInvokeActionUnsupported = errors.New("the daemon's hive is too old to run inbox actions; update hive and restart its daemon")
	// ErrNotHostingPipeline is a daemon that hosts no inbox pipeline.
	ErrNotHostingPipeline = errors.New("the daemon does not host the inbox pipeline")
)

// Watch calls fn with each pipeline event in topics (every topic when empty)
// until ctx ends, which returns nil, or the stream breaks. It answers
// ErrWatchUnsupported for an older daemon and ErrNotHostingPipeline for one
// that hosts no pipeline. A stream that ends because the daemon stopped or
// stopped hosting returns an error, and the caller decides whether to watch
// again; Watch never starts a daemon.
func (c *Client) Watch(ctx context.Context, topics []string, fn func(WatchEvent)) error {
	stream, err := c.control.Watch(ctx, connect.NewRequest(&daemonv1.WatchRequest{Topics: topics}))
	if err != nil {
		return watchError(ctx, err)
	}
	defer func() { _ = stream.Close() }()
	for stream.Receive() {
		msg := stream.Msg()
		fn(WatchEvent{Topic: msg.GetTopic(), Seq: msg.GetSeq(), Payload: msg.GetPayload()})
	}
	return watchError(ctx, stream.Err())
}

func watchError(ctx context.Context, err error) error {
	if err == nil || ctx.Err() != nil {
		return nil
	}
	if code := connect.CodeOf(err); code == connect.CodeUnimplemented {
		return ErrWatchUnsupported
	} else if code == connect.CodeFailedPrecondition {
		return ErrNotHostingPipeline
	}
	return wire.FromConnectError(err)
}
