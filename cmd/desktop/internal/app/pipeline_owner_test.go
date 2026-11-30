package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/daemon"
	"github.com/colonyops/hive/internal/hive/daemon/daemontest"
	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/hivetest"
	"github.com/colonyops/hive/internal/hive/pipeline"
	"github.com/colonyops/hive/internal/hive/pipeline/dispatch"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
	"github.com/colonyops/hive/internal/hive/pipeline/settings"
	"github.com/colonyops/hive/internal/hive/pipeline/store/queries"
	"github.com/colonyops/hive/internal/platform/desktopendpoint"
)

// claimBeside runs a daemon with experimental.daemon set to flag, asks it
// the way New does, and claims the pipeline on the daemon's state dir.
func claimBeside(t *testing.T, flag bool) *App {
	t.Helper()
	a, _ := claimBesideIn(t, flag)
	return a
}

// claimBesideIn is claimBeside that also answers the daemon's desktop config
// dir.
func claimBesideIn(t *testing.T, flag bool) (*App, string) {
	t.Helper()
	hostPipeline := daemontest.HostPipeline(t)
	var stateDir, configDir string
	socket := daemontest.Socket(t, hivetest.Mux{}, func(o *daemon.Options) {
		hostPipeline(o)
		o.Config.Experimental.Daemon = flag
		stateDir = filepath.Join(o.Config.DataDir, "desktop")
		configDir = o.PipelineEnv(settings.EnvConfigDir)
	})
	ctx, cancel := context.WithCancel(t.Context())
	a := &App{
		logger:     zerolog.Nop(),
		ctx:        ctx,
		cancel:     cancel,
		Events:     events.New(zerolog.Nop()),
		hiveDaemon: daemonclient.New(daemonclient.Options{Dialer: daemonclient.UnixDialer(socket), Logger: zerolog.Nop()}),
	}
	t.Cleanup(func() {
		cancel()
		a.background.Wait()
		a.Events.Close()
	})
	a.joinDaemonPipeline(t.Context())

	db, err := queries.Open(t.Context(), stateDir, queries.DefaultOpenOptions())
	require.NoError(t, err)
	a.ownership, err = pipeline.Claim(t.Context(), zerolog.Nop(), stateDir, db)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = db.Close()
		_ = a.ownership.Release()
	})
	return a, configDir
}

func TestDesktopBecomesTheClientOfADaemonThatHostsThePipeline(t *testing.T) {
	t.Parallel()
	a := claimBeside(t, true)

	assert.False(t, a.OwnsPipeline())
	assert.True(t, a.PipelineClient())
	assert.Equal(t, desktopendpoint.PipelineClient, a.PipelineMode())
}

func TestDesktopOwnsThePipelineBesideADaemonThatDoesNotHostIt(t *testing.T) {
	t.Parallel()
	a := claimBeside(t, false)

	assert.True(t, a.OwnsPipeline())
	assert.False(t, a.PipelineClient())
	assert.Equal(t, desktopendpoint.PipelineOwner, a.PipelineMode())
}

func TestAClientIsOnlyEverTheClientOfTheLockHolder(t *testing.T) {
	t.Parallel()
	assert.True(t, isPipelineClient(false, 41, 41))
	assert.False(t, isPipelineClient(true, 41, 41), "an owner is no client")
	assert.False(t, isPipelineClient(false, 41, 0), "the daemon hosts nothing")
	assert.False(t, isPipelineClient(false, 41, 42), "the daemon hosts another state dir's pipeline")
	assert.False(t, isPipelineClient(false, 0, 42), "the holder is unknown")
}

func TestClientRelaysTheDaemonPipelineEvents(t *testing.T) {
	t.Parallel()
	a, configDir := claimBesideIn(t, true)
	got := make(chan events.ActionsUpdated, 8)
	events.Subscribe(a.ctx, a.Events, "test", events.Buffer(8), func(_ context.Context, e events.ActionsUpdated) { got <- e })
	a.startPipelineRelay()

	path := filepath.Join(configDir, "actions.yml")
	seeded, err := os.ReadFile(path)
	require.NoError(t, err)
	// The relay publishes a resync on connect, with no count. The daemon's own
	// reload counts the seeded actions. Rewrites are spaced out, because each
	// one restarts the watcher's debounce.
	deadline := time.After(10 * time.Second)
	for attempt := 0; ; attempt++ {
		require.NoError(t, os.WriteFile(path, append(seeded, []byte(fmt.Sprintf("\n# touched %d\n", attempt))...), 0o600))
		wait := time.After(time.Second)
	drain:
		for {
			select {
			case e := <-got:
				if e.Count > 0 {
					return
				}
			case <-wait:
				break drain
			case <-deadline:
				t.Fatal("the daemon's actions reload never reached this app's bus")
			}
		}
	}
}

type recordedNotifier struct {
	got chan dispatch.SystemNotification
}

func (r recordedNotifier) Notify(_ context.Context, n dispatch.SystemNotification) error {
	r.got <- n
	return nil
}

type fixedGate dispatch.NotificationPolicy

func (g fixedGate) NotificationPolicy() dispatch.NotificationPolicy {
	return dispatch.NotificationPolicy(g)
}

func TestDaemonNotificationsFollowThisAppsPolicy(t *testing.T) {
	t.Parallel()
	notifier := recordedNotifier{got: make(chan dispatch.SystemNotification, 1)}
	a := &App{logger: zerolog.Nop(), Events: events.New(zerolog.Nop()), notifier: notifier}
	defer a.Events.Close()
	raised := make(chan events.NotificationRaised, 1)
	events.Subscribe(t.Context(), a.Events, "test", events.Buffer(1), func(_ context.Context, e events.NotificationRaised) { raised <- e })

	a.notifyGate = fixedGate{Allowed: false}
	a.deliverDaemonNotification(t.Context(), events.NotificationRequested{Title: "muted"})
	assert.Empty(t, notifier.got)

	a.notifyGate = fixedGate{Allowed: true, Sound: false, InApp: true}
	a.deliverDaemonNotification(t.Context(), events.NotificationRequested{
		Title: "PR merged", Sound: true, Data: map[string]any{"profileId": "work", "itemId": float64(9)},
	})
	shown := <-notifier.got
	assert.True(t, shown.InApp, "focus is this app's call")
	assert.False(t, shown.Sound, "the app's sound setting wins")
	assert.Equal(t, int64(9), shown.Data["itemId"])
	select {
	case e := <-raised:
		assert.Equal(t, events.NotificationRaised{ProfileID: "work", ItemID: 9, Title: "PR merged", InApp: true}, e)
	case <-time.After(5 * time.Second):
		t.Fatal("no NotificationRaised")
	}
}

func TestClientRefreshesSourcesInTheDaemon(t *testing.T) {
	t.Parallel()
	a := claimBeside(t, true)
	sources := newSourcesService(routedSources{a})

	// The daemon runs in a mock mode with no producer, so its own refusal
	// proves the call went there and not to this app's reader.
	_, err := sources.Refresh(t.Context())
	var appErr *Error
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, KindUnavailable, appErr.Kind)
	assert.Contains(t, appErr.Msg, "unavailable in this mode")

	summary, err := sources.Run(t.Context())
	require.NoError(t, err)
	assert.Zero(t, summary)

	catalog, err := a.InboxAPI().ActionList(t.Context())
	require.NoError(t, err)
	assert.True(t, catalog.Valid)
}

func TestClientInvokesActionsInTheDaemon(t *testing.T) {
	t.Parallel()
	a := claimBeside(t, true)
	service := &InboxService{invoker: routedActions{a}}

	// A reader refuses as unavailable before it looks at the item; the
	// daemon's not_found proves the call ran there, with its kind intact.
	_, err := service.InvokeAction(t.Context(), InvokeActionRequest{ActionID: "open", ItemID: 424242})
	var appErr *Error
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, KindNotFound, appErr.Kind, appErr.Msg)
	assert.Contains(t, appErr.Msg, "inbox item 424242 not found")
}

func TestPipelineStatusNamesWhoRunsThePipeline(t *testing.T) {
	t.Parallel()
	client := claimBeside(t, true).pipelineStatus(t.Context())
	assert.Equal(t, PipelineRunnerDaemon, client.Runner)
	assert.Equal(t, os.Getpid(), client.PID, "the test daemon runs in this process")
	assert.False(t, client.DaemonSupervised)

	owner := claimBeside(t, false).pipelineStatus(t.Context())
	assert.Equal(t, PipelineRunnerApp, owner.Runner)
}
