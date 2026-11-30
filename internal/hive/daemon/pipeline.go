package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/domain/session"
	"github.com/colonyops/hive/internal/domain/terminal"
	"github.com/colonyops/hive/internal/hive"
	"github.com/colonyops/hive/internal/hive/chatapi"
	"github.com/colonyops/hive/internal/hive/chats"
	"github.com/colonyops/hive/internal/hive/chats/prompts"
	"github.com/colonyops/hive/internal/hive/chats/schedule"
	daemonv1 "github.com/colonyops/hive/internal/hive/daemon/gen/hive/daemon/v1"
	"github.com/colonyops/hive/internal/hive/daemon/wire"
	drivesvc "github.com/colonyops/hive/internal/hive/drive"
	"github.com/colonyops/hive/internal/hive/engineops"
	"github.com/colonyops/hive/internal/hive/inboxapi"
	"github.com/colonyops/hive/internal/hive/pipeline"
	"github.com/colonyops/hive/internal/hive/pipeline/actions"
	"github.com/colonyops/hive/internal/hive/pipeline/activity"
	"github.com/colonyops/hive/internal/hive/pipeline/dirwatch"
	"github.com/colonyops/hive/internal/hive/pipeline/dispatch"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
	"github.com/colonyops/hive/internal/hive/pipeline/flow"
	"github.com/colonyops/hive/internal/hive/pipeline/settings"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/webhook"
	"github.com/colonyops/hive/internal/hive/pipeline/store/queries"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/hive/sessionapi"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/platform/credentials"
	"github.com/colonyops/hive/internal/platform/desktopendpoint"
	"github.com/colonyops/hive/internal/platform/execenv"
	tmuxbin "github.com/colonyops/hive/internal/platform/tmux/bin"
	tmuxcc "github.com/colonyops/hive/internal/platform/tmux/control"
	"github.com/colonyops/hive/pkg/logutils"
)

// pipelineHost runs the inbox pipeline and the chats while this daemon holds
// the pipeline lock (ADR the-pipeline-has-one-owner-per-data-directory) and
// config.yaml has experimental.daemon on. It tries for the lock at start and
// on every tick, and hosts nothing while another process holds it. The flag
// matters because a desktop with it off never becomes the daemon's client:
// a daemon that hosted anyway would leave that desktop a paused reader.
type pipelineHost struct {
	logger   zerolog.Logger
	dataDir  string
	engine   *hive.Engine
	sessions sessionapi.API
	// env reads the environment the desktop paths resolve from.
	env func(string) string

	// live is read without tryMu, so Hello and the engine calls never wait
	// on a database open or a startup compaction, except for the first try:
	// settled waits up to settleWait for it.
	live atomic.Pointer[hostedPipeline]
	// tryMu serializes try and close.
	tryMu      sync.Mutex
	warnedPath bool
	// closed is set by close, so a try that a late Hello asks for opens
	// nothing after shutdown.
	closed bool
	// tried closes after the first try, so a Hello right after a spawn
	// answers what this daemon hosts.
	tried chan struct{}
	// retry asks run for a try before the next tick.
	retry chan struct{}
}

func newPipelineHost(logger zerolog.Logger, dataDir string, engine *hive.Engine, sessions sessionapi.API) *pipelineHost {
	return &pipelineHost{
		logger:   logutils.Component(logger, "daemon-pipeline"),
		dataDir:  dataDir,
		engine:   engine,
		sessions: sessions,
		env:      os.Getenv,
		tried:    make(chan struct{}),
		retry:    make(chan struct{}, 1),
	}
}

// run tries for the pipeline now and then every interval, and closes what it
// hosts when ctx ends.
func (h *pipelineHost) run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	h.try(ctx)
	close(h.tried)
	for {
		select {
		case <-ctx.Done():
			h.close()
			return
		case <-ticker.C:
			h.try(ctx)
		case <-h.retry:
			h.try(ctx)
		}
	}
}

func (h *pipelineHost) try(ctx context.Context) {
	h.tryMu.Lock()
	defer h.tryMu.Unlock()
	if ctx.Err() != nil || h.closed {
		return
	}
	if !h.engine.Config().Experimental.Daemon {
		if live := h.live.Swap(nil); live != nil {
			h.logger.Info().Msg("experimental.daemon is off; the pipeline stops so Hive Desktop can own it")
			live.close()
		}
		return
	}
	if h.live.Load() != nil {
		return
	}
	paths, store, cfg, err := h.resolve()
	if err != nil {
		h.logger.Warn().Err(err).Msg("read the desktop settings; the pipeline stays off")
		return
	}
	if !samePath(paths.HiveDataDir, h.dataDir) {
		if !h.warnedPath {
			h.warnedPath = true
			h.logger.Warn().Str("pipeline_data_dir", paths.HiveDataDir).Str("data_dir", h.dataDir).
				Msg("the desktop settings name another hive data dir; this daemon does not host its pipeline")
		}
		return
	}
	if ep, err := desktopendpoint.Read(h.dataDir); err == nil && ep.HoldsPipelineWithoutLock() {
		h.logger.Debug().Int("desktop_pid", ep.PID).Msg("a desktop from before the pipeline lock runs; leaving the pipeline to it")
		return
	}
	// A probe first, so a held lock costs no database open on every tick.
	lock, err := pipeline.AcquireLock(ctx, paths.StateDir)
	if _, held := errors.AsType[*pipeline.HeldError](err); held {
		return
	}
	if err != nil {
		h.logger.Warn().Err(err).Msg("probe the pipeline lock")
		return
	}
	if err := lock.Release(); err != nil {
		h.logger.Warn().Err(err).Msg("release the pipeline lock probe")
		return
	}

	live, err := h.open(ctx, paths, store, cfg)
	if err != nil {
		h.logger.Warn().Err(err).Msg("host the pipeline")
		return
	}
	if live == nil {
		return
	}
	h.live.Store(live)
	h.logger.Info().Str("state_dir", paths.StateDir).Msg("hosting the inbox pipeline and the chats")
}

// resolve reads the desktop paths and settings the way the desktop does at
// start, from this process's environment.
func (h *pipelineHost) resolve() (settings.Paths, *settings.Store, settings.Settings, error) {
	bootstrap, err := settings.LoadBootstrap()
	if err != nil {
		return settings.Paths{}, nil, settings.Settings{}, err
	}
	paths := settings.ResolvePaths(bootstrap, settings.ResolveOptions{Env: h.env, Getenv: h.env})
	store := settings.NewStore(paths.SettingsPath)
	cfg, err := store.Effective()
	if err != nil {
		return settings.Paths{}, nil, settings.Settings{}, err
	}
	paths = settings.ResolvePaths(bootstrap, settings.ResolveOptions{
		MockMode:           cfg.MockMode(),
		AgentWorkspacesDir: cfg.AgentWorkspaces.Dir,
		Env:                h.env,
		Getenv:             h.env,
	})
	return paths, store, cfg, nil
}

func samePath(a, b string) bool {
	ca, errA := filepath.Abs(a)
	cb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && filepath.Clean(ca) == filepath.Clean(cb)
}

// tryNow asks for a try without waiting for the tick, after a config reload
// that may have turned experimental.daemon on or off.
func (h *pipelineHost) tryNow() {
	if h == nil {
		return
	}
	select {
	case h.retry <- struct{}{}:
	default:
	}
}

func (h *pipelineHost) close() {
	h.tryMu.Lock()
	defer h.tryMu.Unlock()
	h.closed = true
	if live := h.live.Swap(nil); live != nil {
		live.close()
	}
}

// settleWait bounds how long a call waits for the daemon's first lock try,
// which can include a startup compaction of a large store.
const settleWait = 3 * time.Second

// settled is current once the daemon's first lock try has run, so a call
// that reaches a daemon its own dial just spawned is not refused for
// arriving first. It waits for that try, for settleWait, or for ctx.
func (h *pipelineHost) settled(ctx context.Context) *hostedPipeline {
	if h == nil {
		return nil
	}
	wait := time.NewTimer(settleWait)
	defer wait.Stop()
	select {
	case <-h.tried:
	case <-wait.C:
	case <-ctx.Done():
	}
	return h.current()
}

func (h *pipelineHost) current() *hostedPipeline {
	if h == nil {
		return nil
	}
	return h.live.Load()
}

// capabilities are what Hello lists: the pipeline and the chats while this
// daemon hosts them, nothing otherwise. A Hello while this daemon hosts
// nothing tries the lock first, so a desktop that asks before it claims finds
// the daemon holding a lock it just let go of. It waits for the first try, or
// for ctx.
func (h *pipelineHost) capabilities(ctx context.Context) []string {
	if h == nil {
		return nil
	}
	select {
	case <-h.tried:
	case <-ctx.Done():
	}
	if h.current() == nil {
		h.try(ctx)
	}
	if h.current() == nil {
		return nil
	}
	return []string{wire.CapabilityPipeline, wire.CapabilityChats}
}

// hosts serve the inbox and chat operations from what this daemon hosts, and
// refuse them as unavailable while it hosts nothing.
func (h *pipelineHost) hosts() engineops.Hosts {
	return engineops.Hosts{
		Inbox: func(ctx context.Context) (inboxapi.API, error) {
			live := h.settled(ctx)
			if live == nil {
				return nil, notHosted()
			}
			return live.inbox, nil
		},
		Chats: func(ctx context.Context) (chatapi.API, error) {
			live := h.settled(ctx)
			if live == nil {
				return nil, ops.Errorf(ops.KindUnavailable, "%s", errChatsNotHosted)
			}
			return live.chats, nil
		},
	}
}

func notHosted() error {
	return ops.Errorf(ops.KindUnavailable, "this hive daemon does not host the inbox pipeline; Hive Desktop does")
}

// reload applies a credential change or a pipeline config change that
// another process made. It is an error when this daemon hosts nothing.
func (h *pipelineHost) reload(scope string) error {
	if h == nil {
		return errNotHosted
	}
	live := h.current()
	if live == nil {
		return errNotHosted
	}
	switch scope {
	case wire.ReloadCredentials:
		live.connectors.InvalidateAll()
	case wire.ReloadPipeline:
		live.reloadConfig()
	default:
		return fmt.Errorf("unknown reload scope %q", scope)
	}
	return nil
}

var errNotHosted = errors.New("this daemon does not host the inbox pipeline")

var errChatsNotHosted = errors.New("this hive daemon does not host the chats: its config.yaml has experimental.daemon off, or Hive Desktop runs them")

// hostedPipeline is everything the daemon runs while it owns the pipeline.
// It mirrors the desktop's composition (cmd/desktop/internal/app.New) minus
// the window.
type hostedPipeline struct {
	logger zerolog.Logger
	// ctx ends when the daemon stops hosting the pipeline.
	ctx    context.Context
	cancel context.CancelFunc

	settings *settings.Store
	db       *queries.DB
	own      *pipeline.Ownership
	bus      *events.Bus

	connectors *pipeline.Connectors
	actions    *actions.ActionStore
	flows      *flow.FlowStore
	watchers   []*dirwatch.Watcher
	runner     *pipeline.Runner
	webhook    *webhook.Listener
	terminals  *tmuxcc.Manager

	inbox inboxapi.API
	chats chatapi.API
	// backend serves DaemonService.ChatCall for a desktop that shows these
	// chats.
	backend chats.Backend
	// records give the engine's Drive the chats this daemon runs.
	records chats.DriveRecords
	// invoker runs the actions the desktop client invokes.
	invoker *pipeline.Inbox
}

// open builds the pipeline over the state dir. It answers nil and no error
// when another process took the lock between the probe and the claim.
func (h *pipelineHost) open(ctx context.Context, paths settings.Paths, store *settings.Store, cfg settings.Settings) (*hostedPipeline, error) {
	logger := h.logger
	dbOptions := queries.DefaultOpenOptions()
	dbOptions.Logger = logger
	db, err := queries.Open(ctx, paths.StateDir, dbOptions)
	if err != nil {
		return nil, fmt.Errorf("open the pipeline store: %w", err)
	}
	own, err := pipeline.Claim(ctx, logger, paths.StateDir, db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if !own.Owns() {
		return nil, errors.Join(db.Close(), own.Release())
	}

	// The pipeline outlives the call that started it; close ends it.
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	p := &hostedPipeline{logger: logger, ctx: runCtx, cancel: cancel, settings: store, db: db, own: own, bus: events.New(logger)}
	p.build(runCtx, h, paths, cfg)
	if err := p.start(runCtx); err != nil {
		p.close()
		return nil, err
	}
	return p, nil
}

func (p *hostedPipeline) build(ctx context.Context, h *pipelineHost, paths settings.Paths, cfg settings.Settings) {
	logger := p.logger
	mock := cfg.MockMode()
	st := stores.New(p.db, stores.Options{Logger: logger})
	activityLog := pipeline.NewActivity(st.ActivityEvents, p.bus, logger)
	jobs := pipeline.NewJobs(st.Jobs, p.bus, logger)
	execEnv := execenv.NewResolver(execenv.Options{Logger: logger})

	var actionsWatcher, flowsWatcher *dirwatch.Watcher
	p.actions, actionsWatcher = pipeline.OpenActions(paths.ActionsPath, logger, func(count int) {
		p.bus.Publish(ctx, events.ActionsUpdated{Count: count})
		activityLog.Record(ctx, activity.ConfigReloaded("actions.yml", count))
	})
	p.flows, flowsWatcher = pipeline.OpenFlows(paths.FlowsDir, p.actions, cfg.Profiles.Order, logger, func() {
		p.runner.ReloadFlows()
		p.bus.Publish(ctx, events.FlowsUpdated{Reason: "reload"})
		go p.runSources(ctx)
	})

	p.connectors = pipeline.NewConnectors(ctx, pipeline.ConnectorsOptions{
		Creds:         pipeline.NewCredentialStore(mock, paths.CredentialsIndexPath, h.env(credentials.EnvKeyringService)),
		StateDir:      paths.StateDir,
		Mock:          mock,
		GitHubAPIBase: cfg.GitHubAPIBase(),
		PollInterval:  cfg.Polling.Interval,
		Recorder:      activityLog,
		Bus:           p.bus,
		Logger:        logger,
	})

	tmux := tmuxbin.NewResolver(cfg.Paths.Tmux)
	p.terminals = tmuxcc.NewManager(ctx, tmuxcc.ManagerOptions{
		Logger: logger,
		Binary: func() (string, error) {
			path, err := tmux.Path()
			if err == nil || !errors.Is(err, tmuxbin.ErrNotFound) {
				return path, err
			}
			return execEnv.LookPath(ctx, "tmux")
		},
		Environ: execEnv.Environ,
	})

	var scheduler *schedule.Scheduler
	workspaces, workspacesWatcher, rootProblem := chats.OpenWorkspaces(paths.AgentWorkspacesDir, logger, func(count int) {
		p.bus.Publish(ctx, events.AgentWorkspacesUpdated{Count: count})
		scheduler.Reload()
	})
	hiveBin, err := os.Executable()
	if err != nil {
		logger.Warn().Err(err).Msg("find this hive binary; chats cannot end themselves")
	}
	p.records = chats.DriveRecords{Sessions: st.AgentSessions}
	chatService := chats.New(chats.Deps{
		Store:           workspaces,
		Terminals:       p.terminals,
		Stores:          st,
		Catalogue:       chats.StdioCatalogue{Hive: hiveBin, DataDir: h.dataDir},
		Skills:          chats.PromptSkills{Env: p.promptEnv(paths)},
		ProfileCommands: func() map[string]string { return chats.ProfileCommands(h.engine.Config()) },
		RootProblem:     rootProblem,
		LookPath:        execEnv.LookPath,
		HiveBin:         func(context.Context) string { return hiveBin },
		HiveDataDir:     func() string { return h.dataDir },
		EndDelay:        settingsEndDelay{store: p.settings},
		Events:          p.bus,
		Logger:          logger,
	})
	scheduler = chatService.NewScheduler(logger, func(run schedule.Run) {
		p.bus.Publish(ctx, events.SchedulesUpdated{Workspace: run.Workspace})
		activityLog.Record(ctx, activity.ScheduleRun(run.ScheduleName, run.Workspace, string(run.Status), chats.ScheduleRunDetail(run)))
	})
	schedules := chatService.Schedules(scheduler)
	chatService.OnSchedulesChanged = func(string) { scheduler.Reload() }

	engine := h.engine
	// A config reload swaps the engine's session service, so read it per call.
	remotes := func(repo, itemURL string) string { return engine.Sessions().GeneratedRemote(repo, itemURL) }
	launcher := dispatch.NewRepositoryLauncher(func() dispatch.SessionCreator { return h.sessions }, st.ItemSessions, activityLog, logger)
	p.runner = pipeline.New(ctx, logger, pipeline.Config{
		Ownership:    p.own,
		DB:           p.db,
		Stores:       st,
		Bus:          p.bus,
		Flows:        p.flows,
		Actions:      p.actions,
		Fetchers:     p.connectors.Fetchers(),
		Env:          execEnv,
		Activity:     activityLog,
		Jobs:         jobs,
		PollInterval: cfg.Polling.Interval,
		Retention:    cfg.Retention,
		PauseIngest:  cfg.Development.Debug.PauseIngest,
		Mock:         mock != "",
	}, pipeline.Ports{
		Notifier:   busNotifier{bus: p.bus},
		Gate:       settingsGate{store: p.settings, logger: logger},
		Launcher:   launcher,
		Workspaces: chatService,
		Messages:   func() dispatch.MessageService { return engine.Messages() },
		Tasks:      func() dispatch.TaskCreator { return engine.HC() },
		Remotes:    remotes,
	})
	p.runner.Own(scheduler)
	jobs.SetCommandCanceller(p.runner.Worker().Cancel)

	// Only a saved port: an OS-allocated one would be an address no source
	// knows. The desktop saves the port it was given.
	if cfg.HTTP.Enabled && cfg.HTTP.Port > 0 && mock == "" {
		p.webhook = webhook.NewListener(st.InboxItems, st.EventLog, st.WebhookCaptures, st.InboxItems, p.runner.Sources().PushInstances, cfg.HTTP.Host, cfg.HTTP.Port, p.runner, logger)
		p.webhook.SetRecorder(activityLog)
		p.webhook.PauseIngest(p.own.Refusal)
	}

	settingsWatcher, err := dirwatch.New(filepath.Dir(paths.SettingsPath), func(path string) bool {
		return filepath.Base(path) == filepath.Base(paths.SettingsPath)
	}, p.reloadSettings, logger, dirwatch.WithComponent("settings-watcher"))
	if err != nil {
		logger.Warn().Err(err).Msg("settings.yaml hot-reload unavailable")
	}
	for _, w := range []*dirwatch.Watcher{actionsWatcher, flowsWatcher, workspacesWatcher, settingsWatcher} {
		if w != nil {
			p.watchers = append(p.watchers, w)
		}
	}

	p.invoker = pipeline.NewInbox(pipeline.InboxDeps{
		Items: st.InboxItems, Commands: st.OutputCommands, NodeRuns: st.NodeRuns, Catalog: p.actions,
		Worker: p.runner.Worker(), Remotes: remotes, Paused: p.own.Refusal,
	})
	p.inbox = inboxapi.NewLocal(inboxapi.LocalDeps{
		Inbox:      p.invoker,
		ActionRuns: pipeline.NewActionRuns(st.ActionRuns, dispatch.NewFlowActions(p.flows, p.actions)),
		ItemSessions: pipeline.NewItemSessions(pipeline.ItemSessionsDeps{
			Items: st.InboxItems, Links: st.ItemSessions, Sessions: h.sessions.ListSessions,
			Running: runningSessions(h.sessions), Logger: logger,
		}),
		Flows:       p.flows,
		Actions:     p.actions,
		ActionsPath: paths.ActionsPath,
		Sources:     p.runner,
	})
	p.chats = chatapi.NewLocal(chatService, schedules)
	p.backend = chats.LocalBackend{Service: chatService, Schedules: schedules}
}

func (p *hostedPipeline) start(ctx context.Context) error {
	for _, w := range p.watchers {
		w.Start()
	}
	if err := p.runner.Start(ctx); err != nil {
		return err
	}
	if p.webhook != nil {
		if err := p.webhook.Start(ctx); err != nil {
			p.logger.Warn().Err(err).Int("port", p.webhook.Port()).Msg("webhook listener unavailable")
		}
	}
	return nil
}

// close runs the desktop's shutdown order: stop the work that launches
// terminals, then the terminals, the listener, the engine, the database,
// and last the lock, so no write lands after another process takes over.
func (p *hostedPipeline) close() {
	p.runner.Stop()
	stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := p.terminals.Stop(stopCtx); err != nil {
		p.logger.Debug().Err(err).Msg("stop the chat terminals")
	}
	if p.webhook != nil {
		if err := p.webhook.Stop(stopCtx); err != nil {
			p.logger.Warn().Err(err).Msg("webhook listener shutdown")
		}
	}
	p.runner.Close()
	for _, w := range p.watchers {
		w.Close()
	}
	p.cancel()
	p.bus.Close()
	if err := p.db.Close(); err != nil {
		p.logger.Warn().Err(err).Msg("close the pipeline store")
	}
	if err := p.own.Release(); err != nil {
		p.logger.Warn().Err(err).Msg("release the pipeline lock")
	}
}

func (p *hostedPipeline) runSources(ctx context.Context) {
	if _, err := p.runner.RunSources(ctx); err != nil && ctx.Err() == nil {
		p.logger.Debug().Err(err).Msg("drain the sources after a flow change")
	}
}

// reloadSettings applies what settings.yaml decides at run time: the poll
// interval and the GitHub search cache. The notification policy is read on
// every delivery, so it needs nothing here.
func (p *hostedPipeline) reloadSettings() {
	cfg, err := p.settings.Effective()
	if err != nil {
		p.logger.Warn().Err(err).Msg("settings.yaml reload failed; keeping the last settings")
		return
	}
	if producer := p.runner.Producer(); producer != nil {
		producer.SetInterval(cfg.Polling.Interval)
	}
	if p.connectors.GitHub != nil {
		p.connectors.GitHub.SetSearchTTL(cfg.Polling.Interval)
	}
}

// reloadConfig rereads the flows, actions.yml and settings.yaml, for a write
// the watchers may have missed.
func (p *hostedPipeline) reloadConfig() {
	if err := p.actions.Reload(); err != nil {
		p.logger.Warn().Err(err).Msg("actions.yml reload failed")
	}
	if err := p.flows.Reload(); err != nil {
		p.logger.Warn().Err(err).Msg("flows reload failed")
	}
	p.runner.ReloadFlows()
	p.reloadSettings()
}

// promptEnv renders the shipped skills for a host with no loopback API
// server: the webhook URLs are this daemon's listener, and the MCP prompts
// say the server is off.
func (p *hostedPipeline) promptEnv(paths settings.Paths) func(context.Context) prompts.Env {
	return func(context.Context) prompts.Env {
		env := prompts.Env{
			FlowsDir:           paths.FlowsDir,
			ActionsPath:        paths.ActionsPath,
			AppletsDir:         paths.AppletsDir,
			SettingsPath:       paths.SettingsPath,
			AgentWorkspacesDir: paths.AgentWorkspacesDir,
		}
		if p.webhook != nil && p.webhook.Running() {
			env.WebhookEnabled = true
			env.WebhookBaseURL = "http://" + net.JoinHostPort(p.webhook.Host(), strconv.Itoa(p.webhook.Port())) + webhook.PathPrefix
		}
		return env
	}
}

// runningSessions reports which sessions have a live terminal, from the
// daemon's status batch.
func runningSessions(api sessionapi.API) func(context.Context, []session.Session, []string) (map[string]bool, error) {
	return func(ctx context.Context, sessions []session.Session, ids []string) (map[string]bool, error) {
		running := map[string]bool{}
		if len(ids) == 0 || !api.StatusAvailable() {
			return running, nil
		}
		wanted := make(map[string]bool, len(ids))
		for _, id := range ids {
			wanted[id] = true
		}
		subset := make([]*session.Session, 0, len(ids))
		for i := range sessions {
			if wanted[sessions[i].ID] && sessions[i].State == session.StateActive {
				subset = append(subset, &sessions[i])
			}
		}
		for id, status := range api.FetchBatch(ctx, subset, nil) {
			running[id] = status.Status != terminal.StatusMissing
		}
		return running, nil
	}
}

// busNotifier hands each notification to the Watch clients, because the
// daemon has no window. With no client watching, the notification still lands
// in Activity and nothing shows it: the accepted loss for a headless run.
type busNotifier struct{ bus *events.Bus }

func (n busNotifier) Notify(ctx context.Context, in dispatch.SystemNotification) error {
	n.bus.Publish(ctx, events.NotificationRequested{
		Title:    in.Title,
		Body:     in.Body,
		Severity: in.Severity,
		Sound:    in.Sound,
		InApp:    in.InApp,
		Data:     in.Data,
	})
	return nil
}

// watchQueue bounds what a Watch stream holds for a slow client. Past it the
// stream drops events, and the client sees the gap in seq and refetches.
const watchQueue = 256

// watch sends the relayed bus events in topics (all when empty) until ctx
// ends or the daemon stops hosting the pipeline.
func (p *hostedPipeline) watch(ctx context.Context, topics []string, send func(*daemonv1.WatchResponse) error) error {
	out, cancel := p.subscribeWatch(ctx, topics)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-p.ctx.Done():
			return errStoppedHosting
		case ev := <-out:
			if err := send(ev); err != nil {
				return err
			}
		}
	}
}

// subscribeWatch queues the stream's events. It never blocks the bus: past
// watchQueue an event is dropped, and its seq is still spent.
func (p *hostedPipeline) subscribeWatch(ctx context.Context, topics []string) (<-chan *daemonv1.WatchResponse, func()) {
	out := make(chan *daemonv1.WatchResponse, watchQueue)
	// Each event type is its own subscription goroutine. One lock over the
	// count and the send keeps the queue in seq order, so a gap the client
	// sees is a drop and not two goroutines racing.
	var (
		mu  sync.Mutex
		seq int64
	)
	cancel := events.SubscribeRelayed(ctx, p.bus, "daemon.watch", topics, func(_ context.Context, e events.Event) {
		payload, err := json.Marshal(e)
		if err != nil {
			p.logger.Warn().Err(err).Str("topic", events.Name(e)).Msg("encode a watch event")
			return
		}
		mu.Lock()
		defer mu.Unlock()
		seq++
		select {
		case out <- &daemonv1.WatchResponse{Topic: events.Name(e), Seq: seq, Payload: payload}:
		default:
			p.logger.Debug().Str("topic", events.Name(e)).Msg("watch client is slow; dropped an event")
		}
	})
	return out, cancel
}

var errStoppedHosting = errors.New("the daemon stopped hosting the inbox pipeline")

// settingsGate is the desktop's notification policy without a window: the
// kill switch and the sound from settings.yaml, read on every delivery, and
// in-app only when the user chose in-app delivery.
type settingsGate struct {
	store  *settings.Store
	logger zerolog.Logger
}

func (g settingsGate) NotificationPolicy() dispatch.NotificationPolicy {
	cfg, err := g.store.Effective()
	if err != nil {
		g.logger.Warn().Err(err).Msg("notification settings unreadable; suppressing flow notifications")
		return dispatch.NotificationPolicy{}
	}
	return dispatch.NotificationPolicy{
		Allowed: cfg.Notifications.Enabled,
		Sound:   cfg.Notifications.Sound,
		InApp:   cfg.Notifications.Delivery == settings.DeliveryApp,
	}
}

type settingsEndDelay struct{ store *settings.Store }

func (d settingsEndDelay) SessionEndDelay(context.Context) time.Duration {
	cfg, err := d.store.Effective()
	if err != nil {
		return 0
	}
	return cfg.AgentWorkspaces.SessionEndDelay
}

// hostedChatRecords answer the engine's Drive for a chat caller from the
// chats this daemon hosts. host is set once, before the socket serves.
type hostedChatRecords struct{ host *pipelineHost }

func (r *hostedChatRecords) Chat(ctx context.Context, id string) (drivesvc.Chat, error) {
	live := r.host.current()
	if live == nil {
		return drivesvc.Chat{}, ops.Errorf(ops.KindUnavailable, "%q is a chat, and this hive daemon does not host the chats; Hive Desktop does", id)
	}
	return live.records.Chat(ctx, id)
}
