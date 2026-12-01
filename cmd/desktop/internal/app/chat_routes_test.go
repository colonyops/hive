//go:build !server

package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/config"
	"github.com/colonyops/hive/internal/domain/server"
	"github.com/colonyops/hive/internal/hive/chats"
	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/hive/servers"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/platform/execenv"
	tmuxcc "github.com/colonyops/hive/internal/platform/tmux/control"
	"github.com/colonyops/hive/internal/platform/tmuxtest"
)

// fakeBackend is a server's chats. The daemon's side of ChatCall has its own
// contract suite (internal/hive/daemon/chatcall_test.go); these tests are
// about the desktop's routing over it. A method a test does not set panics.
type fakeBackend struct {
	chats.Backend

	mu    sync.Mutex
	calls []string
	err   error

	workspaces []chats.WorkspaceView
	chats      []chats.SessionView
	// start runs on StartSession and ResumeSession, as the server's daemon
	// starts the chat's tmux session.
	start func(id string)
}

func (f *fakeBackend) record(call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	return f.err
}

func (f *fakeBackend) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeBackend) chat(id string) chats.SessionView {
	for _, c := range f.chats {
		if c.ID == id {
			return c
		}
	}
	return chats.SessionView{}
}

func (f *fakeBackend) List(context.Context) ([]chats.WorkspaceView, error) {
	return f.workspaces, f.record("List")
}

func (f *fakeBackend) AllSessions(context.Context) ([]chats.SessionView, error) {
	return f.chats, f.record("AllSessions")
}

func (f *fakeBackend) Sessions(_ context.Context, dir string) ([]chats.SessionView, error) {
	return f.chats, f.record("Sessions " + dir)
}

func (f *fakeBackend) Open(_ context.Context, dir string) (chats.OpenResult, error) {
	return chats.OpenResult{Workspace: f.workspaces[0], Sessions: f.chats}, f.record("Open " + dir)
}

func (f *fakeBackend) CreateWorkspace(_ context.Context, req chats.WorkspaceEdit) (chats.WorkspaceView, error) {
	return chats.WorkspaceView{Dir: req.Dir, Name: req.Name}, f.record("CreateWorkspace " + req.Dir)
}

func (f *fakeBackend) RenameSession(_ context.Context, id, name string) (chats.SessionView, error) {
	return chats.SessionView{ID: id, Name: name}, f.record("RenameSession " + id + " " + name)
}

func (f *fakeBackend) DeleteSession(_ context.Context, id string) error {
	return f.record("DeleteSession " + id)
}

func (f *fakeBackend) EditPaths(_ context.Context, dir string) (chats.EditPaths, error) {
	paths := chats.EditPaths{SkillLibrary: "/home/me/ws/skills.yml", SharedSkills: "/home/me/ws/.skills"}
	if dir != "" {
		paths.Workspace = "/home/me/ws/" + dir
	}
	return paths, f.record("EditPaths " + dir)
}

func (f *fakeBackend) Chat(_ context.Context, id string) (chats.SessionView, error) {
	return f.chat(id), f.record("Chat " + id)
}

func (f *fakeBackend) StartSession(_ context.Context, req chats.StartSession) (chats.SessionView, error) {
	if err := f.record("StartSession " + req.Workspace); err != nil {
		return chats.SessionView{}, err
	}
	view := f.chats[0]
	f.start(view.ID)
	return view, nil
}

func (f *fakeBackend) ResumeSession(_ context.Context, id string) (chats.SessionView, error) {
	if err := f.record("ResumeSession " + id); err != nil {
		return chats.SessionView{}, err
	}
	f.start(id)
	return f.chat(id), nil
}

func (f *fakeBackend) ScheduleRunNow(_ context.Context, workspace, id string) (chats.RunView, error) {
	session := "c1"
	return chats.RunView{Workspace: workspace, ScheduleID: id, SessionID: &session}, f.record("ScheduleRunNow " + workspace + " " + id)
}

func (f *fakeBackend) SchedulePreview(_ context.Context, req chats.PreviewRequest) (chats.PreviewView, error) {
	return chats.PreviewView{Prompt: req.Prompt}, f.record("SchedulePreview " + req.Workspace)
}

type chatRoutesFixture struct {
	svc       *testWorkspaces
	schedules *SchedulesService
	box       *fakeBackend
	// boxTmux is a second tmux server on this machine that stands in for the
	// server's, so attach and capture run without ssh. test/remote covers ssh.
	boxTmux *tmuxtest.Server
}

// newChatRoutesFixture has the servers "box", which answers through a fake
// Backend, "old", whose hive predates ChatCall, and "jump", which has its own
// ssh config and otherwise answers as "old".
func newChatRoutesFixture(t *testing.T) chatRoutesFixture {
	t.Helper()
	box := &fakeBackend{
		workspaces: []chats.WorkspaceView{{
			Dir: "demo", Name: "Demo",
			Schedules: []chats.ScheduleView{{Workspace: "demo", ID: "daily"}},
		}},
		chats: []chats.SessionView{{ID: "c1", Workspace: "demo", Name: "First", Agent: "claude", Slug: "agentws-c1"}},
	}
	boxTmux := tmuxtest.New(t)
	box.start = func(id string) {
		_ = boxTmux.Run("new-session", "-d", "-s", box.chat(id).Slug, "-x", "80", "-y", "24")
	}
	manager := tmuxcc.NewManager(t.Context(), tmuxcc.ManagerOptions{Logger: zerolog.Nop(), Runner: boxTmux})
	t.Cleanup(func() { _ = manager.Stop(context.WithoutCancel(t.Context())) })

	fleet := servers.New(zerolog.Nop(), nil, []config.ServerConfig{
		{Name: "box", SSH: "me@box.lan"},
		{Name: "old", SSH: "old"},
		{Name: "jump", SSH: "jump", SSHConfig: "/etc/hive/ssh_config"},
	}, "test")
	t.Cleanup(fleet.Close)
	old := &fakeBackend{err: daemonclient.ErrChatCallUnsupported}

	svc := newTestAgentWorkspacesService(t, t.TempDir(), map[string]string{"claude": "true"}, func(d *AgentWorkspacesDeps) {
		d.Servers = func() *servers.Fleet { return fleet }
		d.ServerTerminals = fakeTerminalServers{"box": manager}
	})
	svc.hosts.remote = func(srv *servers.Server) chats.Backend {
		if srv.Config().Name == "box" {
			return box
		}
		return old
	}
	return chatRoutesFixture{svc: svc, schedules: &SchedulesService{hosts: svc.hosts}, box: box, boxTmux: boxTmux}
}

func TestChatRoutes_AServerRefReachesThatServerAndComesBackQualified(t *testing.T) {
	t.Parallel()
	f := newChatRoutesFixture(t)

	opened, err := f.svc.Open(t.Context(), "box:demo")
	require.NoError(t, err)
	assert.Equal(t, []string{"Open demo"}, f.box.called(), "the server gets its own id")
	assert.Equal(t, "box:demo", opened.Workspace.Dir)
	assert.Equal(t, "box", opened.Workspace.Server)
	require.Len(t, opened.Workspace.Schedules, 1)
	assert.Equal(t, "box:demo", opened.Workspace.Schedules[0].Workspace)
	assert.Equal(t, "box", opened.Workspace.Schedules[0].Server)
	require.Len(t, opened.Sessions, 1)
	chat := opened.Sessions[0]
	assert.Equal(t, "box:c1", chat.ID)
	assert.Equal(t, "box:demo", chat.Workspace)
	assert.Equal(t, "box:agentws-c1", chat.Slug, "the slug is the form TerminalsService routes")
	assert.Empty(t, chat.TerminalID, "a chat that is not running stays without a terminal")
	assert.Equal(t, "box", chat.Server)
}

func TestChatRoutes_WritesTakeTheServersOwnIds(t *testing.T) {
	t.Parallel()
	f := newChatRoutesFixture(t)

	created, err := f.svc.CreateWorkspace(t.Context(), chats.WorkspaceEdit{Dir: "box:fresh", Name: "Fresh"})
	require.NoError(t, err)
	assert.Equal(t, "box:fresh", created.Dir)
	require.NoError(t, f.svc.RenameSession(t.Context(), "box:c1", "Renamed"))

	run, err := f.schedules.RunNow(t.Context(), "box:demo", "daily")
	require.NoError(t, err)
	assert.Equal(t, "box:demo", run.Workspace)
	require.NotNil(t, run.SessionID)
	assert.Equal(t, "box:c1", *run.SessionID, "a run's chat opens on its server")
	_, err = f.schedules.Preview(t.Context(), chats.PreviewRequest{Workspace: "box:demo", Prompt: "go"})
	require.NoError(t, err)

	assert.Equal(t, []string{
		"CreateWorkspace fresh", "RenameSession c1 Renamed", "ScheduleRunNow demo daily", "SchedulePreview demo",
	}, f.box.called())
}

func TestChatRoutes_ABareRefStaysOnThisMachine(t *testing.T) {
	t.Parallel()
	f := newChatRoutesFixture(t)

	_, err := f.svc.Open(t.Context(), "demo")
	assert.Equal(t, KindNotFound, KindOf(err), "this machine has no workspace demo")
	assert.Empty(t, f.box.called())
}

func TestChatRoutes_RefusalsKeepTheirKindAndNameTheServer(t *testing.T) {
	t.Parallel()
	f := newChatRoutesFixture(t)

	_, err := f.svc.Open(t.Context(), "nowhere:demo")
	assert.Equal(t, KindNotFound, KindOf(err))
	require.ErrorContains(t, err, `server "nowhere" is not under servers:`)

	f.box.err = refusal.Errorf(ops.KindConflict, "workspace %q already exists", "fresh")
	_, err = f.svc.CreateWorkspace(t.Context(), chats.WorkspaceEdit{Dir: "box:fresh", Name: "Fresh"})
	assert.Equal(t, KindConflict, KindOf(err), "the server's refusal keeps its kind")
	require.EqualError(t, err, `on server "box": workspace "fresh" already exists`)

	f.box.err = errors.New("ssh: connect to host box port 22: Connection refused")
	err = f.svc.DeleteSession(t.Context(), "box:c1")
	assert.Equal(t, KindUnavailable, KindOf(err))
	assert.ErrorContains(t, err, "Connection refused", "the ssh error tells the user what to fix")
}

func TestChatRoutes_ServerChatsListsEveryServerWithItsState(t *testing.T) {
	t.Parallel()
	f := newChatRoutesFixture(t)

	lists := f.svc.ServerChats(t.Context())
	require.Len(t, lists, 3)
	box, old := lists[0], lists[1]

	assert.Equal(t, "box", box.Server)
	assert.Equal(t, server.StateConnected, box.State)
	require.Len(t, box.Workspaces, 1)
	assert.Equal(t, "box:demo", box.Workspaces[0].Dir)
	require.Len(t, box.Chats, 1)
	assert.Equal(t, "box:c1", box.Chats[0].ID)

	assert.Equal(t, "old", old.Server)
	assert.Equal(t, server.StateIncompatible, old.State, "a server too old for ChatCall is not offline")
	assert.Contains(t, old.Error, "update hive")
	assert.Empty(t, old.Workspaces)
	assert.Empty(t, old.Chats)
}

func TestChatRoutes_AServerChatAttachesAndResizesOnTheServersTmux(t *testing.T) {
	t.Parallel()
	f := newChatRoutesFixture(t)

	started, err := f.svc.StartSession(t.Context(), StartSession{Workspace: "box:demo", Name: "First", Cols: 100, Rows: 30})
	require.NoError(t, err)
	assert.Equal(t, "box:c1", started.ID)
	assert.Equal(t, "box:agentws-c1", started.TerminalID, "the pane streams through TerminalsService's server route")
	assert.NotEmpty(t, started.WindowID)
	assert.NotEmpty(t, started.PaneID)

	require.NoError(t, f.svc.ResizeSession(t.Context(), "box:c1", 120, 40))

	resumed, err := f.svc.ResumeSession(t.Context(), "box:c1", 100, 30)
	require.NoError(t, err)
	assert.Equal(t, "box:agentws-c1", resumed.TerminalID)
}

func TestChatRoutes_ActivityAndRunningChatsReadTheListedServers(t *testing.T) {
	t.Parallel()
	f := newChatRoutesFixture(t)
	f.box.start("c1")

	before, err := f.svc.SessionActivity(t.Context(), "")
	require.NoError(t, err)
	assert.Empty(t, before, "no server is read before ServerChats lists it")

	f.svc.ServerChats(t.Context())
	activity, err := f.svc.SessionActivity(t.Context(), "")
	require.NoError(t, err)
	require.Len(t, activity, 1)
	assert.Equal(t, "box:c1", activity[0].ID)

	one, err := f.svc.SessionActivity(t.Context(), "box:demo")
	require.NoError(t, err)
	require.Len(t, one, 1)
	assert.Equal(t, "box:c1", one[0].ID)

	running, err := f.svc.RunningChats(t.Context())
	require.NoError(t, err)
	require.Len(t, running, 1)
	assert.Equal(t, "box:c1", running[0].ID)
	assert.Equal(t, "box", running[0].Server)
	assert.NotEmpty(t, running[0].Pane)
}

func TestRemoteEditorArgs(t *testing.T) {
	t.Parallel()
	host := server.Host{Name: "me@box.lan"}
	for _, tc := range []struct {
		command string
		want    []string
	}{
		{"code", []string{"--remote", "ssh-remote+me@box.lan", "/home/me/ws/demo"}},
		{"/usr/local/bin/cursor", []string{"--remote", "ssh-remote+me@box.lan", "/home/me/ws/demo"}},
		{"zed", []string{"ssh://me@box.lan/home/me/ws/demo"}},
	} {
		got, err := remoteEditorArgs(tc.command, "box", host, "/home/me/ws/demo")
		require.NoError(t, err, tc.command)
		assert.Equal(t, tc.want, got, tc.command)
	}

	_, err := remoteEditorArgs("subl", "box", host, "/home/me/ws/demo")
	assert.Equal(t, KindUnavailable, KindOf(err))
	require.ErrorContains(t, err, "Sublime Text cannot open a path on server \"box\" over SSH")

	_, err = remoteEditorArgs("code", "jump", server.Host{Name: "jump", ConfigFile: "/etc/hive/ssh_config"}, "/srv")
	assert.Equal(t, KindUnavailable, KindOf(err), "no editor passes -F to ssh")
}

func TestChatRoutes_AServerPathOpensInTheEditorOverSSH(t *testing.T) {
	t.Parallel()
	f := newChatRoutesFixture(t)
	args := filepath.Join(t.TempDir(), "args")
	code := filepath.Join(t.TempDir(), "code")
	require.NoError(t, os.WriteFile(code, []byte("#!/bin/sh\necho \"$@\" >> "+args+"\n"), 0o755))
	f.svc.execEnv = execenv.NewResolver(execenv.Options{Shell: "/bin/sh", Probe: func(context.Context, string) (map[string]string, error) {
		return map[string]string{"PATH": "/usr/bin:/bin"}, nil
	}})
	f.svc.editorCommand = editorCommandFunc(func(context.Context) (string, error) { return code, nil })

	require.NoError(t, f.svc.OpenWorkspaceInEditor(t.Context(), "box:demo"))
	require.NoError(t, f.svc.RevealWorkspace(t.Context(), "box:demo"))
	require.NoError(t, f.svc.RevealSkillPackages(t.Context(), "box"))
	require.NoError(t, f.svc.RevealSharedSkills(t.Context(), "box"))
	want := []string{
		"--remote ssh-remote+me@box.lan /home/me/ws/.skills",
		"--remote ssh-remote+me@box.lan /home/me/ws/demo",
		"--remote ssh-remote+me@box.lan /home/me/ws/demo",
		"--remote ssh-remote+me@box.lan /home/me/ws/skills.yml",
	}
	var got []string
	require.Eventually(t, func() bool {
		raw, _ := os.ReadFile(args)
		got = strings.Split(strings.TrimSpace(string(raw)), "\n")
		return len(got) == len(want)
	}, 5*time.Second, 20*time.Millisecond)
	slices.Sort(got)
	assert.Equal(t, want, got, "the editor opens the paths the server resolved")

	err := f.svc.OpenWorkspaceInEditor(t.Context(), "jump:demo")
	assert.Equal(t, KindUnavailable, KindOf(err), "refused before the server is asked")
}

func TestChatRoutes_ARefusingServerIsConnected(t *testing.T) {
	t.Parallel()
	f := newChatRoutesFixture(t)
	f.box.err = refusal.Errorf(ops.KindInternal, "the chat store is closed")

	box := f.svc.ServerChats(t.Context())[0]
	assert.Equal(t, server.StateConnected, box.State, "the daemon answered")
	assert.Contains(t, box.Error, "the chat store is closed")
}

func TestChatRoutes_AResizeReadsNoChatOnTheServer(t *testing.T) {
	t.Parallel()
	f := newChatRoutesFixture(t)
	_, err := f.svc.StartSession(t.Context(), StartSession{Workspace: "box:demo", Name: "First", Cols: 100, Rows: 30})
	require.NoError(t, err)
	f.svc.ServerChats(t.Context())

	require.NoError(t, f.svc.ResizeSession(t.Context(), "box:c1", 120, 40))
	assert.NotContains(t, f.box.called(), "Chat c1", "the slug comes from the last list")
}

func TestChatRoutes_AServerChatHasNoLegacyID(t *testing.T) {
	t.Parallel()
	got := qualifySession("box", chats.SessionView{ID: "c1", LegacyID: "42"})
	assert.Empty(t, got.LegacyID, "a legacy route names a chat on this machine")
}
