package app

import (
	"context"
	"time"

	"github.com/colonyops/hive/internal/hive/daemon/wire"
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
func (a *App) PipelineClient() bool { return !a.OwnsPipeline() && a.daemonPipeline.Load() }

// PipelineMode is what endpoint.json says about this app and the pipeline.
func (a *App) PipelineMode() string {
	if a.PipelineClient() {
		return desktopendpoint.PipelineClient
	}
	return desktopendpoint.PipelineOwner
}

// joinDaemonPipeline asks the hive daemon whether it hosts the pipeline, and
// spawns it when none runs. Only with experimental.daemon on, which already
// routes sessions to the daemon. Mock modes stay in-process: the daemon
// would read the user's real settings.
func (a *App) joinDaemonPipeline(ctx context.Context) {
	if a.hiveDaemon == nil || a.mock != "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, daemonHelloTimeout)
	defer cancel()
	info, err := a.hiveDaemon.Hello(ctx)
	if err != nil {
		a.logger.Warn().Err(err).Msg("the hive daemon did not answer; this app runs the inbox pipeline itself")
		return
	}
	a.daemonPipeline.Store(info.Has(wire.CapabilityPipeline))
}
