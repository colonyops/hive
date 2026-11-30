package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/pipeline/dispatch"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
)

const (
	relayMinBackoff = time.Second
	relayMaxBackoff = 30 * time.Second
)

// resyncEvents wake every view that reads pipeline state. The relay publishes
// them when it connects and after a gap, because what changed while it was
// not listening is unknown.
var resyncEvents = []events.Event{
	events.InboxUpdated{},
	events.JobsUpdated{},
	events.FlowsUpdated{Reason: "resync"},
	events.ActionsUpdated{},
	events.AgentWorkspacesUpdated{},
	events.AgentChatsUpdated{},
	events.SchedulesUpdated{},
}

// relayTopics is every relayed event except NotificationRaised: this app
// raises its own after it delivers a NotificationRequested, because only it
// knows whether the delivery was in-app.
func relayTopics() []string {
	return slices.DeleteFunc(events.RelayedNames(), func(name string) bool {
		return name == events.Name(events.NotificationRaised{})
	})
}

// startPipelineRelay relays the daemon pipeline's events to this app's bus
// while this app is the daemon's client.
func (a *App) startPipelineRelay() {
	if a.hiveDaemon == nil {
		return
	}
	a.background.Go(func() { a.relayDaemonPipeline(a.ctx) })
	cancel := events.Subscribe(a.ctx, a.Events, "app.daemon-notifications", events.Buffer(32), a.deliverDaemonNotification)
	a.background.Go(func() {
		<-a.ctx.Done()
		cancel()
	})
}

// relayDaemonPipeline publishes the daemon pipeline's events on this app's
// bus, so the Wails adapter and the tray work as they do in-process. It
// returns when this app owns the pipeline or the daemon is too old to stream.
func (a *App) relayDaemonPipeline(ctx context.Context) {
	backoff := relayMinBackoff
	for ctx.Err() == nil && !a.OwnsPipeline() {
		if !a.PipelineClient() {
			a.refreshDaemonPipeline(ctx)
		}
		// PipelineClient checks the lock holder too: a daemon that hosts
		// another state dir's pipeline has nothing this app should show.
		if a.PipelineClient() {
			a.resyncPipelineViews(ctx)
			began := time.Now()
			err := a.watchDaemonPipeline(ctx)
			if time.Since(began) > relayMaxBackoff {
				backoff = relayMinBackoff
			}
			switch {
			case errors.Is(err, daemonclient.ErrWatchUnsupported):
				a.logger.Info().Msg("the hive daemon cannot stream pipeline changes; update hive and restart its daemon")
				return
			case errors.Is(err, daemonclient.ErrNotHostingPipeline):
				a.daemonPipelinePID.Store(0)
			case err != nil:
				// A transport blip says nothing about who holds the lock, so
				// the routes stay on the daemon until a Hello says otherwise.
				a.logger.Debug().Err(err).Msg("the pipeline watch ended")
				a.refreshDaemonPipeline(ctx)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, relayMaxBackoff)
	}
}

func (a *App) watchDaemonPipeline(ctx context.Context) error {
	var last int64
	return a.hiveDaemon.Watch(ctx, relayTopics(), func(ev daemonclient.WatchEvent) {
		if last > 0 && ev.Seq != last+1 {
			a.resyncPipelineViews(ctx)
		}
		last = ev.Seq
		e, err := events.Decode(ev.Topic, ev.Payload)
		if err != nil {
			a.logger.Warn().Err(err).Msg("decode a pipeline event from the hive daemon")
			return
		}
		a.Events.Publish(ctx, e)
	})
}

// refreshDaemonPipeline asks the daemon again whether it hosts the pipeline.
// Hello starts a daemon when none runs, as every daemon call here does.
func (a *App) refreshDaemonPipeline(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, daemonHelloTimeout)
	defer cancel()
	info, err := a.hiveDaemon.Hello(ctx)
	if err != nil {
		a.logger.Debug().Err(err).Msg("ask the hive daemon about the pipeline")
		return
	}
	a.noteDaemon(info)
}

func (a *App) resyncPipelineViews(ctx context.Context) {
	for _, e := range resyncEvents {
		a.Events.Publish(ctx, e)
	}
}

// deliverDaemonNotification shows a notification the daemon rendered, under
// this app's policy: the daemon has no window, so it cannot tell whether a
// delivery belongs in the app or in an OS banner.
func (a *App) deliverDaemonNotification(ctx context.Context, n events.NotificationRequested) {
	if a.notifier == nil {
		return
	}
	policy := dispatch.NotificationPolicy{Allowed: true, Sound: true}
	if a.notifyGate != nil {
		policy = a.notifyGate.NotificationPolicy()
	}
	if !policy.Allowed {
		return
	}
	itemID := jsonInt(n.Data["itemId"])
	data := n.Data
	if itemID != 0 {
		data["itemId"] = itemID
	}
	if err := a.notifier.Notify(ctx, dispatch.SystemNotification{
		Title:    n.Title,
		Body:     n.Body,
		Severity: n.Severity,
		Sound:    n.Sound && policy.Sound,
		InApp:    policy.InApp,
		Data:     data,
	}); err != nil {
		a.logger.Warn().Err(err).Str("title", n.Title).Msg("show a notification from the hive daemon")
		return
	}
	profileID, _ := n.Data["profileId"].(string)
	a.Events.Publish(ctx, events.NotificationRaised{
		ProfileID: profileID,
		ItemID:    itemID,
		Title:     n.Title,
		Body:      n.Body,
		Severity:  n.Severity,
		InApp:     policy.InApp,
	})
}

// jsonInt reads an integer that crossed the wire as JSON, where it decodes
// as float64.
func jsonInt(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	}
	return 0
}
