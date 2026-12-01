package app

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/colonyops/hive/internal/config"
	"github.com/colonyops/hive/internal/domain/server"
	"github.com/colonyops/hive/internal/hive/chats"
	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/hive/servers"
	tmuxcc "github.com/colonyops/hive/internal/platform/tmux/control"
)

// chatHosts finds the host of a chat, a workspace or a schedule. A ref is
// "<server>:<id>" for one on a server under servers: and a bare id for one on
// this machine, the form splitTarget reads. Chat ids, workspace directory
// names and tmux session names cannot hold a ":".
type chatHosts struct {
	local     chats.LocalBackend
	fleet     func() *servers.Fleet
	terminals terminalServers
	// remote nil means the server's daemon, through ChatCall.
	remote func(*servers.Server) chats.Backend

	mu sync.Mutex
	// lists is the last ServerChats answer of each server.
	lists map[string]ServerChatList
}

// chatRoute is one ref resolved: the Backend of its host and the id there.
type chatRoute struct {
	backend chats.Backend
	id      string
	// server is "" for this machine.
	server string
}

func (r chatRoute) local() bool { return r.server == "" }

func (h *chatHosts) route(ref string) (chatRoute, error) {
	name, id, remote := splitTarget(ref)
	if !remote {
		return chatRoute{backend: h.local, id: id}, nil
	}
	if name == "" || id == "" {
		return chatRoute{}, Errorf(KindInvalid, "%q names no server or no id", ref)
	}
	backend, err := h.backend(name)
	if err != nil {
		return chatRoute{}, err
	}
	return chatRoute{backend: backend, id: id, server: name}, nil
}

// backend is the Backend of a host by server name, "" for this machine.
func (h *chatHosts) backend(name string) (chats.Backend, error) {
	if name == "" {
		return h.local, nil
	}
	srv, err := h.server(name)
	if err != nil {
		return nil, err
	}
	return h.remoteOf(srv), nil
}

func (h *chatHosts) remoteOf(srv *servers.Server) chats.Backend {
	if h.remote != nil {
		return h.remote(srv)
	}
	return srv.Client().Chats()
}

func (h *chatHosts) server(name string) (*servers.Server, error) {
	var fleet *servers.Fleet
	if h.fleet != nil {
		fleet = h.fleet()
	}
	if fleet == nil {
		return nil, Errorf(KindUnavailable, "the server list is not loaded")
	}
	srv, ok := fleet.Server(name)
	if !ok {
		return nil, Errorf(KindNotFound, "server %q is not under servers: in config.yaml", name)
	}
	return srv, nil
}

// manager is the tmux manager that runs the route's chats.
func (h *chatHosts) manager(ctx context.Context, local *tmuxcc.Manager, server string) (*tmuxcc.Manager, error) {
	if server == "" {
		return local, nil
	}
	if h.terminals == nil {
		return nil, Errorf(KindUnavailable, "terminals on server %q are not available here", server)
	}
	return h.terminals.Manager(ctx, server)
}

// fail gives a host's failure the app's error type. A server's refusal keeps
// its kind and names the server. Any other server failure is the server
// being unreachable or too old, and its text is the part that tells the user
// what to fix.
func (r chatRoute) fail(err error) error {
	return hostError(r.server, err)
}

func hostError(name string, err error) error {
	if err == nil {
		return nil
	}
	if name == "" {
		return fromRefusal(err)
	}
	if e, ok := errors.AsType[*refusal.Error](err); ok {
		return &Error{Kind: Kind(e.Kind), Msg: fmt.Sprintf("on server %q: %s", name, e.Msg), Err: e.Err}
	}
	return serverError(err, KindUnavailable, "reaching the chats on server %q", name)
}

// ServerChatList is the workspaces and chats of one server under servers:,
// with the state this read found. A server that did not answer has none and
// an Error.
type ServerChatList struct {
	Server     string                `json:"server"`
	SSH        string                `json:"ssh"`
	State      server.State          `json:"state"`
	Error      string                `json:"error,omitempty"`
	Workspaces []chats.WorkspaceView `json:"workspaces"`
	Chats      []chats.SessionView   `json:"chats"`
}

// ServerChats reads the workspaces and chats of every server at once, in
// config order, with their ids qualified. It is separate from List and
// AllSessions, so this machine's chats never wait on a server.
func (s *AgentWorkspacesService) ServerChats(ctx context.Context) []ServerChatList {
	h := s.hosts
	var fleet *servers.Fleet
	if h.fleet != nil {
		fleet = h.fleet()
	}
	if fleet == nil {
		return []ServerChatList{}
	}
	all := fleet.Servers()
	out := make([]ServerChatList, len(all))
	var wg sync.WaitGroup
	for i, srv := range all {
		wg.Go(func() { out[i] = listServerChats(ctx, srv.Config(), h.remoteOf(srv)) })
	}
	wg.Wait()
	lists := make(map[string]ServerChatList, len(out))
	for _, list := range out {
		lists[list.Server] = list
	}
	h.mu.Lock()
	h.lists = lists
	h.mu.Unlock()
	return out
}

func listServerChats(ctx context.Context, cfg config.ServerConfig, backend chats.Backend) ServerChatList {
	ctx, cancel := context.WithTimeout(ctx, serverReadTimeout)
	defer cancel()
	list := ServerChatList{
		Server: cfg.Name, SSH: cfg.SSH, State: server.StateConnected,
		Workspaces: []chats.WorkspaceView{}, Chats: []chats.SessionView{},
	}
	var (
		workspaces       []chats.WorkspaceView
		sessions         []chats.SessionView
		listErr, chatErr error
		wg               sync.WaitGroup
	)
	wg.Go(func() { workspaces, listErr = backend.List(ctx) })
	wg.Go(func() { sessions, chatErr = backend.AllSessions(ctx) })
	wg.Wait()
	if err := errors.Join(listErr, chatErr); err != nil {
		list.State = chatServerState(err)
		list.Error = hostError(cfg.Name, err).Error()
		return list
	}
	list.Workspaces = qualifyWorkspaces(cfg.Name, workspaces)
	list.Chats = qualifySessions(cfg.Name, sessions)
	return list
}

// chatServerState is the state a failed read finds. A refusal came from a
// daemon that answered, so the server is connected and the error says what
// failed there.
func chatServerState(err error) server.State {
	if errors.Is(err, daemonclient.ErrChatCallUnsupported) {
		return server.StateIncompatible
	}
	if _, ok := errors.AsType[*refusal.Error](err); ok {
		return server.StateConnected
	}
	return serverStateOf(err)
}

// listedChats is the chats of each server that answered the last
// ServerChats, keyed by server. An activity read or a review asks only these,
// so an offline server costs one ssh attempt per list, not one per poll.
func (h *chatHosts) listedChats() map[string][]chats.SessionView {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make(map[string][]chats.SessionView, len(h.lists))
	for name, list := range h.lists {
		if list.State == server.StateConnected && len(list.Chats) > 0 {
			out[name] = list.Chats
		}
	}
	return out
}

func qualify(server, id string) string {
	if server == "" || id == "" {
		return id
	}
	return server + ":" + id
}

func qualifySession(server string, v chats.SessionView) chats.SessionView {
	if server == "" {
		return v
	}
	v.Server = server
	v.ID = qualify(server, v.ID)
	// A legacy id is this machine's, from before chat ids were UUIDs. A route
	// that names one must not reach a server's chat.
	v.LegacyID = ""
	v.Workspace = qualify(server, v.Workspace)
	v.Slug = qualify(server, v.Slug)
	v.TerminalID = qualify(server, v.TerminalID)
	return v
}

func qualifySessions(server string, views []chats.SessionView) []chats.SessionView {
	if server == "" {
		return views
	}
	out := make([]chats.SessionView, len(views))
	for i, v := range views {
		out[i] = qualifySession(server, v)
	}
	return out
}

func qualifyWorkspace(server string, v chats.WorkspaceView) chats.WorkspaceView {
	if server == "" {
		return v
	}
	v.Server = server
	v.Dir = qualify(server, v.Dir)
	v.Schedules = qualifySchedules(server, v.Schedules)
	return v
}

func qualifyWorkspaces(server string, views []chats.WorkspaceView) []chats.WorkspaceView {
	if server == "" {
		return views
	}
	out := make([]chats.WorkspaceView, len(views))
	for i, v := range views {
		out[i] = qualifyWorkspace(server, v)
	}
	return out
}

func qualifySchedule(server string, v chats.ScheduleView) chats.ScheduleView {
	if server == "" {
		return v
	}
	v.Server = server
	v.Workspace = qualify(server, v.Workspace)
	if v.LastRun != nil {
		run := qualifyRun(server, *v.LastRun)
		v.LastRun = &run
	}
	return v
}

func qualifySchedules(server string, views []chats.ScheduleView) []chats.ScheduleView {
	if server == "" {
		return views
	}
	out := make([]chats.ScheduleView, len(views))
	for i, v := range views {
		out[i] = qualifySchedule(server, v)
	}
	return out
}

func qualifyRun(server string, v chats.RunView) chats.RunView {
	if server == "" {
		return v
	}
	v.Workspace = qualify(server, v.Workspace)
	if v.SessionID != nil {
		id := qualify(server, *v.SessionID)
		v.SessionID = &id
	}
	return v
}

func qualifyRuns(server string, views []chats.RunView) []chats.RunView {
	if server == "" {
		return views
	}
	out := make([]chats.RunView, len(views))
	for i, v := range views {
		out[i] = qualifyRun(server, v)
	}
	return out
}
