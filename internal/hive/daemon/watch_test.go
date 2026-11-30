package daemon

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/daemon/daemonpath"
	"github.com/colonyops/hive/internal/hive/daemon/gen/hive/daemon/v1/daemonv1connect"
	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/pipeline/dispatch"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
)

// watchDaemon serves the control service over a socket with host as its
// pipeline host, and returns a client for it.
func watchDaemon(t *testing.T, host *pipelineHost) *daemonclient.Client {
	t.Helper()
	socket := daemonpath.SocketPath(t.TempDir())
	require.NoError(t, daemonpath.PrepareSocketDir(socket))
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	mux := http.NewServeMux()
	mux.Handle(daemonv1connect.NewDaemonServiceHandler(&controlServer{pipeline: host, logger: zerolog.Nop()}))
	server := newServer(mux)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return daemonclient.New(daemonclient.Options{Dialer: daemonclient.UnixDialer(socket), Logger: zerolog.Nop()})
}

func hostedForWatch(t *testing.T) (*pipelineHost, *hostedPipeline) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	bus := events.New(zerolog.Nop())
	t.Cleanup(func() {
		cancel()
		bus.Close()
	})
	live := &hostedPipeline{logger: zerolog.Nop(), ctx: ctx, cancel: cancel, bus: bus}
	host := &pipelineHost{}
	host.live.Store(live)
	return host, live
}

// watchInto runs Watch in the background and sends each decoded event on
// the returned channel. done receives Watch's result.
func watchInto(t *testing.T, client *daemonclient.Client, topics []string) (<-chan events.Event, <-chan error, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	got := make(chan events.Event, 16)
	done := make(chan error, 1)
	var lastSeq int64
	go func() {
		done <- client.Watch(ctx, topics, func(ev daemonclient.WatchEvent) {
			if ev.Seq != lastSeq+1 {
				t.Errorf("seq %d after %d", ev.Seq, lastSeq)
			}
			lastSeq = ev.Seq
			e, err := events.Decode(ev.Topic, ev.Payload)
			if err != nil {
				t.Errorf("decode %s: %v", ev.Topic, err)
				return
			}
			got <- e
		})
	}()
	return got, done, cancel
}

// publishUntil publishes e until the watch sees an event, because the stream
// subscribes after the client's call returns.
func publishUntil(t *testing.T, bus *events.Bus, e events.Event, got <-chan events.Event) events.Event {
	t.Helper()
	deadline := time.After(5 * time.Second)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		bus.Publish(t.Context(), e)
		select {
		case seen := <-got:
			return seen
		case <-deadline:
			t.Fatal("no watch event")
			return nil
		case <-tick.C:
		}
	}
}

func TestWatchRelaysTypedEvents(t *testing.T) {
	t.Parallel()
	host, live := hostedForWatch(t)
	client := watchDaemon(t, host)
	got, done, cancel := watchInto(t, client, nil)

	assert.Equal(t, events.SchedulesUpdated{Workspace: "ops"}, publishUntil(t, live.bus, events.SchedulesUpdated{Workspace: "ops"}, got))

	live.bus.Publish(t.Context(), events.NotificationRequested{Title: "PR merged", Sound: true, Data: map[string]any{"profileId": "work"}})
	select {
	case e := <-got:
		assert.Equal(t, events.NotificationRequested{Title: "PR merged", Sound: true, Data: map[string]any{"profileId": "work"}}, e)
	case <-time.After(5 * time.Second):
		t.Fatal("no notification")
	}

	cancel()
	require.NoError(t, <-done)
}

func TestWatchFiltersTopics(t *testing.T) {
	t.Parallel()
	host, live := hostedForWatch(t)
	client := watchDaemon(t, host)
	got, _, cancel := watchInto(t, client, []string{events.Name(events.InboxUpdated{})})
	defer cancel()

	live.bus.Publish(t.Context(), events.FlowsUpdated{Reason: "reload"})
	assert.Equal(t, events.InboxUpdated{}, publishUntil(t, live.bus, events.InboxUpdated{}, got))
}

func TestWatchEndsWhenTheDaemonStopsHosting(t *testing.T) {
	t.Parallel()
	host, live := hostedForWatch(t)
	client := watchDaemon(t, host)
	got, done, cancel := watchInto(t, client, nil)
	defer cancel()
	publishUntil(t, live.bus, events.InboxUpdated{}, got)

	live.cancel()
	select {
	case err := <-done:
		require.Error(t, err)
		require.NotErrorIs(t, err, daemonclient.ErrNotHostingPipeline)
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not end")
	}
}

func TestWatchWithoutAPipeline(t *testing.T) {
	t.Parallel()
	client := watchDaemon(t, &pipelineHost{})
	err := client.Watch(t.Context(), nil, func(daemonclient.WatchEvent) { t.Error("unexpected event") })
	require.ErrorIs(t, err, daemonclient.ErrNotHostingPipeline)

	client = watchDaemon(t, nil)
	err = client.Watch(t.Context(), nil, func(daemonclient.WatchEvent) { t.Error("unexpected event") })
	require.ErrorIs(t, err, daemonclient.ErrNotHostingPipeline)
}

func TestWatchDropsForASlowClientAndLeavesAGap(t *testing.T) {
	t.Parallel()
	_, live := hostedForWatch(t)
	out, cancel := live.subscribeWatch(t.Context(), []string{events.Name(events.NotificationRequested{})})
	defer cancel()

	for range watchQueue + 50 {
		live.bus.Publish(t.Context(), events.NotificationRequested{Title: "flood"})
	}

	// The queue is full, so the marker may be dropped too: send it until it
	// arrives.
	received := 0
	deadline := time.After(5 * time.Second)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case ev := <-out:
			received++
			e, err := events.Decode(ev.GetTopic(), ev.GetPayload())
			require.NoError(t, err)
			if e.(events.NotificationRequested).Title == "last" {
				assert.Greater(t, ev.GetSeq(), int64(received), "dropped events spend their seq, which leaves a gap")
				return
			}
		case <-tick.C:
			live.bus.Publish(t.Context(), events.NotificationRequested{Title: "last"})
		case <-deadline:
			t.Fatal("the last event never arrived")
		}
	}
}

func TestInvokeActionWithoutAPipelineIsUnavailable(t *testing.T) {
	t.Parallel()
	client := watchDaemon(t, &pipelineHost{})
	_, err := client.InvokeAction(t.Context(), "open", 1, dispatch.ActionInvocationInput{})
	r, ok := errors.AsType[*refusal.Error](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, ops.KindUnavailable, r.Kind)
}
