package app

import (
	"context"
	"time"

	"github.com/colonyops/hive/internal/hive/daemon/wire"
	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/platform/desktopendpoint"
)

// daemonHelloTimeout bounds the startup Hello, which may spawn the daemon and
// waits for its first try for the pipeline lock.
const daemonHelloTimeout = 15 * time.Second

// OwnsPipeline reports whether this process polls sources, runs flows and
// dispatches actions (ADR the-pipeline-has-one-owner-per-data-directory).
func (a *App) OwnsPipeline() bool { return a.ownership.Owns() }

// PipelineOwnerPID returns the pid of the process that owns the pipeline, or 0
// when another process owns it and its pid is unknown.
func (a *App) PipelineOwnerPID() int { return a.ownership.OwnerPID() }

// pipelineRefusal is empty in the owner, and otherwise says who owns the
// pipeline, for the errors a reader returns.
func (a *App) pipelineRefusal() string { return a.ownership.Refusal() }

// PipelineClient reports whether this app hands the pipeline to the hive
// daemon: the daemon hosts it, so writes and execs go there and change
// signals come from its Watch stream. A client still takes the lock when the
// daemon lets go of it, and stops being a client then.
func (a *App) PipelineClient() bool {
	return isPipelineClient(a.OwnsPipeline(), a.PipelineOwnerPID(), a.daemonPipelinePID.Load())
}

// isPipelineClient requires the lock holder to be the daemon itself: a daemon
// can host the pipeline of another state dir, such as the user's own while
// this app runs on an isolated one, and this app must not send its writes
// there.
func isPipelineClient(owns bool, ownerPID int, daemonPID int64) bool {
	return !owns && daemonPID != 0 && int64(ownerPID) == daemonPID
}

// noteDaemon records what a Hello said about the pipeline.
func (a *App) noteDaemon(info daemonclient.Info) {
	if info.Has(wire.CapabilityPipeline) {
		a.daemonPipelinePID.Store(int64(info.PID))
		return
	}
	a.daemonPipelinePID.Store(0)
}

// PipelineMode is what endpoint.json says about this app and the pipeline.
func (a *App) PipelineMode() string {
	if a.PipelineClient() {
		return desktopendpoint.PipelineClient
	}
	return desktopendpoint.PipelineOwner
}

// joinDaemonPipeline asks the hive daemon whether it hosts the pipeline, and
// spawns it when none runs. Only with experimental.daemon on, which already
// routes sessions to the daemon. A daemon this app spawns inherits its
// environment, mock mode and isolated paths included, so it resolves the
// same pipeline.
func (a *App) joinDaemonPipeline(ctx context.Context) {
	if a.hiveDaemon == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, daemonHelloTimeout)
	defer cancel()
	info, err := a.hiveDaemon.Hello(ctx)
	if err != nil {
		a.logger.Warn().Err(err).Msg("the hive daemon did not answer; this app runs the inbox pipeline itself")
		return
	}
	a.noteDaemon(info)
}

// Who runs the pipeline, for PipelineStatus.Runner.
const (
	PipelineRunnerApp    = "app"
	PipelineRunnerDaemon = "daemon"
	PipelineRunnerOther  = "other"
)

// PipelineStatus says which process runs the inbox pipeline: this app, the
// hive daemon with this app as its client, or another process while this app
// only reads.
type PipelineStatus struct {
	Runner string
	PID    int
	// DaemonSupervised is a daemon that `hive daemon install` started, so it
	// survives a reboot and keeps the inbox going without the app.
	DaemonSupervised bool
}

func (a *App) pipelineStatus(ctx context.Context) PipelineStatus {
	switch {
	case a.OwnsPipeline():
		return PipelineStatus{Runner: PipelineRunnerApp, PID: a.PipelineOwnerPID()}
	case a.PipelineClient():
		status := PipelineStatus{Runner: PipelineRunnerDaemon, PID: a.PipelineOwnerPID()}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if health, err := a.hiveDaemon.Health(ctx); err == nil {
			status.DaemonSupervised = health.Supervised
		} else {
			a.logger.Debug().Err(err).Msg("read the hive daemon's health for the pipeline status")
		}
		return status
	default:
		return PipelineStatus{Runner: PipelineRunnerOther, PID: a.PipelineOwnerPID()}
	}
}

// OnPipelineModeChange sets fn to run when this app takes the pipeline over
// after Start, so endpoint.json can follow. Call it before Start.
func (a *App) OnPipelineModeChange(fn func()) { a.pipelineModeChanged = fn }

// tookOverPipeline runs when the lock comes free and this app starts the
// pipeline: a client skipped the webhook listener, so it starts now.
func (a *App) tookOverPipeline(ctx context.Context) {
	a.startWebhook(ctx, true)
	if a.pipelineModeChanged != nil {
		a.pipelineModeChanged()
	}
}
