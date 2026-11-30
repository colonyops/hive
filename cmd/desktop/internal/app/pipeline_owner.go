package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"

	"github.com/colonyops/hive/cmd/desktop/internal/app/pipelinelock"
)

// pipelineOwner tracks whether this process owns the pipeline on its data
// directory (ADR the-pipeline-has-one-owner-per-data-directory). A process
// that starts as a reader waits for the lock and takes the pipeline over when
// the owner quits.
type pipelineOwner struct {
	dir  string
	held atomic.Pointer[pipelinelock.HeldError]
	// lock is written by the takeover goroutine; Close reads it only after
	// waited has closed.
	lock *pipelinelock.Lock
	// waited closes when the takeover goroutine returns; nil when none ran.
	waited chan struct{}
}

// claimPipeline takes the pipeline lock for stateDir. Finding it held is not
// an error: this process then runs as a reader.
func (a *App) claimPipeline(ctx context.Context, stateDir string) error {
	a.pipeline.dir = stateDir
	lock, err := pipelinelock.Acquire(ctx, stateDir)
	if held, ok := errors.AsType[*pipelinelock.HeldError](err); ok {
		a.pipeline.held.Store(held)
		a.logger.Warn().Int("owner_pid", held.PID).Msg("another process owns the pipeline on this data directory; ingest is paused here")
		return nil
	}
	if err != nil {
		return err
	}
	a.pipeline.lock = lock
	return nil
}

// OwnsPipeline reports whether this process polls sources, runs flows and
// dispatches actions.
func (a *App) OwnsPipeline() bool { return a.pipeline.held.Load() == nil }

// PipelineOwnerPID returns the pid of the process that owns the pipeline, or 0
// when another process owns it and its pid is unknown.
func (a *App) PipelineOwnerPID() int {
	if held := a.pipeline.held.Load(); held != nil {
		return held.PID
	}
	return os.Getpid()
}

// pipelineRefusal is empty in the owner, and otherwise says who owns the
// pipeline, for the errors a reader returns.
func (a *App) pipelineRefusal() string {
	if held := a.pipeline.held.Load(); held != nil {
		return held.Error()
	}
	return ""
}

// pipelineOwnerOf calls refusal, a service's view of pipelineRefusal. A nil
// refusal means this process owns the pipeline.
func pipelineOwnerOf(refusal func() string) string {
	if refusal == nil {
		return ""
	}
	return refusal()
}

func (a *App) startPipeline(ctx context.Context) error {
	// The scheduler's first pass is the catch-up for everything that came due
	// while no owner ran, so it runs in mock modes too -- a fixture root
	// simply declares no schedules.
	a.scheduler.Start(ctx)
	if a.mock == "" {
		a.outputs.Start(ctx)
	}
	a.retention.Start(ctx)
	// The engine starts before anything that can append to the log. Its flow
	// installation is synchronous, so by the time a producer tick, a webhook
	// delivery or a test harness can append, there is a runner ready to route
	// it — no window in which a wake-up has nothing to wake.
	if err := a.engine.Start(ctx); err != nil {
		return fmt.Errorf("start flow engine: %w", err)
	}
	if a.producer != nil {
		a.producer.Start(ctx)
	}
	return nil
}

// awaitPipeline takes the pipeline over once its owner releases the lock. It
// runs on a.ctx, so Close ends the wait.
func (a *App) awaitPipeline() {
	a.pipeline.waited = make(chan struct{})
	go func() {
		defer close(a.pipeline.waited)
		lock, err := pipelinelock.Wait(a.ctx, a.pipeline.dir)
		if err != nil {
			if a.ctx.Err() == nil {
				a.logger.Warn().Err(err).Msg("waiting for the pipeline lock failed; ingest stays paused until restart")
			}
			return
		}
		if a.ctx.Err() != nil {
			_ = lock.Release()
			return
		}
		// The previous owner is gone, so whatever it left running is
		// interrupted, exactly as at an owner's start.
		if err := a.db.RecoverInterruptedOutputCommands(a.ctx); err != nil {
			a.logger.Warn().Err(err).Msg("recover interrupted commands on pipeline takeover")
		}
		if err := a.startPipeline(a.ctx); err != nil {
			a.logger.Error().Err(err).Msg("start pipeline on takeover; ingest stays paused until restart")
			_ = lock.Release()
			return
		}
		a.pipeline.lock = lock
		a.pipeline.held.Store(nil)
		a.logger.Info().Msg("took over the pipeline from the previous owner")
	}()
}

// stopAwaitingPipeline blocks until the takeover goroutine has returned. Call
// after a.ctx is cancelled and before the pipeline subsystems stop, so a
// takeover that won the race is torn down with them.
func (a *App) stopAwaitingPipeline() {
	if a.pipeline.waited != nil {
		<-a.pipeline.waited
	}
}
