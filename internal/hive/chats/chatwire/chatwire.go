// Package chatwire carries chats.Backend over one RPC: a method name and the
// JSON of its request. Serve and Client read the same table, so the two
// sides of the wire cannot disagree on a method's shape.
package chatwire

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/hive/chats"
	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
)

type none struct{}

type dirIn struct {
	Dir string `json:"dir"`
}

type idIn struct {
	ID string `json:"id"`
}

type renameIn struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type pinIn struct {
	ID     string `json:"id"`
	Pinned bool   `json:"pinned"`
}

type rawIn struct {
	Raw string `json:"raw"`
}

type putScheduleIn struct {
	Dir   string              `json:"dir"`
	Patch chats.SchedulePatch `json:"patch"`
}

type scheduleIn struct {
	Workspace string `json:"workspace"`
	ID        string `json:"id"`
}

type scheduleRunsIn struct {
	Workspace string `json:"workspace"`
	ID        string `json:"id"`
	Limit     int    `json:"limit"`
}

type method func(ctx context.Context, b chats.Backend, input []byte) (any, error)

func def[In, Out any](f func(context.Context, chats.Backend, In) (Out, error)) method {
	return func(ctx context.Context, b chats.Backend, input []byte) (any, error) {
		var in In
		if len(input) > 0 {
			if err := json.Unmarshal(input, &in); err != nil {
				return nil, refusal.Wrap(err, ops.KindInvalid, "decode the request")
			}
		}
		return f(ctx, b, in)
	}
}

// done adapts a method that answers only an error.
func done[In any](f func(context.Context, chats.Backend, In) error) method {
	return def(func(ctx context.Context, b chats.Backend, in In) (none, error) { return none{}, f(ctx, b, in) })
}

// always adapts a method that cannot fail.
func always[Out any](f func(chats.Backend, context.Context) Out) method {
	return def(func(ctx context.Context, b chats.Backend, _ none) (Out, error) { return f(b, ctx), nil })
}

// methods is keyed by the chats.Backend method name.
var methods = map[string]method{
	"RootProblem": always(chats.Backend.RootProblem),
	"List":        def(func(ctx context.Context, b chats.Backend, _ none) ([]chats.WorkspaceView, error) { return b.List(ctx) }),
	"Open": def(func(ctx context.Context, b chats.Backend, in dirIn) (chats.OpenResult, error) {
		return b.Open(ctx, in.Dir)
	}),
	"Presets": always(chats.Backend.Presets),
	"CreateWorkspace": def(func(ctx context.Context, b chats.Backend, in chats.WorkspaceEdit) (chats.WorkspaceView, error) {
		return b.CreateWorkspace(ctx, in)
	}),
	"UpdateWorkspace": def(func(ctx context.Context, b chats.Backend, in chats.WorkspaceEdit) (chats.WorkspaceView, error) {
		return b.UpdateWorkspace(ctx, in)
	}),
	"DeleteWorkspace": done(func(ctx context.Context, b chats.Backend, in dirIn) error { return b.DeleteWorkspace(ctx, in.Dir) }),
	"EditPaths": def(func(ctx context.Context, b chats.Backend, in dirIn) (chats.EditPaths, error) {
		return b.EditPaths(ctx, in.Dir)
	}),

	"MCPCatalogue": always(chats.Backend.MCPCatalogue),
	"ImportMCPServers": def(func(ctx context.Context, b chats.Backend, in rawIn) ([]string, error) {
		return b.ImportMCPServers(ctx, in.Raw)
	}),
	"RemoveMCPServer": done(func(ctx context.Context, b chats.Backend, in idIn) error { return b.RemoveMCPServer(ctx, in.ID) }),
	"SkillLibrary":    always(chats.Backend.SkillLibrary),

	"Sessions": def(func(ctx context.Context, b chats.Backend, in dirIn) ([]chats.SessionView, error) {
		return b.Sessions(ctx, in.Dir)
	}),
	"AllSessions": def(func(ctx context.Context, b chats.Backend, _ none) ([]chats.SessionView, error) {
		return b.AllSessions(ctx)
	}),
	"ListChats": def(func(ctx context.Context, b chats.Backend, in dirIn) ([]chats.SessionView, error) {
		return b.ListChats(ctx, in.Dir)
	}),
	"Chat": def(func(ctx context.Context, b chats.Backend, in idIn) (chats.SessionView, error) {
		return b.Chat(ctx, in.ID)
	}),
	"CreateChat": def(func(ctx context.Context, b chats.Backend, in chats.CreateChat) (chats.SessionView, error) {
		return b.CreateChat(ctx, in)
	}),
	"StartSession": def(func(ctx context.Context, b chats.Backend, in chats.StartSession) (chats.SessionView, error) {
		return b.StartSession(ctx, in)
	}),
	"ResumeSession": def(func(ctx context.Context, b chats.Backend, in idIn) (chats.SessionView, error) {
		return b.ResumeSession(ctx, in.ID)
	}),
	"SessionLive":  def(func(ctx context.Context, b chats.Backend, in idIn) (bool, error) { return b.SessionLive(ctx, in.ID) }),
	"CloseSession": def(func(ctx context.Context, b chats.Backend, in idIn) (bool, error) { return b.CloseSession(ctx, in.ID) }),
	"RenameSession": def(func(ctx context.Context, b chats.Backend, in renameIn) (chats.SessionView, error) {
		return b.RenameSession(ctx, in.ID, in.Name)
	}),
	"DeleteSession": done(func(ctx context.Context, b chats.Backend, in idIn) error { return b.DeleteSession(ctx, in.ID) }),
	"PinChat": def(func(ctx context.Context, b chats.Backend, in pinIn) (chats.SessionView, error) {
		return b.PinChat(ctx, in.ID, in.Pinned)
	}),

	"PutSchedule": def(func(ctx context.Context, b chats.Backend, in putScheduleIn) (chats.ScheduleView, error) {
		return b.PutSchedule(ctx, in.Dir, in.Patch)
	}),
	"RemoveSchedule": done(func(ctx context.Context, b chats.Backend, in scheduleIn) error {
		return b.RemoveSchedule(ctx, in.Workspace, in.ID)
	}),
	"ScheduleList": def(func(ctx context.Context, b chats.Backend, in dirIn) ([]chats.ScheduleView, error) {
		return b.ScheduleList(ctx, in.Dir)
	}),
	"ScheduleRunNow": def(func(ctx context.Context, b chats.Backend, in scheduleIn) (chats.RunView, error) {
		return b.ScheduleRunNow(ctx, in.Workspace, in.ID)
	}),
	"ScheduleRuns": def(func(ctx context.Context, b chats.Backend, in scheduleRunsIn) ([]chats.RunView, error) {
		return b.ScheduleRuns(ctx, in.Workspace, in.ID, in.Limit)
	}),
	"SchedulePreview": def(func(ctx context.Context, b chats.Backend, in chats.PreviewRequest) (chats.PreviewView, error) {
		return b.SchedulePreview(ctx, in)
	}),
}

// Serve runs one method on b and answers the JSON of its result. A refusal
// from b comes back as it is, for the caller to carry over the wire.
func Serve(ctx context.Context, b chats.Backend, name string, input []byte) ([]byte, error) {
	m, ok := methods[name]
	if !ok {
		return nil, refusal.Errorf(ops.KindInvalid, "chats has no method %q", name)
	}
	out, err := m(ctx, b, input)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("encode the %s answer: %w", name, err)
	}
	return raw, nil
}

// Caller sends one method and its request JSON, and answers the result JSON.
type Caller func(ctx context.Context, method string, input []byte) ([]byte, error)

// Client is a chats.Backend whose every call goes through call.
type Client struct {
	call   Caller
	logger zerolog.Logger
}

// NewClient logs, on logger, the failures of the methods whose signature has
// no error.
func NewClient(logger zerolog.Logger, call Caller) *Client {
	return &Client{call: call, logger: logger}
}

var _ chats.Backend = (*Client)(nil)

func invoke[In, Out any](ctx context.Context, c *Client, name string, in In) (Out, error) {
	var out Out
	raw, err := json.Marshal(in)
	if err != nil {
		return out, fmt.Errorf("encode the %s request: %w", name, err)
	}
	answer, err := c.call(ctx, name, raw)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(answer, &out); err != nil {
		return out, fmt.Errorf("decode the %s answer: %w", name, err)
	}
	return out, nil
}

// quiet is for a method whose signature has no error: a failed call answers
// the zero value and logs the failure.
func quiet[Out any](ctx context.Context, c *Client, name string) (Out, error) {
	out, err := invoke[none, Out](ctx, c, name, none{})
	if err != nil {
		c.logger.Warn().Err(err).Str("method", name).Msg("a chats call to the daemon failed")
	}
	return out, err
}

// RootProblem answers a failed call as the problem, so a host that cannot be
// reached does not read as healthy.
func (c *Client) RootProblem(ctx context.Context) string {
	problem, err := quiet[string](ctx, c, "RootProblem")
	if err != nil {
		return err.Error()
	}
	return problem
}

func (c *Client) List(ctx context.Context) ([]chats.WorkspaceView, error) {
	return invoke[none, []chats.WorkspaceView](ctx, c, "List", none{})
}

func (c *Client) Open(ctx context.Context, dir string) (chats.OpenResult, error) {
	return invoke[dirIn, chats.OpenResult](ctx, c, "Open", dirIn{Dir: dir})
}

func (c *Client) Presets(ctx context.Context) []agentws.Preset {
	presets, _ := quiet[[]agentws.Preset](ctx, c, "Presets")
	return presets
}

func (c *Client) CreateWorkspace(ctx context.Context, req chats.WorkspaceEdit) (chats.WorkspaceView, error) {
	return invoke[chats.WorkspaceEdit, chats.WorkspaceView](ctx, c, "CreateWorkspace", req)
}

func (c *Client) UpdateWorkspace(ctx context.Context, req chats.WorkspaceEdit) (chats.WorkspaceView, error) {
	return invoke[chats.WorkspaceEdit, chats.WorkspaceView](ctx, c, "UpdateWorkspace", req)
}

func (c *Client) DeleteWorkspace(ctx context.Context, dir string) error {
	_, err := invoke[dirIn, none](ctx, c, "DeleteWorkspace", dirIn{Dir: dir})
	return err
}

func (c *Client) EditPaths(ctx context.Context, dir string) (chats.EditPaths, error) {
	return invoke[dirIn, chats.EditPaths](ctx, c, "EditPaths", dirIn{Dir: dir})
}

func (c *Client) MCPCatalogue(ctx context.Context) []chats.MCPCatalogueItem {
	items, _ := quiet[[]chats.MCPCatalogueItem](ctx, c, "MCPCatalogue")
	return items
}

func (c *Client) ImportMCPServers(ctx context.Context, raw string) ([]string, error) {
	return invoke[rawIn, []string](ctx, c, "ImportMCPServers", rawIn{Raw: raw})
}

func (c *Client) RemoveMCPServer(ctx context.Context, id string) error {
	_, err := invoke[idIn, none](ctx, c, "RemoveMCPServer", idIn{ID: id})
	return err
}

// SkillLibrary answers a failed call as the library's problem.
func (c *Client) SkillLibrary(ctx context.Context) chats.SkillLibrary {
	library, err := quiet[chats.SkillLibrary](ctx, c, "SkillLibrary")
	if err != nil {
		library.Problem = err.Error()
	}
	return library
}

func (c *Client) Sessions(ctx context.Context, dir string) ([]chats.SessionView, error) {
	return invoke[dirIn, []chats.SessionView](ctx, c, "Sessions", dirIn{Dir: dir})
}

func (c *Client) AllSessions(ctx context.Context) ([]chats.SessionView, error) {
	return invoke[none, []chats.SessionView](ctx, c, "AllSessions", none{})
}

func (c *Client) ListChats(ctx context.Context, workspace string) ([]chats.SessionView, error) {
	return invoke[dirIn, []chats.SessionView](ctx, c, "ListChats", dirIn{Dir: workspace})
}

func (c *Client) Chat(ctx context.Context, id string) (chats.SessionView, error) {
	return invoke[idIn, chats.SessionView](ctx, c, "Chat", idIn{ID: id})
}

func (c *Client) CreateChat(ctx context.Context, req chats.CreateChat) (chats.SessionView, error) {
	return invoke[chats.CreateChat, chats.SessionView](ctx, c, "CreateChat", req)
}

func (c *Client) StartSession(ctx context.Context, req chats.StartSession) (chats.SessionView, error) {
	return invoke[chats.StartSession, chats.SessionView](ctx, c, "StartSession", req)
}

func (c *Client) ResumeSession(ctx context.Context, id string) (chats.SessionView, error) {
	return invoke[idIn, chats.SessionView](ctx, c, "ResumeSession", idIn{ID: id})
}

func (c *Client) SessionLive(ctx context.Context, id string) (bool, error) {
	return invoke[idIn, bool](ctx, c, "SessionLive", idIn{ID: id})
}

func (c *Client) CloseSession(ctx context.Context, id string) (bool, error) {
	return invoke[idIn, bool](ctx, c, "CloseSession", idIn{ID: id})
}

func (c *Client) RenameSession(ctx context.Context, id, name string) (chats.SessionView, error) {
	return invoke[renameIn, chats.SessionView](ctx, c, "RenameSession", renameIn{ID: id, Name: name})
}

func (c *Client) DeleteSession(ctx context.Context, id string) error {
	_, err := invoke[idIn, none](ctx, c, "DeleteSession", idIn{ID: id})
	return err
}

func (c *Client) PinChat(ctx context.Context, id string, pinned bool) (chats.SessionView, error) {
	return invoke[pinIn, chats.SessionView](ctx, c, "PinChat", pinIn{ID: id, Pinned: pinned})
}

func (c *Client) PutSchedule(ctx context.Context, dir string, patch chats.SchedulePatch) (chats.ScheduleView, error) {
	return invoke[putScheduleIn, chats.ScheduleView](ctx, c, "PutSchedule", putScheduleIn{Dir: dir, Patch: patch})
}

func (c *Client) RemoveSchedule(ctx context.Context, dir, id string) error {
	_, err := invoke[scheduleIn, none](ctx, c, "RemoveSchedule", scheduleIn{Workspace: dir, ID: id})
	return err
}

func (c *Client) ScheduleList(ctx context.Context, workspace string) ([]chats.ScheduleView, error) {
	return invoke[dirIn, []chats.ScheduleView](ctx, c, "ScheduleList", dirIn{Dir: workspace})
}

func (c *Client) ScheduleRunNow(ctx context.Context, workspace, id string) (chats.RunView, error) {
	return invoke[scheduleIn, chats.RunView](ctx, c, "ScheduleRunNow", scheduleIn{Workspace: workspace, ID: id})
}

func (c *Client) ScheduleRuns(ctx context.Context, workspace, id string, limit int) ([]chats.RunView, error) {
	return invoke[scheduleRunsIn, []chats.RunView](ctx, c, "ScheduleRuns", scheduleRunsIn{Workspace: workspace, ID: id, Limit: limit})
}

func (c *Client) SchedulePreview(ctx context.Context, req chats.PreviewRequest) (chats.PreviewView, error) {
	return invoke[chats.PreviewRequest, chats.PreviewView](ctx, c, "SchedulePreview", req)
}
