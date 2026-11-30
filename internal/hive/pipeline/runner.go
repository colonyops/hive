// Package pipeline is the inbox pipeline: the poll producer, the flow engine,
// the output worker and retention. One process per data directory owns it
// (ADR the-pipeline-has-one-owner-per-data-directory). Any other process on the
// same directory only reads, and takes the pipeline over when the owner quits.
package pipeline

import (
	"context"
	"fmt"
	"time"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/hive/pipeline/actions"
	"github.com/colonyops/hive/internal/hive/pipeline/activity"
	"github.com/colonyops/hive/internal/hive/pipeline/dispatch"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
	"github.com/colonyops/hive/internal/hive/pipeline/flow"
	"github.com/colonyops/hive/internal/hive/pipeline/ingest"
	"github.com/colonyops/hive/internal/hive/pipeline/jobs"
	"github.com/colonyops/hive/internal/hive/pipeline/runtime"
	"github.com/colonyops/hive/internal/hive/pipeline/runtime/js"
	"github.com/colonyops/hive/internal/hive/pipeline/settings"
	"github.com/colonyops/hive/internal/hive/pipeline/store/queries"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/platform/execenv"
)

// Config is the state the Runner works over. The host opens and closes all of
// it; the Runner closes none of it.
type Config struct {
	// Ownership decides whether this Runner runs the pipeline. The host
	// claims it before it builds anything over the database.
	Ownership *Ownership
	DB        *queries.DB
	Stores    *stores.Stores
	Bus       *events.Bus
	Flows     *flow.FlowStore
	Actions   *actions.ActionStore
	Fetchers  Fetchers
	Env       *execenv.Resolver
	Activity  activity.Recorder
	Jobs      jobs.Recorder
	// PollInterval is the validated, clamped interval the producer polls on.
	PollInterval time.Duration
	Retention    settings.RetentionSettings
	PauseIngest  time.Duration
	// Mock builds no producer and never starts the output worker's loop, so a
	// fixture run stays deterministic. The worker still runs explicit
	// confirmations, which keeps the configured action path real in e2e.
	Mock bool
}

// Ports are what the output worker's executors reach outside the pipeline.
type Ports struct {
	// Notifier delivers a notify terminal's notification. nil makes every
	// notification fail as unconfigured.
	Notifier   dispatch.SystemNotifier
	Gate       dispatch.NotificationGate
	Launcher   dispatch.SessionLauncher
	Workspaces dispatch.WorkspaceSessionLauncher
	Messages   func() dispatch.MessageService
	Tasks      func() dispatch.TaskCreator
	Remotes    dispatch.RemoteGenerator
}

// Component is work that only the pipeline owner runs, such as the chat
// scheduler. It starts after the flow engine and before the worker, retention
// and producer, and it stops before the producer and the worker.
type Component interface {
	Start(ctx context.Context)
	Stop()
}

// Runner owns the pipeline's background work and the lock that decides
// whether this process runs it.
type Runner struct {
	// onTakeover runs after a reader takes the lock over and starts the
	// pipeline.
	onTakeover func(context.Context)
	logger     zerolog.Logger
	bus        *events.Bus
	own        *Ownership
	mock       bool
	// fetchers are dropped by RefreshSources, so a refresh refetches.
	fetchers Fetchers

	// ctx is the Runner's lifetime. The takeover wait and the bus publishes
	// run on it, and Stop cancels it. A publish from the producer or a webhook
	// delivery has no caller context to thread.
	ctx    context.Context //nolint:containedctx // see above
	cancel context.CancelFunc

	// waited closes when the takeover goroutine returns; nil when none ran.
	waited chan struct{}

	owned []Component

	// scripts is the one script-language registry in the process. The engine's
	// runners and a dry run's throwaway runner resolve `function` nodes through
	// the same one, so a flow cannot execute differently depending on which
	// asked for it.
	scripts *runtime.ScriptRegistry
	engine  *runtime.Engine
	// sources resolves the flow set into live connector instances. The poll
	// producer takes its pull-mode instances and the webhook listener its
	// push-mode ones.
	sources  *ingest.Resolver
	producer *ingest.Producer
	// dispatcher is shared with the worker: a terminal action runs the same
	// executors without a durable command behind it.
	dispatcher *dispatch.Dispatcher
	worker     *dispatch.Worker
	retention  *ingest.Maintenance
}

// New builds the pipeline over cfg. Nothing runs until Start, and ctx bounds
// the Runner's lifetime.
func New(ctx context.Context, logger zerolog.Logger, cfg Config, ports Ports) *Runner {
	runCtx, cancel := context.WithCancel(ctx)
	r := &Runner{
		logger:   logger,
		bus:      cfg.Bus,
		own:      cfg.Ownership,
		mock:     cfg.Mock,
		fetchers: cfg.Fetchers,
		ctx:      runCtx,
		cancel:   cancel,
	}

	r.retention = ingest.NewMaintenance(cfg.DB, retentionPolicy(cfg.Retention), ingest.DefaultRetentionInterval, logger)
	r.scripts = runtime.NewScriptRegistry()
	r.scripts.Register(js.New(runtime.NewScriptPool(0)))
	// The engine runs in mock modes too: a fixture that seeds inbox items also
	// appends the source snapshot they came from, so the engine's replay
	// recomputes the membership the fixture declared.
	r.engine = runtime.NewEngine(runtime.EngineOptions{
		Log:      cfg.Stores.EventLog,
		Items:    cfg.Stores.InboxItems,
		Commits:  cfg.Stores.EventLog,
		KV:       cfg.Stores.NodeKV,
		Flows:    cfg.Flows,
		Scripts:  r.scripts,
		Logger:   logger,
		Events:   cfg.Bus,
		Recorder: cfg.Activity,
	})
	r.sources = ingest.NewResolver(cfg.Flows, sourceFactories(cfg.Fetchers, cfg.Env), logger)
	if !cfg.Mock {
		r.producer = ingest.NewProducer(ingest.ProducerDeps{
			Ingester:  cfg.Stores.InboxItems,
			Snapshots: cfg.Stores.EventLog,
			Heads:     cfg.Stores.SourceHeads,
			Sources:   r.sources,
			Interval:  cfg.PollInterval,
			Notifier:  r,
			Logger:    logger,
		})
		r.producer.SetRecorder(cfg.Activity)
		r.producer.SetDebugPause(cfg.PauseIngest)
	}

	r.dispatcher = dispatch.NewDispatcher(outputExecutors(ports.Launcher, ports.Workspaces, ports.Messages, ports.Tasks, r.observedNotifier(ports.Notifier), ports.Gate, cfg.Stores.InboxItems, cfg.Env, logger), ports.Remotes)
	r.worker = dispatch.NewWorker(cfg.Stores.OutputCommands, dispatch.NewFlowActions(cfg.Flows, cfg.Actions), r.dispatcher, dispatch.DefaultOutputWorkerInterval, logger)
	r.worker.SetRecorder(cfg.Activity)
	r.worker.SetJobRecorder(cfg.Jobs)
	r.worker.SetRunLogSink(cfg.Stores.ActionRuns)
	return r
}

// Own adds c to the work only the owner runs. Call it before Start.
func (r *Runner) Own(c Component) { r.owned = append(r.owned, c) }

// OnTakeover sets fn to run after this reader takes the lock over and starts
// the pipeline. Call it before Start.
func (r *Runner) OnTakeover(fn func(context.Context)) { r.onTakeover = fn }

// Start runs the pipeline when this process owns it. A reader instead waits
// for the lock in the background and starts the pipeline when it gets it.
func (r *Runner) Start(ctx context.Context) error {
	if r.OwnsPipeline() {
		return r.startOwned(ctx)
	}
	r.awaitTakeover()
	return nil
}

// Stop ends the takeover wait and stops the work that starts terminals and
// fetches: the owned components, the producer and the output worker. A host
// calls it before it stops its terminals, then calls Close.
func (r *Runner) Stop() {
	r.cancel()
	if r.waited != nil {
		<-r.waited
	}
	for _, c := range r.owned {
		c.Stop()
	}
	if r.producer != nil {
		r.producer.Stop()
	}
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(r.ctx), 3*time.Second)
	if err := r.worker.Stop(stopCtx); err != nil {
		r.logger.Warn().Err(err).Msg("action dispatch shutdown")
	}
	cancel()
}

// Close stops the flow engine and retention. Call it after Stop, once nothing
// appends to the event log, and release the Ownership after the database
// closes. It is safe to call more than once.
func (r *Runner) Close() {
	r.engine.Stop()
	r.retention.Stop()
}

// OwnsPipeline reports whether this process runs the pipeline.
func (r *Runner) OwnsPipeline() bool { return r.own.Owns() }

// Producer is the poll producer, or nil in mock modes.
func (r *Runner) Producer() *ingest.Producer { return r.producer }

// Worker is the output worker.
func (r *Runner) Worker() *dispatch.Worker { return r.worker }

// Dispatcher runs action executors without a durable command.
func (r *Runner) Dispatcher() *dispatch.Dispatcher { return r.dispatcher }

// Scripts is the process's script-language registry.
func (r *Runner) Scripts() *runtime.ScriptRegistry { return r.scripts }

// Sources resolves the flow set into connector instances.
func (r *Runner) Sources() *ingest.Resolver { return r.sources }

// RefreshSources clears the fetch caches and drains every source now. Engine
// commits are asynchronous, so a caller reading items back should retry
// briefly. Mock modes have no producer and answer unavailable.
func (r *Runner) RefreshSources(ctx context.Context) (ingest.TickSummary, error) {
	if r.fetchers.GitHub != nil {
		r.fetchers.GitHub.InvalidateAll()
	}
	// A feed's cache holds its ETag as well as its window, so dropping it is
	// what makes refresh refetch rather than answer 304 from the last window.
	if r.fetchers.RSS != nil {
		r.fetchers.RSS.InvalidateAll()
	}
	return r.RunSources(ctx)
}

// RunSources drains every source now against whatever the fetch caches hold.
func (r *Runner) RunSources(ctx context.Context) (ingest.TickSummary, error) {
	if owner := r.own.Refusal(); owner != "" {
		return ingest.TickSummary{}, refusal.Errorf(ops.KindUnavailable, "source refresh runs in the process that owns the pipeline: %s", owner)
	}
	if r.producer == nil {
		return ingest.TickSummary{}, refusal.Errorf(ops.KindUnavailable, "source refresh is unavailable in this mode")
	}
	return r.producer.Refresh(ctx), nil
}

// ReloadFlows reinstalls the engine's runners against the current flow set.
func (r *Runner) ReloadFlows() { r.engine.Reload() }

// PublishLogAppended announces that the event log grew and wakes the engine to
// route it. The producer, the webhook listener and a host that writes the log
// directly all go through it.
func (r *Runner) PublishLogAppended(nextOffset int64) {
	r.engine.Wake()
	r.bus.Publish(r.ctx, events.LogAppended{NextOffset: nextOffset})
}

func (r *Runner) startOwned(ctx context.Context) error {
	// The engine starts first: an error leaves nothing else running, and its
	// flow installation is synchronous, so by the time a producer tick, a
	// webhook delivery or a test harness can append, a runner is ready to
	// route it.
	if err := r.engine.Start(ctx); err != nil {
		return fmt.Errorf("start flow engine: %w", err)
	}
	// The chat scheduler's first pass is the catch-up for everything that came
	// due while no owner ran, so it runs in mock modes too.
	for _, c := range r.owned {
		c.Start(ctx)
	}
	if !r.mock {
		r.worker.Start(ctx)
	}
	r.retention.Start(ctx)
	if r.producer != nil {
		r.producer.Start(ctx)
	}
	return nil
}

func (r *Runner) awaitTakeover() {
	r.waited = make(chan struct{})
	go func() {
		defer close(r.waited)
		lock, err := r.own.await(r.ctx)
		if err != nil {
			if r.ctx.Err() == nil {
				r.logger.Warn().Err(err).Msg("waiting for the pipeline lock failed; ingest stays paused until restart")
			}
			return
		}
		// Stop may have cancelled the wait after the lock came free.
		if r.ctx.Err() != nil {
			_ = lock.Release()
			return
		}
		if err := r.startOwned(r.ctx); err != nil {
			r.logger.Error().Err(err).Msg("start pipeline on takeover; ingest stays paused until restart")
			_ = lock.Release()
			return
		}
		r.own.adopt(lock)
		r.logger.Info().Msg("took over the pipeline from the previous owner")
		if r.onTakeover != nil {
			r.onTakeover(r.ctx)
		}
	}()
}
