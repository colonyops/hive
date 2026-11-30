package app

import (
	"context"
	"errors"
	"os"
	osexec "os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"golang.org/x/sync/errgroup"

	"github.com/colonyops/hive/internal/domain/terminal"
	"github.com/colonyops/hive/internal/domain/terminal/assess"
	terminalstatus "github.com/colonyops/hive/internal/domain/terminal/status"
	"github.com/colonyops/hive/internal/hive/chats"
	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/chats/mcpcatalog"
	"github.com/colonyops/hive/internal/hive/pipeline/dispatch"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/platform/execenv"
	tmuxcc "github.com/colonyops/hive/internal/platform/tmux/control"
	"github.com/colonyops/hive/pkg/logutils"
	"github.com/colonyops/hive/pkg/osopen"
)

// AgentWorkspacesService is the desktop's side of the chat backend. It does
// the work that needs this machine's window: attaching a pane, resizing it,
// reading chats' screens for the sidebar, the editor and the file manager.
// Everything else is chats.Service's, and this service hands it over.
type AgentWorkspacesService struct {
	chats     *chats.Service
	terminals *tmuxcc.Manager
	host      chatHost
	// execEnv resolves the PATH and environment the editor launch runs with
	// (ADR subprocess-environment).
	execEnv       *execenv.Resolver
	editorCommand EditorCommandReader
	logger        zerolog.Logger
}

// EditorCommandReader reads the configured editor on each call, so settings
// changes take effect without a restart. Empty means no configured editor.
type EditorCommandReader interface {
	Editor(ctx context.Context) (string, error)
}

// MCPBaseReader reads this run's loopback base URL. Empty means the server is
// down. Read per call, because the port is unknown when the service is built.
type MCPBaseReader interface {
	MCPBaseURL(ctx context.Context) string
}

type NopMCPBaseReader struct{}

func (NopMCPBaseReader) MCPBaseURL(context.Context) string { return "" }

type AgentWorkspacesDeps struct {
	Store     *agentws.Store
	Terminals *tmuxcc.Manager
	// Stores supplies the session and schedule stores and the transaction a
	// workspace delete spans them with.
	Stores          *stores.Stores
	Skills          *SkillsService
	ProfileCommands func() map[string]string
	RootProblem     string
	ExecEnv         *execenv.Resolver
	// EditorCommand nil means NopEditorCommandReader.
	EditorCommand EditorCommandReader
	// MCPBase nil means NopMCPBaseReader.
	MCPBase MCPBaseReader
	// HiveCLI nil means the hive MCP entries stay on HTTP, and a scheduled
	// chat is not told to end itself with `hive chat end`.
	HiveCLI     HiveCLI
	HiveDataDir func() string
	// EndDelay nil means the shipped delay.
	EndDelay chats.SessionEndDelayReader
	// EarlyExitWindow zero means the shipped window.
	EarlyExitWindow time.Duration
	Events          *events.Bus
	Logger          zerolog.Logger
}

func newAgentWorkspacesService(d AgentWorkspacesDeps) *AgentWorkspacesService {
	if d.EditorCommand == nil {
		d.EditorCommand = NopEditorCommandReader{}
	}
	if d.MCPBase == nil {
		d.MCPBase = NopMCPBaseReader{}
	}
	host := chatHost{mcpBase: d.MCPBase, hiveCLI: d.HiveCLI, hiveDataDir: d.HiveDataDir}
	var lookPath func(context.Context, string) (string, error)
	if d.ExecEnv != nil {
		lookPath = d.ExecEnv.LookPath
	}
	deps := chats.Deps{
		Store:           d.Store,
		Stores:          d.Stores,
		Catalogue:       host,
		ProfileCommands: d.ProfileCommands,
		RootProblem:     d.RootProblem,
		LookPath:        lookPath,
		HiveBin:         host.hiveBin,
		HiveDataDir:     d.HiveDataDir,
		EndDelay:        d.EndDelay,
		EarlyExitWindow: d.EarlyExitWindow,
		Events:          d.Events,
		Logger:          d.Logger,
	}
	// A nil *tmuxcc.Manager or *SkillsService in an interface would not
	// compare nil, so each is set only when present.
	if d.Terminals != nil {
		deps.Terminals = d.Terminals
	}
	if d.Skills != nil {
		deps.Skills = d.Skills
	}
	return &AgentWorkspacesService{
		chats:         chats.New(deps),
		terminals:     d.Terminals,
		host:          host,
		execEnv:       d.ExecEnv,
		editorCommand: d.EditorCommand,
		logger:        logutils.Component(d.Logger, "agent-workspaces"),
	}
}

// Chats is the chat backend this service hands its non-window work to.
func (s *AgentWorkspacesService) Chats() *chats.Service { return s.chats }

// fromRefusal gives an internal service's refusal the app's error type with
// the same kind, message and cause, so its text, wire kind and HTTP status do
// not change. A refusal wrapped in more context keeps that context as the
// cause.
func fromRefusal(err error) error {
	e, ok := errors.AsType[*refusal.Error](err)
	switch {
	case !ok:
		return err
	case error(e) == err: //nolint:errorlint // identity, not equality: is the refusal the outermost one
		return &Error{Kind: Kind(e.Kind), Msg: e.Msg, Err: e.Err}
	default:
		return &Error{Kind: Kind(e.Kind), Msg: e.Msg, Err: err}
	}
}

func fromRefusal1[T any](v T, err error) (T, error) { return v, fromRefusal(err) }

// chatHost is what the chat backend needs from this run: the loopback base
// the app-hosted MCP entries hang off, and the hive CLI that serves the
// entries over stdio when it can and that a chat ends itself with.
type chatHost struct {
	mcpBase     MCPBaseReader
	hiveCLI     HiveCLI
	hiveDataDir func() string
}

// Resolve substitutes this run's address into each app-hosted entry, which
// mcpcatalog ships without one because the loopback port is allocated at
// startup (Descriptor.RuntimeURL). An entry that cannot be resolved reports
// why rather than rendering an address nothing answers.
func (h chatHost) Resolve(ctx context.Context, entries []agentws.CatalogueEntry) []agentws.CatalogueEntry {
	base := h.mcpBase.MCPBaseURL(ctx)
	stdio := h.stdioServe(ctx)
	for i, entry := range entries {
		descriptor, ok := mcpcatalog.Lookup(entry.ID)
		// Shipped is false for a user entry shadowing this id, and the user's
		// own URL is then what they asked for.
		if !ok || !entry.Shipped || !descriptor.RuntimeURL {
			continue
		}
		if base == "" {
			entries[i].Problem = "the local HTTP server is not running; set http.enabled in settings.yaml"
			continue
		}
		if stdio != nil {
			entries[i].Server = stdio.server(serveToolsets(descriptor.RuntimePath))
			continue
		}
		if descriptor.StdioOnly {
			entries[i].Problem = "needs the hive CLI at this app's version on PATH, or set daemon.hive_path: this server requires a token that only hive mcp serve reads"
			continue
		}
		entries[i].Server.URL = base + descriptor.RuntimePath
	}
	return entries
}

// hiveBin is the hive a chat runs `hive chat end` with. That command reaches
// this app on its loopback server, so with the server off there is none.
func (h chatHost) hiveBin(ctx context.Context) string {
	if h.hiveCLI == nil || h.mcpBase.MCPBaseURL(ctx) == "" {
		return ""
	}
	path, ok := h.hiveCLI.Usable(ctx)
	if !ok {
		return ""
	}
	return path
}

// stdioServe is non-nil when the hive entries can run as `hive mcp serve`.
func (h chatHost) stdioServe(ctx context.Context) *stdioServe {
	if h.hiveCLI == nil || h.hiveDataDir == nil {
		return nil
	}
	path, ok := h.hiveCLI.Usable(ctx)
	if !ok {
		return nil
	}
	return &stdioServe{hive: path, dataDir: h.hiveDataDir()}
}

// AddDriveMCP installs Hive Drive in the selected agent's user configuration.
func (s *AgentWorkspacesService) AddDriveMCP(ctx context.Context, agent, url string) error {
	command, args, err := driveMCPCommand(agent, url, s.host.stdioServe(ctx))
	if err != nil {
		return err
	}
	var path string
	if s.execEnv == nil {
		path, err = osexec.LookPath(command)
	} else {
		path, err = s.execEnv.LookPath(ctx, command)
	}
	if err != nil {
		return Wrap(err, KindUnavailable, "could not find %s on the login-shell PATH", command)
	}
	cmd := osexec.CommandContext(ctx, path, args...)
	if s.execEnv != nil {
		cmd.Env = s.execEnv.Environ(ctx)
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			return Wrap(err, KindInternal, "adding Hive Drive to %s", agent)
		}
		return Wrap(err, KindInternal, "adding Hive Drive to %s: %s", agent, message)
	}
	return nil
}

// Available reports tmux availability, the same axis terminal mode reports
// (TerminalsService.Available), since a chat is a tmux session.
func (s *AgentWorkspacesService) Available(ctx context.Context) error {
	return terminalError(s.terminals.Available(ctx),
		"agent workspaces need tmux 3.2 or newer. Hive searches PATH and the usual install prefixes; set paths.tmux in settings.yaml if yours is elsewhere.")
}

func (s *AgentWorkspacesService) RootProblem(ctx context.Context) string {
	return s.chats.RootProblem(ctx)
}

func (s *AgentWorkspacesService) List(ctx context.Context) ([]chats.WorkspaceView, error) {
	return fromRefusal1(s.chats.List(ctx))
}

func (s *AgentWorkspacesService) SessionLaunchWorkspaces(ctx context.Context) []dispatch.SessionLaunchWorkspace {
	return s.chats.SessionLaunchWorkspaces(ctx)
}

func (s *AgentWorkspacesService) Open(ctx context.Context, dir string) (chats.OpenResult, error) {
	return fromRefusal1(s.chats.Open(ctx, dir))
}

func (s *AgentWorkspacesService) Sessions(ctx context.Context, dir string) ([]chats.SessionView, error) {
	return fromRefusal1(s.chats.Sessions(ctx, dir))
}

func (s *AgentWorkspacesService) AllSessions(ctx context.Context) ([]chats.SessionView, error) {
	return fromRefusal1(s.chats.AllSessions(ctx))
}

func (s *AgentWorkspacesService) ListChats(ctx context.Context, workspace string) ([]chats.SessionView, error) {
	return fromRefusal1(s.chats.ListChats(ctx, workspace))
}

func (s *AgentWorkspacesService) CreateChat(ctx context.Context, req chats.CreateChat) (chats.SessionView, error) {
	return fromRefusal1(s.chats.CreateChat(ctx, req))
}

func (s *AgentWorkspacesService) PinChat(ctx context.Context, id string, pinned bool) (chats.SessionView, error) {
	return fromRefusal1(s.chats.PinChat(ctx, id, pinned))
}

func (s *AgentWorkspacesService) ImportPins(ctx context.Context, ids []string) error {
	return fromRefusal(s.chats.ImportPins(ctx, ids))
}

func (s *AgentWorkspacesService) LaunchWorkspaceSession(ctx context.Context, req dispatch.LaunchWorkspaceSessionRequest) (dispatch.SessionExecutionOutcome, error) {
	return fromRefusal1(s.chats.LaunchWorkspaceSession(ctx, req))
}

// StartSession is one new chat's launch from a window. Cols and Rows are the
// pane's size, which the attach votes for.
type StartSession struct {
	Workspace string
	Name      string
	Cols      int
	Rows      int
	// Prompt empty produces exactly the interactive launch line.
	Prompt string
	// Detached skips the attach, so the chat has no TerminalID or WindowID.
	Detached   bool
	ScheduleID string
}

func (s *AgentWorkspacesService) StartSession(ctx context.Context, req StartSession) (chats.SessionView, error) {
	view, err := s.chats.StartSession(ctx, chats.StartSession{
		Workspace: req.Workspace, Name: req.Name, Prompt: req.Prompt,
		Detached: req.Detached, ScheduleID: req.ScheduleID,
	})
	if err != nil || req.Detached || view.ExitedEarly {
		return view, fromRefusal(err)
	}
	return s.attachLaunched(ctx, view, req.Cols, req.Rows)
}

func (s *AgentWorkspacesService) StartFirstRunChat(ctx context.Context) (chats.SessionView, error) {
	return fromRefusal1(s.chats.StartFirstRunChat(ctx, DefaultProfileName))
}

func (s *AgentWorkspacesService) SessionLive(ctx context.Context, id string) (bool, error) {
	return fromRefusal1(s.chats.SessionLive(ctx, id))
}

// ResumeSession attaches to a chat that is still running, or to the one the
// backend relaunched for it.
func (s *AgentWorkspacesService) ResumeSession(ctx context.Context, id string, cols, rows int) (chats.SessionView, error) {
	view, err := s.chats.ResumeSession(ctx, id)
	if err != nil || view.ExitedEarly {
		return view, fromRefusal(err)
	}
	return s.attachLaunched(ctx, view, cols, rows)
}

// attachLaunched attaches a pane to a running chat. On a loaded machine a
// just-launched command can outlive the early-exit window and still end
// before the control client attaches, so a failed attach to a session that is
// gone reports an early exit.
func (s *AgentWorkspacesService) attachLaunched(ctx context.Context, view chats.SessionView, cols, rows int) (chats.SessionView, error) {
	window, err := s.attach(ctx, view.Slug, cols, rows)
	if err != nil {
		if alive, aliveErr := s.terminals.HasSession(ctx, view.Slug); aliveErr == nil && !alive {
			return chats.ExitedEarly(view), nil
		}
		return chats.SessionView{}, err
	}
	return withWindow(view, window), nil
}

func withWindow(view chats.SessionView, window tmuxcc.Window) chats.SessionView {
	view.TerminalID = view.Slug
	view.WindowID = window.ID
	view.PaneID = window.ActivePane
	view.Cols, view.Rows = window.Width, window.Height
	return view
}

// attach returns the window a pane opens on, so the caller can render it
// without a second round trip.
func (s *AgentWorkspacesService) attach(ctx context.Context, name string, cols, rows int) (tmuxcc.Window, error) {
	windows, err := s.terminals.Attach(ctx, name, cols, rows)
	if err != nil {
		return tmuxcc.Window{}, terminalError(err, "attaching to session %q", name)
	}
	return firstActiveWindow(windows), nil
}

func firstActiveWindow(windows []tmuxcc.Window) tmuxcc.Window {
	for _, w := range windows {
		if w.Active {
			return w
		}
	}
	if len(windows) > 0 {
		return windows[0]
	}
	return tmuxcc.Window{}
}

func (s *AgentWorkspacesService) CloseSession(ctx context.Context, id string) (bool, error) {
	return fromRefusal1(s.chats.CloseSession(ctx, id))
}

func (s *AgentWorkspacesService) RenameSession(ctx context.Context, id, name string) error {
	_, err := s.chats.RenameSession(ctx, id, name)
	return fromRefusal(err)
}

func (s *AgentWorkspacesService) DeleteSession(ctx context.Context, id string) error {
	return fromRefusal(s.chats.DeleteSession(ctx, id))
}

func (s *AgentWorkspacesService) DeleteWorkspace(ctx context.Context, dir string) error {
	return fromRefusal(s.chats.DeleteWorkspace(ctx, dir))
}

func (s *AgentWorkspacesService) Presets(ctx context.Context) []agentws.Preset {
	return s.chats.Presets(ctx)
}

func (s *AgentWorkspacesService) CreateWorkspace(ctx context.Context, req chats.WorkspaceEdit) (chats.WorkspaceView, error) {
	return fromRefusal1(s.chats.CreateWorkspace(ctx, req))
}

func (s *AgentWorkspacesService) UpdateWorkspace(ctx context.Context, req chats.WorkspaceEdit) (chats.WorkspaceView, error) {
	return fromRefusal1(s.chats.UpdateWorkspace(ctx, req))
}

func (s *AgentWorkspacesService) PutSchedule(ctx context.Context, dir string, patch chats.SchedulePatch) (chats.ScheduleView, error) {
	return fromRefusal1(s.chats.PutSchedule(ctx, dir, patch))
}

func (s *AgentWorkspacesService) RemoveSchedule(ctx context.Context, dir, id string) error {
	return fromRefusal(s.chats.RemoveSchedule(ctx, dir, id))
}

func (s *AgentWorkspacesService) MCPCatalogue(ctx context.Context) []chats.MCPCatalogueItem {
	return s.chats.MCPCatalogue(ctx)
}

func (s *AgentWorkspacesService) SkillPackages(ctx context.Context) ([]chats.SkillPackageItem, []chats.SkillNameItem, string) {
	return s.chats.SkillPackages(ctx)
}

func (s *AgentWorkspacesService) ImportMCPServers(ctx context.Context, raw string) ([]string, error) {
	return fromRefusal1(s.chats.ImportMCPServers(ctx, raw))
}

func (s *AgentWorkspacesService) RemoveMCPServer(ctx context.Context, id string) error {
	return fromRefusal(s.chats.RemoveMCPServer(ctx, id))
}

// RevealSkillPackages opens skills.yml in the OS default handler, seeding it
// first when missing.
func (s *AgentWorkspacesService) RevealSkillPackages(context.Context) error {
	root := s.chats.Store().Root()
	if err := agentws.SeedDefaultsIfMissing(root); err != nil {
		return Wrap(err, KindInternal, "seeding skills.yml")
	}
	path := agentws.SkillLibraryPath(root)
	return Wrap(osopen.Open(path), KindInternal, "opening %s", path)
}

// RevealSharedSkills opens the shared skills directory in the OS file
// manager. The directory is created if missing: a user who deleted it must
// still be able to open it and drop a skill back in.
func (s *AgentWorkspacesService) RevealSharedSkills(context.Context) error {
	dir := agentws.SharedSkillsDir(s.chats.Store().Root())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Wrap(err, KindInternal, "creating %s", dir)
	}
	return Wrap(osopen.Open(dir), KindInternal, "opening %s", dir)
}

// Editor reports the configured editor and its display title, both empty
// when none is configured or the settings read fails.
func (s *AgentWorkspacesService) Editor(ctx context.Context) (command, title string) {
	command, err := s.editorCommand.Editor(ctx)
	if err != nil || command == "" {
		return "", ""
	}
	return command, editorTitle(command)
}

func (s *AgentWorkspacesService) OpenWorkspaceInEditor(ctx context.Context, dir string) error {
	workspaceDir, err := s.chats.WorkspaceDir(dir)
	if err != nil {
		return fromRefusal(err)
	}
	command, _ := s.Editor(ctx)
	return launchEditor(ctx, s.execEnv, command, workspaceDir)
}

func (s *AgentWorkspacesService) RevealWorkspace(_ context.Context, dir string) error {
	workspaceDir, err := s.chats.WorkspaceDir(dir)
	if err != nil {
		return fromRefusal(err)
	}
	return Wrap(osopen.Open(workspaceDir), KindInternal, "opening %s", workspaceDir)
}

// ResizeSession resizes the attached pane of a live chat.
func (s *AgentWorkspacesService) ResizeSession(ctx context.Context, id string, cols, rows int) error {
	rec, err := s.chats.Get(ctx, id)
	if err != nil {
		return fromRefusal(err)
	}
	client, ok := s.terminals.Client(chats.SessionName(rec))
	if !ok {
		return Errorf(KindNotFound, "session %q has no attached terminal", rec.Name)
	}
	return terminalError(client.Resize(ctx, cols, rows), "resizing session %q", rec.Name)
}

// SessionActivityItem is one live chat's detected activity, keyed by chat id.
type SessionActivityItem struct {
	ID string `json:"id"`
	// Status is one of terminal.Status's simplified values: ready, active, or
	// approval.
	Status string `json:"status"`
}

// SessionActivity captures each live chat's pane and classifies it with
// Hive's assessment engine. An empty dir spans every workspace. A chat with
// no live tmux session is omitted; its row's TerminalID already says so.
func (s *AgentWorkspacesService) SessionActivity(ctx context.Context, dir string) ([]SessionActivityItem, error) {
	records, err := s.chats.Records(ctx, dir)
	if err != nil {
		return nil, fromRefusal(err)
	}
	items := make([]SessionActivityItem, 0, len(records))
	for _, rec := range records {
		screen, err := s.terminals.CapturePane(ctx, chats.SessionName(rec))
		if err != nil {
			// Not running, or a transient tmux error; the row's TerminalID
			// already reports liveness.
			s.logger.Debug().Err(err).Str("chat_id", rec.ID).Msg("capturing a chat's pane for its activity")
			continue
		}
		items = append(items, SessionActivityItem{ID: rec.ID, Status: string(classifyAgentScreen(rec.Agent, screen))})
	}
	return items, nil
}

// RunningChat is one live chat with the pane a reviewer's comments are typed
// into and its detected status.
type RunningChat struct {
	ID        string
	Workspace string
	Name      string
	// Pane is the first pane of the chat's first window, where the agent runs.
	Pane   string
	Status terminal.Status
}

// RunningChats lists every chat with a live tmux session, in record order.
// A chat whose pane cannot be read is left out.
func (s *AgentWorkspacesService) RunningChats(ctx context.Context) ([]RunningChat, error) {
	records, err := s.chats.Records(ctx, "")
	if err != nil {
		return nil, fromRefusal(err)
	}
	names := make([]string, 0, len(records))
	for _, rec := range records {
		names = append(names, chats.SessionName(rec))
	}
	live, err := s.terminals.ListIndexedWindows(ctx, names)
	if err != nil {
		return nil, Wrap(err, KindInternal, "listing running chats")
	}

	var (
		mu      sync.Mutex
		running []RunningChat
		group   errgroup.Group
	)
	group.SetLimit(chats.MaxLiveChats)
	for _, rec := range records {
		name := chats.SessionName(rec)
		if len(live[name]) == 0 {
			continue
		}
		group.Go(func() error {
			pane, err := s.terminals.FirstPane(ctx, name)
			if err != nil {
				s.logger.Debug().Err(err).Str("chat_id", rec.ID).Msg("finding a running chat's pane")
				return nil
			}
			screen, err := s.terminals.CapturePaneID(ctx, pane)
			if err != nil {
				s.logger.Debug().Err(err).Str("chat_id", rec.ID).Msg("capturing a running chat's pane")
				return nil
			}
			chat := RunningChat{
				ID: rec.ID, Workspace: rec.Workspace, Name: rec.Name,
				Pane: pane, Status: classifyAgentScreen(rec.Agent, screen),
			}
			mu.Lock()
			running = append(running, chat)
			mu.Unlock()
			return nil
		})
	}
	_ = group.Wait()
	order := make(map[string]int, len(records))
	for i, rec := range records {
		order[rec.ID] = i
	}
	slices.SortFunc(running, func(a, b RunningChat) int { return order[a.ID] - order[b.ID] })
	return running, nil
}

func classifyAgentScreen(agent, screen string) terminal.Status {
	assessment := assess.NewEngine().Assess(assess.Snapshot{Content: screen, Tool: strings.ToLower(agent)})
	return terminalstatus.MapState(assessment.State).Simplified()
}
