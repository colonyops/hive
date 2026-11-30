package chatwire

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/chats"
	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
)

func TestEveryBackendMethodHasAnEntry(t *testing.T) {
	t.Parallel()
	backend := reflect.TypeFor[chats.Backend]()
	names := map[string]bool{}
	for m := range backend.Methods() {
		name := m.Name
		names[name] = true
		assert.Contains(t, methods, name, "Serve cannot run %s", name)
	}
	for name := range methods {
		assert.True(t, names[name], "%s is not a chats.Backend method", name)
	}
}

// TestEveryMethodRoundTrips calls each method once directly on a recording
// backend and once through Client and Serve, and expects the same arguments
// to arrive and the same answer to come back.
func TestEveryMethodRoundTrips(t *testing.T) {
	t.Parallel()
	edit := chats.WorkspaceEdit{
		Dir: "demo", Name: "Demo", Command: "claude", MCPs: []string{"hive-drive"}, Skills: []string{"core"},
		Schedules: []chats.ScheduleEdit{{ID: "daily", Name: "Daily", Cron: "0 9 * * *", Prompt: "go"}},
	}
	cases := map[string]func(chats.Backend) (any, error){
		"RootProblem":      func(b chats.Backend) (any, error) { return b.RootProblem(t.Context()), nil },
		"List":             func(b chats.Backend) (any, error) { return b.List(t.Context()) },
		"Open":             func(b chats.Backend) (any, error) { return b.Open(t.Context(), "demo") },
		"Presets":          func(b chats.Backend) (any, error) { return b.Presets(t.Context()), nil },
		"CreateWorkspace":  func(b chats.Backend) (any, error) { return b.CreateWorkspace(t.Context(), edit) },
		"UpdateWorkspace":  func(b chats.Backend) (any, error) { return b.UpdateWorkspace(t.Context(), edit) },
		"DeleteWorkspace":  func(b chats.Backend) (any, error) { return nil, b.DeleteWorkspace(t.Context(), "demo") },
		"EditPaths":        func(b chats.Backend) (any, error) { return b.EditPaths(t.Context(), "demo") },
		"MCPCatalogue":     func(b chats.Backend) (any, error) { return b.MCPCatalogue(t.Context()), nil },
		"ImportMCPServers": func(b chats.Backend) (any, error) { return b.ImportMCPServers(t.Context(), `{"mcpServers":{}}`) },
		"RemoveMCPServer":  func(b chats.Backend) (any, error) { return nil, b.RemoveMCPServer(t.Context(), "gh") },
		"SkillLibrary":     func(b chats.Backend) (any, error) { return b.SkillLibrary(t.Context()), nil },
		"Sessions":         func(b chats.Backend) (any, error) { return b.Sessions(t.Context(), "demo") },
		"AllSessions":      func(b chats.Backend) (any, error) { return b.AllSessions(t.Context()) },
		"ListChats":        func(b chats.Backend) (any, error) { return b.ListChats(t.Context(), "demo") },
		"Chat":             func(b chats.Backend) (any, error) { return b.Chat(t.Context(), "c1") },
		"CreateChat": func(b chats.Backend) (any, error) {
			return b.CreateChat(t.Context(), chats.CreateChat{Workspace: "demo", Name: "n", Prompt: "p", PinToCode: true})
		},
		"StartSession": func(b chats.Backend) (any, error) {
			return b.StartSession(t.Context(), chats.StartSession{Workspace: "demo", Name: "n", Prompt: "p", Detached: true, ScheduleID: "daily"})
		},
		"ResumeSession": func(b chats.Backend) (any, error) { return b.ResumeSession(t.Context(), "c1") },
		"SessionLive":   func(b chats.Backend) (any, error) { return b.SessionLive(t.Context(), "c1") },
		"CloseSession":  func(b chats.Backend) (any, error) { return b.CloseSession(t.Context(), "c1") },
		"RenameSession": func(b chats.Backend) (any, error) { return b.RenameSession(t.Context(), "c1", "new") },
		"DeleteSession": func(b chats.Backend) (any, error) { return nil, b.DeleteSession(t.Context(), "c1") },
		"PinChat":       func(b chats.Backend) (any, error) { return b.PinChat(t.Context(), "c1", true) },
		"PutSchedule": func(b chats.Backend) (any, error) {
			return b.PutSchedule(t.Context(), "demo", chats.SchedulePatch{ID: "daily", Cron: new("0 9 * * *"), Prompt: new("go")})
		},
		"RemoveSchedule": func(b chats.Backend) (any, error) { return nil, b.RemoveSchedule(t.Context(), "demo", "daily") },
		"ScheduleList":   func(b chats.Backend) (any, error) { return b.ScheduleList(t.Context(), "demo") },
		"ScheduleRunNow": func(b chats.Backend) (any, error) { return b.ScheduleRunNow(t.Context(), "demo", "daily") },
		"ScheduleRuns":   func(b chats.Backend) (any, error) { return b.ScheduleRuns(t.Context(), "demo", "daily", 5) },
		"SchedulePreview": func(b chats.Backend) (any, error) {
			return b.SchedulePreview(t.Context(), chats.PreviewRequest{Cron: "0 9 * * *", Prompt: "go"})
		},
	}
	assert.Len(t, cases, len(methods), "every method has a case")

	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			direct := &recording{}
			want, wantErr := call(direct)
			require.NoError(t, wantErr)

			served := &recording{}
			client := NewClient(zerolog.Nop(), func(ctx context.Context, method string, input []byte) ([]byte, error) {
				return Serve(ctx, served, method, input)
			})
			got, err := call(client)
			require.NoError(t, err)

			assert.Equal(t, direct.args, served.args, "the arguments arrive as sent")
			assert.Equal(t, want, got, "the answer comes back as served")
		})
	}
}

func TestARefusalComesBackAsItIs(t *testing.T) {
	t.Parallel()
	backend := &recording{err: refusal.Errorf(ops.KindNotFound, "session %q not found", "c1")}
	client := NewClient(zerolog.Nop(), func(ctx context.Context, method string, input []byte) ([]byte, error) {
		return Serve(ctx, backend, method, input)
	})
	_, err := client.Chat(t.Context(), "c1")
	assert.Equal(t, ops.KindNotFound, refusal.KindOf(err))
	assert.EqualError(t, err, `session "c1" not found`)
}

// A method whose signature has no error must not make a host that cannot be
// reached look healthy.
func TestAFailedCallShowsInTheMethodsWithoutAnError(t *testing.T) {
	t.Parallel()
	client := NewClient(zerolog.Nop(), func(context.Context, string, []byte) ([]byte, error) {
		return nil, errors.New("ssh: connect to host box: connection refused")
	})
	assert.Contains(t, client.RootProblem(t.Context()), "connection refused")
	assert.Contains(t, client.SkillLibrary(t.Context()).Problem, "connection refused")
	assert.Empty(t, client.Presets(t.Context()))
}

func TestServeRefusesAnUnknownMethod(t *testing.T) {
	t.Parallel()
	_, err := Serve(t.Context(), &recording{}, "Nope", nil)
	assert.Equal(t, ops.KindInvalid, refusal.KindOf(err))
}

// recording is a chats.Backend that records each call's arguments and
// answers a fixed, non-zero value of each result type.
type recording struct {
	args []any
	err  error
}

func (r *recording) record(args ...any) { r.args = append(r.args, args...) }

var (
	sampleSession   = chats.SessionView{ID: "c1", Workspace: "demo", Name: "Chat", Agent: "claude", Slug: "agentws-1", TerminalID: "agentws-1", PinnedAt: 7}
	sampleWorkspace = chats.WorkspaceView{Dir: "demo", Name: "Demo", Command: "claude", MCPs: []string{"hive-drive"}, Skills: []string{}, Schedules: []chats.ScheduleView{}}
	sampleSchedule  = chats.ScheduleView{Workspace: "demo", ID: "daily", Cron: "0 9 * * *", Prompt: "go", OnMissed: "skip"}
	sampleRun       = chats.RunView{ID: 3, ScheduleID: "daily", Status: "launched"}
)

func (r *recording) RootProblem(context.Context) string { return "no root" }

func (r *recording) List(context.Context) ([]chats.WorkspaceView, error) {
	return []chats.WorkspaceView{sampleWorkspace}, r.err
}

func (r *recording) Open(_ context.Context, dir string) (chats.OpenResult, error) {
	r.record(dir)
	return chats.OpenResult{Workspace: sampleWorkspace, Sessions: []chats.SessionView{sampleSession}, MissingMCPs: []string{"gh"}}, r.err
}

func (r *recording) Presets(context.Context) []agentws.Preset {
	return []agentws.Preset{{ID: "claude-ask", Agent: "claude", Label: "Claude"}}
}

func (r *recording) CreateWorkspace(_ context.Context, req chats.WorkspaceEdit) (chats.WorkspaceView, error) {
	r.record(req)
	return sampleWorkspace, r.err
}

func (r *recording) UpdateWorkspace(_ context.Context, req chats.WorkspaceEdit) (chats.WorkspaceView, error) {
	r.record(req)
	return sampleWorkspace, r.err
}

func (r *recording) DeleteWorkspace(_ context.Context, dir string) error {
	r.record(dir)
	return r.err
}

func (r *recording) EditPaths(_ context.Context, dir string) (chats.EditPaths, error) {
	r.record(dir)
	return chats.EditPaths{Workspace: "/w/demo", SkillLibrary: "/w/skills.yml", SharedSkills: "/w/skills"}, r.err
}

func (r *recording) MCPCatalogue(context.Context) []chats.MCPCatalogueItem {
	return []chats.MCPCatalogueItem{{ID: "gh", Title: "GitHub", Transport: "stdio", Command: "gh-mcp"}}
}

func (r *recording) ImportMCPServers(_ context.Context, raw string) ([]string, error) {
	r.record(raw)
	return []string{"gh"}, r.err
}

func (r *recording) RemoveMCPServer(_ context.Context, id string) error {
	r.record(id)
	return r.err
}

func (r *recording) SkillLibrary(context.Context) chats.SkillLibrary {
	return chats.SkillLibrary{
		Packages: []chats.SkillPackageItem{{Name: "core", Members: []chats.SkillPackageMember{{Slug: "review", Shipped: true}}}},
		Names:    []chats.SkillNameItem{{Slug: "review", Shipped: true, SelectedBy: []string{"core"}}},
		Problem:  "skills.yml: bad",
	}
}

func (r *recording) Sessions(_ context.Context, dir string) ([]chats.SessionView, error) {
	r.record(dir)
	return []chats.SessionView{sampleSession}, r.err
}

func (r *recording) AllSessions(context.Context) ([]chats.SessionView, error) {
	return []chats.SessionView{sampleSession}, r.err
}

func (r *recording) ListChats(_ context.Context, workspace string) ([]chats.SessionView, error) {
	r.record(workspace)
	return []chats.SessionView{sampleSession}, r.err
}

func (r *recording) Chat(_ context.Context, id string) (chats.SessionView, error) {
	r.record(id)
	return sampleSession, r.err
}

func (r *recording) CreateChat(_ context.Context, req chats.CreateChat) (chats.SessionView, error) {
	r.record(req)
	return sampleSession, r.err
}

func (r *recording) StartSession(_ context.Context, req chats.StartSession) (chats.SessionView, error) {
	r.record(req)
	return sampleSession, r.err
}

func (r *recording) ResumeSession(_ context.Context, id string) (chats.SessionView, error) {
	r.record(id)
	return sampleSession, r.err
}

func (r *recording) SessionLive(_ context.Context, id string) (bool, error) {
	r.record(id)
	return true, r.err
}

func (r *recording) CloseSession(_ context.Context, id string) (bool, error) {
	r.record(id)
	return true, r.err
}

func (r *recording) RenameSession(_ context.Context, id, name string) (chats.SessionView, error) {
	r.record(id, name)
	return sampleSession, r.err
}

func (r *recording) DeleteSession(_ context.Context, id string) error {
	r.record(id)
	return r.err
}

func (r *recording) PinChat(_ context.Context, id string, pinned bool) (chats.SessionView, error) {
	r.record(id, pinned)
	return sampleSession, r.err
}

func (r *recording) PutSchedule(_ context.Context, dir string, patch chats.SchedulePatch) (chats.ScheduleView, error) {
	r.record(dir, patch)
	return sampleSchedule, r.err
}

func (r *recording) RemoveSchedule(_ context.Context, dir, id string) error {
	r.record(dir, id)
	return r.err
}

func (r *recording) ScheduleList(_ context.Context, workspace string) ([]chats.ScheduleView, error) {
	r.record(workspace)
	return []chats.ScheduleView{sampleSchedule}, r.err
}

func (r *recording) ScheduleRunNow(_ context.Context, workspace, id string) (chats.RunView, error) {
	r.record(workspace, id)
	return sampleRun, r.err
}

func (r *recording) ScheduleRuns(_ context.Context, workspace, id string, limit int) ([]chats.RunView, error) {
	r.record(workspace, id, limit)
	return []chats.RunView{sampleRun}, r.err
}

func (r *recording) SchedulePreview(_ context.Context, req chats.PreviewRequest) (chats.PreviewView, error) {
	r.record(req)
	return chats.PreviewView{Next: []int64{1}, Prompt: "go"}, r.err
}
