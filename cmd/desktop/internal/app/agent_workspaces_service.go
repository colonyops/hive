package app

import (
	"context"
	"errors"
	"maps"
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
	"github.com/colonyops/hive/internal/hive/servers"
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
	hosts     *chatHosts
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
	// Servers nil means no server's chats are reachable.
	Servers         func() *servers.Fleet
	ServerTerminals terminalServers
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
	service := chats.New(deps)
	hosts := &chatHosts{local: chats.LocalBackend{Service: service}, fleet: d.Servers}
	if d.ServerTerminals != nil {
		hosts.terminals = d.ServerTerminals
	}
	return &AgentWorkspacesService{
		chats:         service,
		hosts:         hosts,
		terminals:     d.Terminals,
		host:          host,
		execEnv:       d.ExecEnv,
		editorCommand: d.EditorCommand,
		logger:        logutils.Component(d.Logger, "agent-workspaces"),
	}
}

// Chats is the chat backend this service hands its non-window work to.
func (s *AgentWorkspacesService) Chats() *chats.Service { return s.chats }

// useSchedules completes this machine's Backend. The schedules are built
// after this service, because the scheduler launches chats through it.
func (s *AgentWorkspacesService) useSchedules(schedules *chats.Schedules) {
	s.hosts.local.Schedules = schedules
}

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

// RootProblem is the workspace root's problem on a host, "" for this machine.
func (s *AgentWorkspacesService) RootProblem(ctx context.Context, server string) string {
	backend, err := s.hosts.backend(server)
	if err != nil {
		return err.Error()
	}
	return backend.RootProblem(ctx)
}

// List is this machine's workspaces. ServerChats lists a server's.
func (s *AgentWorkspacesService) List(ctx context.Context) ([]chats.WorkspaceView, error) {
	return fromRefusal1(s.chats.List(ctx))
}

func (s *AgentWorkspacesService) SessionLaunchWorkspaces(ctx context.Context) []dispatch.SessionLaunchWorkspace {
	return s.chats.SessionLaunchWorkspaces(ctx)
}

func (s *AgentWorkspacesService) Open(ctx context.Context, dir string) (chats.OpenResult, error) {
	r, err := s.hosts.route(dir)
	if err != nil {
		return chats.OpenResult{}, err
	}
	result, err := r.backend.Open(ctx, r.id)
	if err != nil {
		return chats.OpenResult{}, r.fail(err)
	}
	result.Workspace = qualifyWorkspace(r.server, result.Workspace)
	result.Sessions = qualifySessions(r.server, result.Sessions)
	return result, nil
}

func (s *AgentWorkspacesService) Sessions(ctx context.Context, dir string) ([]chats.SessionView, error) {
	r, err := s.hosts.route(dir)
	if err != nil {
		return nil, err
	}
	views, err := r.backend.Sessions(ctx, r.id)
	return qualifySessions(r.server, views), r.fail(err)
}

// AllSessions is this machine's chats. ServerChats lists a server's.
func (s *AgentWorkspacesService) AllSessions(ctx context.Context) ([]chats.SessionView, error) {
	return fromRefusal1(s.chats.AllSessions(ctx))
}

// ListChats lists one workspace's chats, or this machine's for an empty
// workspace.
func (s *AgentWorkspacesService) ListChats(ctx context.Context, workspace string) ([]chats.SessionView, error) {
	r, err := s.hosts.route(workspace)
	if err != nil {
		return nil, err
	}
	views, err := r.backend.ListChats(ctx, r.id)
	return qualifySessions(r.server, views), r.fail(err)
}

func (s *AgentWorkspacesService) CreateChat(ctx context.Context, req chats.CreateChat) (chats.SessionView, error) {
	r, err := s.hosts.route(req.Workspace)
	if err != nil {
		return chats.SessionView{}, err
	}
	req.Workspace = r.id
	view, err := r.backend.CreateChat(ctx, req)
	return qualifySession(r.server, view), r.fail(err)
}

func (s *AgentWorkspacesService) PinChat(ctx context.Context, id string, pinned bool) (chats.SessionView, error) {
	r, err := s.hosts.route(id)
	if err != nil {
		return chats.SessionView{}, err
	}
	view, err := r.backend.PinChat(ctx, r.id, pinned)
	return qualifySession(r.server, view), r.fail(err)
}

// ImportPins takes the pins an older build kept in browser storage, which
// were all this machine's.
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
	r, err := s.hosts.route(req.Workspace)
	if err != nil {
		return chats.SessionView{}, err
	}
	view, err := r.backend.StartSession(ctx, chats.StartSession{
		Workspace: r.id, Name: req.Name, Prompt: req.Prompt,
		Detached: req.Detached, ScheduleID: req.ScheduleID,
	})
	if err != nil {
		return chats.SessionView{}, r.fail(err)
	}
	if !req.Detached && !view.ExitedEarly {
		view, err = s.attachLaunched(ctx, r.server, view, req.Cols, req.Rows)
	}
	return qualifySession(r.server, view), err
}

func (s *AgentWorkspacesService) StartFirstRunChat(ctx context.Context) (chats.SessionView, error) {
	return fromRefusal1(s.chats.StartFirstRunChat(ctx, DefaultProfileName))
}

func (s *AgentWorkspacesService) SessionLive(ctx context.Context, id string) (bool, error) {
	r, err := s.hosts.route(id)
	if err != nil {
		return false, err
	}
	v, err := r.backend.SessionLive(ctx, r.id)
	return v, hostError(r.server, err)
}

// ResumeSession attaches to a chat that is still running, or to the one the
// backend relaunched for it.
func (s *AgentWorkspacesService) ResumeSession(ctx context.Context, id string, cols, rows int) (chats.SessionView, error) {
	r, err := s.hosts.route(id)
	if err != nil {
		return chats.SessionView{}, err
	}
	view, err := r.backend.ResumeSession(ctx, r.id)
	if err != nil {
		return chats.SessionView{}, r.fail(err)
	}
	if !view.ExitedEarly {
		view, err = s.attachLaunched(ctx, r.server, view, cols, rows)
	}
	return qualifySession(r.server, view), err
}

// attachLaunched attaches a pane to a running chat on its host's tmux. view
// is the host's own, with a bare slug. On a loaded machine a just-launched
// command can outlive the early-exit window and still end before the control
// client attaches, so a failed attach to a session that is gone reports an
// early exit.
func (s *AgentWorkspacesService) attachLaunched(ctx context.Context, server string, view chats.SessionView, cols, rows int) (chats.SessionView, error) {
	manager, err := s.hosts.manager(ctx, s.terminals, server)
	if err != nil {
		return chats.SessionView{}, err
	}
	windows, err := manager.Attach(ctx, view.Slug, cols, rows)
	if err != nil {
		if alive, aliveErr := manager.HasSession(ctx, view.Slug); aliveErr == nil && !alive {
			return chats.ExitedEarly(view), nil
		}
		return chats.SessionView{}, terminalError(err, "attaching to session %q", qualify(server, view.Slug))
	}
	return withWindow(view, firstActiveWindow(windows)), nil
}

func withWindow(view chats.SessionView, window tmuxcc.Window) chats.SessionView {
	view.TerminalID = view.Slug
	view.WindowID = window.ID
	view.PaneID = window.ActivePane
	view.Cols, view.Rows = window.Width, window.Height
	return view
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
	r, err := s.hosts.route(id)
	if err != nil {
		return false, err
	}
	v, err := r.backend.CloseSession(ctx, r.id)
	return v, hostError(r.server, err)
}

func (s *AgentWorkspacesService) RenameSession(ctx context.Context, id, name string) error {
	r, err := s.hosts.route(id)
	if err != nil {
		return err
	}
	_, err = r.backend.RenameSession(ctx, r.id, name)
	return r.fail(err)
}

func (s *AgentWorkspacesService) DeleteSession(ctx context.Context, id string) error {
	r, err := s.hosts.route(id)
	if err != nil {
		return err
	}
	return r.fail(r.backend.DeleteSession(ctx, r.id))
}

func (s *AgentWorkspacesService) DeleteWorkspace(ctx context.Context, dir string) error {
	r, err := s.hosts.route(dir)
	if err != nil {
		return err
	}
	return r.fail(r.backend.DeleteWorkspace(ctx, r.id))
}

// Presets are the workspace presets of a host, "" for this machine. A server
// that cannot be reached has none.
func (s *AgentWorkspacesService) Presets(ctx context.Context, server string) []agentws.Preset {
	backend, err := s.hosts.backend(server)
	if err != nil {
		s.logger.Debug().Err(err).Str("server", server).Msg("reading a server's workspace presets")
		return []agentws.Preset{}
	}
	return backend.Presets(ctx)
}

// CreateWorkspace creates req.Dir on its host: "<server>:<dir>" makes it on
// that server.
func (s *AgentWorkspacesService) CreateWorkspace(ctx context.Context, req chats.WorkspaceEdit) (chats.WorkspaceView, error) {
	r, err := s.hosts.route(req.Dir)
	if err != nil {
		return chats.WorkspaceView{}, err
	}
	req.Dir = r.id
	view, err := r.backend.CreateWorkspace(ctx, req)
	return qualifyWorkspace(r.server, view), r.fail(err)
}

func (s *AgentWorkspacesService) UpdateWorkspace(ctx context.Context, req chats.WorkspaceEdit) (chats.WorkspaceView, error) {
	r, err := s.hosts.route(req.Dir)
	if err != nil {
		return chats.WorkspaceView{}, err
	}
	req.Dir = r.id
	view, err := r.backend.UpdateWorkspace(ctx, req)
	return qualifyWorkspace(r.server, view), r.fail(err)
}

func (s *AgentWorkspacesService) PutSchedule(ctx context.Context, dir string, patch chats.SchedulePatch) (chats.ScheduleView, error) {
	r, err := s.hosts.route(dir)
	if err != nil {
		return chats.ScheduleView{}, err
	}
	view, err := r.backend.PutSchedule(ctx, r.id, patch)
	return qualifySchedule(r.server, view), r.fail(err)
}

func (s *AgentWorkspacesService) RemoveSchedule(ctx context.Context, dir, id string) error {
	r, err := s.hosts.route(dir)
	if err != nil {
		return err
	}
	return r.fail(r.backend.RemoveSchedule(ctx, r.id, id))
}

// MCPCatalogue is the MCP catalogue of a host, "" for this machine. A server
// that cannot be reached has an empty one.
func (s *AgentWorkspacesService) MCPCatalogue(ctx context.Context, server string) []chats.MCPCatalogueItem {
	backend, err := s.hosts.backend(server)
	if err != nil {
		s.logger.Debug().Err(err).Str("server", server).Msg("reading a server's MCP catalogue")
		return []chats.MCPCatalogueItem{}
	}
	return backend.MCPCatalogue(ctx)
}

// SkillPackages is the skill library of a host, "" for this machine. A
// failure is the library's problem text.
func (s *AgentWorkspacesService) SkillPackages(ctx context.Context, server string) chats.SkillLibrary {
	backend, err := s.hosts.backend(server)
	if err != nil {
		return chats.SkillLibrary{Problem: err.Error()}
	}
	return backend.SkillLibrary(ctx)
}

func (s *AgentWorkspacesService) ImportMCPServers(ctx context.Context, server, raw string) ([]string, error) {
	backend, err := s.hosts.backend(server)
	if err != nil {
		return nil, err
	}
	v, err := backend.ImportMCPServers(ctx, raw)
	return v, hostError(server, err)
}

func (s *AgentWorkspacesService) RemoveMCPServer(ctx context.Context, server, id string) error {
	backend, err := s.hosts.backend(server)
	if err != nil {
		return err
	}
	return hostError(server, backend.RemoveMCPServer(ctx, id))
}

// RevealSkillPackages opens skills.yml in the OS default handler, seeding it
// first when missing. On a server it opens the file in the editor over SSH.
func (s *AgentWorkspacesService) RevealSkillPackages(ctx context.Context, server string) error {
	if server != "" {
		return s.openOnServer(ctx, server, "", func(p chats.EditPaths) string { return p.SkillLibrary })
	}
	root := s.chats.Store().Root()
	if err := agentws.SeedDefaultsIfMissing(root); err != nil {
		return Wrap(err, KindInternal, "seeding skills.yml")
	}
	path := agentws.SkillLibraryPath(root)
	return Wrap(osopen.Open(path), KindInternal, "opening %s", path)
}

// RevealSharedSkills opens the shared skills directory in the OS file
// manager. The directory is created if missing: a user who deleted it must
// still be able to open it and drop a skill back in. On a server it opens the
// directory in the editor over SSH.
func (s *AgentWorkspacesService) RevealSharedSkills(ctx context.Context, server string) error {
	if server != "" {
		return s.openOnServer(ctx, server, "", func(p chats.EditPaths) string { return p.SharedSkills })
	}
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
	r, err := s.hosts.route(dir)
	if err != nil {
		return err
	}
	if !r.local() {
		return s.openOnServer(ctx, r.server, r.id, func(p chats.EditPaths) string { return p.Workspace })
	}
	workspaceDir, err := s.chats.WorkspaceDir(dir)
	if err != nil {
		return fromRefusal(err)
	}
	command, _ := s.Editor(ctx)
	return launchEditor(ctx, s.execEnv, command, workspaceDir)
}

// RevealWorkspace opens a workspace in the OS file manager. A server has no
// file manager this machine can open, so a server's workspace opens in the
// editor over SSH.
func (s *AgentWorkspacesService) RevealWorkspace(ctx context.Context, dir string) error {
	r, err := s.hosts.route(dir)
	if err != nil {
		return err
	}
	if !r.local() {
		return s.openOnServer(ctx, r.server, r.id, func(p chats.EditPaths) string { return p.Workspace })
	}
	workspaceDir, err := s.chats.WorkspaceDir(dir)
	if err != nil {
		return fromRefusal(err)
	}
	return Wrap(osopen.Open(workspaceDir), KindInternal, "opening %s", workspaceDir)
}

// openOnServer opens one of the server's edit paths in the configured editor
// over SSH. The server resolves the path, so the editor never opens one a
// request supplied.
func (s *AgentWorkspacesService) openOnServer(ctx context.Context, name, dir string, pick func(chats.EditPaths) string) error {
	srv, err := s.hosts.server(name)
	if err != nil {
		return err
	}
	command, _ := s.Editor(ctx)
	if command == "" {
		return Errorf(KindInvalid, "no editor is configured; choose one in Settings › General")
	}
	// Refuse an editor that cannot open a remote path before asking the server.
	host := srv.Config().Host()
	if err := checkRemoteEditor(command, name, host); err != nil {
		return err
	}
	paths, err := s.hosts.remoteOf(srv).EditPaths(ctx, dir)
	if err != nil {
		return hostError(name, err)
	}
	args, err := remoteEditorArgs(command, name, host, pick(paths))
	if err != nil {
		return err
	}
	return launchEditor(ctx, s.execEnv, command, args...)
}

// ResizeSession resizes the attached pane of a live chat. A pane resizes many
// times a second while a window is dragged, so the slug comes from the chat
// record here, or from the last ServerChats for a server, and not from a
// read that lists tmux or crosses ssh.
func (s *AgentWorkspacesService) ResizeSession(ctx context.Context, id string, cols, rows int) error {
	r, err := s.hosts.route(id)
	if err != nil {
		return err
	}
	slug, name, err := s.chatSlug(ctx, r)
	if err != nil {
		return err
	}
	manager, err := s.hosts.manager(ctx, s.terminals, r.server)
	if err != nil {
		return err
	}
	client, ok := manager.Client(slug)
	if !ok {
		return Errorf(KindNotFound, "session %q has no attached terminal", name)
	}
	return terminalError(client.Resize(ctx, cols, rows), "resizing session %q", name)
}

// chatSlug is a chat's tmux session name on its host, and its name.
func (s *AgentWorkspacesService) chatSlug(ctx context.Context, r chatRoute) (slug, name string, err error) {
	if r.local() {
		rec, err := s.chats.Get(ctx, r.id)
		if err != nil {
			return "", "", fromRefusal(err)
		}
		return chats.SessionName(rec), rec.Name, nil
	}
	qualified := qualify(r.server, r.id)
	for _, chat := range s.hosts.listedChats()[r.server] {
		if chat.ID == qualified {
			return strings.TrimPrefix(chat.Slug, r.server+":"), chat.Name, nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, serverReadTimeout)
	defer cancel()
	view, err := r.backend.Chat(ctx, r.id)
	if err != nil {
		return "", "", r.fail(err)
	}
	return view.Slug, view.Name, nil
}

// SessionActivityItem is one live chat's detected activity, keyed by chat id.
type SessionActivityItem struct {
	ID string `json:"id"`
	// Status is one of terminal.Status's simplified values: ready, active, or
	// approval.
	Status string `json:"status"`
}

// hostChat is a chat as an activity read or a review reaches it: its
// qualified id and the tmux session name on its host.
type hostChat struct {
	id, workspace, name, slug, agent string
}

func localChats(records []stores.AgentSession) []hostChat {
	out := make([]hostChat, 0, len(records))
	for _, rec := range records {
		out = append(out, hostChat{id: rec.ID, workspace: rec.Workspace, name: rec.Name, slug: chats.SessionName(rec), agent: rec.Agent})
	}
	return out
}

// serverChats takes qualified views of server's chats.
func serverChats(server string, views []chats.SessionView) []hostChat {
	out := make([]hostChat, 0, len(views))
	for _, v := range views {
		out = append(out, hostChat{
			id: v.ID, workspace: v.Workspace, name: v.Name,
			slug: strings.TrimPrefix(v.Slug, server+":"), agent: v.Agent,
		})
	}
	return out
}

// hostChats is the chats of every host a sweep reads: this machine's, then
// the chats of each server that answered the last ServerChats, by name.
type hostChats struct {
	server string
	chats  []hostChat
}

func (s *AgentWorkspacesService) sweepChats(ctx context.Context) ([]hostChats, error) {
	records, err := s.chats.Records(ctx, "")
	if err != nil {
		return nil, fromRefusal(err)
	}
	listed := s.hosts.listedChats()
	names := slices.Sorted(maps.Keys(listed))
	out := make([]hostChats, 0, len(names)+1)
	out = append(out, hostChats{chats: localChats(records)})
	for _, name := range names {
		out = append(out, hostChats{server: name, chats: serverChats(name, listed[name])})
	}
	return out, nil
}

// SessionActivity captures each live chat's pane and classifies it with
// Hive's assessment engine. An empty dir spans this machine's workspaces and
// the chats of every server that answered the last ServerChats. A chat with
// no live tmux session is omitted; its row's TerminalID already says so.
func (s *AgentWorkspacesService) SessionActivity(ctx context.Context, dir string) ([]SessionActivityItem, error) {
	var hosts []hostChats
	switch r, err := s.hosts.route(dir); {
	case err != nil:
		return nil, err
	case !r.local():
		views, err := r.backend.Sessions(ctx, r.id)
		if err != nil {
			return nil, r.fail(err)
		}
		hosts = []hostChats{{server: r.server, chats: serverChats(r.server, qualifySessions(r.server, views))}}
	case dir == "":
		if hosts, err = s.sweepChats(ctx); err != nil {
			return nil, err
		}
	default:
		records, err := s.chats.Records(ctx, dir)
		if err != nil {
			return nil, fromRefusal(err)
		}
		hosts = []hostChats{{chats: localChats(records)}}
	}

	found := make([][]SessionActivityItem, len(hosts))
	var wg sync.WaitGroup
	for i, host := range hosts {
		wg.Go(func() { found[i] = s.activityOn(ctx, host) })
	}
	wg.Wait()
	return slices.Concat(found...), nil
}

func (s *AgentWorkspacesService) activityOn(ctx context.Context, host hostChats) []SessionActivityItem {
	if host.server != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, serverReadTimeout)
		defer cancel()
	}
	manager, err := s.hosts.manager(ctx, s.terminals, host.server)
	if err != nil {
		s.logger.Debug().Err(err).Str("server", host.server).Msg("reaching a server's tmux for its chats' activity")
		return nil
	}
	items := make([]SessionActivityItem, 0, len(host.chats))
	for _, chat := range host.chats {
		screen, err := manager.CapturePane(ctx, chat.slug)
		if err != nil {
			// Not running, or a transient tmux error; the row's TerminalID
			// already reports liveness.
			s.logger.Debug().Err(err).Str("chat_id", chat.id).Msg("capturing a chat's pane for its activity")
			continue
		}
		items = append(items, SessionActivityItem{ID: chat.id, Status: string(classifyAgentScreen(chat.agent, screen))})
	}
	return items
}

// RunningChat is one live chat with the pane a reviewer's comments are typed
// into and its detected status.
type RunningChat struct {
	// ID is qualified with Server for a chat on a server.
	ID        string
	Workspace string
	Name      string
	// Server is the server whose tmux holds Pane, or "" for this machine.
	Server string
	// Pane is the first pane of the chat's first window, where the agent runs.
	Pane   string
	Status terminal.Status
}

// RunningChats lists every chat with a live tmux session: this machine's in
// record order, then those of each server that answered the last
// ServerChats. A chat whose pane cannot be read is left out.
func (s *AgentWorkspacesService) RunningChats(ctx context.Context) ([]RunningChat, error) {
	hosts, err := s.sweepChats(ctx)
	if err != nil {
		return nil, err
	}
	found := make([][]RunningChat, len(hosts))
	errs := make([]error, len(hosts))
	var wg sync.WaitGroup
	for i, host := range hosts {
		wg.Go(func() { found[i], errs[i] = s.runningOn(ctx, host) })
	}
	wg.Wait()
	// This machine's failure is the caller's. A server's leaves its chats out,
	// as an unreadable pane does.
	if errs[0] != nil {
		return nil, errs[0]
	}
	for i, err := range errs[1:] {
		if err != nil {
			s.logger.Debug().Err(err).Str("server", hosts[i+1].server).Msg("listing a server's running chats")
		}
	}
	return slices.Concat(found...), nil
}

func (s *AgentWorkspacesService) runningOn(ctx context.Context, host hostChats) ([]RunningChat, error) {
	if host.server != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, serverReadTimeout)
		defer cancel()
	}
	manager, err := s.hosts.manager(ctx, s.terminals, host.server)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(host.chats))
	for _, chat := range host.chats {
		names = append(names, chat.slug)
	}
	live, err := manager.ListIndexedWindows(ctx, names)
	if err != nil {
		return nil, Wrap(err, KindInternal, "listing running chats")
	}

	var (
		mu      sync.Mutex
		running []RunningChat
		group   errgroup.Group
	)
	group.SetLimit(chats.MaxLiveChats)
	for _, chat := range host.chats {
		if len(live[chat.slug]) == 0 {
			continue
		}
		group.Go(func() error {
			pane, err := manager.FirstPane(ctx, chat.slug)
			if err != nil {
				s.logger.Debug().Err(err).Str("chat_id", chat.id).Msg("finding a running chat's pane")
				return nil
			}
			screen, err := manager.CapturePaneID(ctx, pane)
			if err != nil {
				s.logger.Debug().Err(err).Str("chat_id", chat.id).Msg("capturing a running chat's pane")
				return nil
			}
			found := RunningChat{
				ID: chat.id, Workspace: chat.workspace, Name: chat.name, Server: host.server,
				Pane: pane, Status: classifyAgentScreen(chat.agent, screen),
			}
			mu.Lock()
			running = append(running, found)
			mu.Unlock()
			return nil
		})
	}
	_ = group.Wait()
	order := make(map[string]int, len(host.chats))
	for i, chat := range host.chats {
		order[chat.id] = i
	}
	slices.SortFunc(running, func(a, b RunningChat) int { return order[a.ID] - order[b.ID] })
	return running, nil
}

func classifyAgentScreen(agent, screen string) terminal.Status {
	assessment := assess.NewEngine().Assess(assess.Snapshot{Content: screen, Tool: strings.ToLower(agent)})
	return terminalstatus.MapState(assessment.State).Simplified()
}
