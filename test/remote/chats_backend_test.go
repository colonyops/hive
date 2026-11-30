//go:build remote

package remote

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/chats"
	"github.com/colonyops/hive/internal/hive/chats/agentws"
)

// serverWorkspace creates a workspace on s through ChatCall, as the desktop's
// form editor does, and deletes it when the test ends.
func serverWorkspace(t *testing.T, backend chats.Backend, s Server, dir string) {
	t.Helper()
	_, err := backend.CreateWorkspace(t.Context(), chats.WorkspaceEdit{Dir: dir, Name: dir, Command: "claude" + agentws.PromptTail})
	require.NoError(t, err)
	t.Cleanup(func() {
		// t.Context is done once cleanup runs.
		ctx := context.WithoutCancel(t.Context())
		views, err := backend.Sessions(ctx, dir)
		assert.NoError(t, err)
		for _, v := range views {
			assert.NoError(t, backend.DeleteSession(ctx, v.ID))
		}
		assert.NoError(t, backend.DeleteWorkspace(ctx, dir))
		s.Shell(t, `rm -rf "$(dirname "$(find "$HOME/.config/hive" -path '*/`+dir+`/agent-workspace.yaml' | head -1)")"`)
	})
}

func manifest(t *testing.T, s Server, dir string) string {
	t.Helper()
	return s.Shell(t, `cat "$(find "$HOME/.config/hive" -path '*/`+dir+`/agent-workspace.yaml' | head -1)"`).Ok(t).Stdout
}

// The desktop edits a server workspace with the form editor: its MCP servers
// from the server's catalogue, and its schedules. The server's own files show
// the edit.
func TestChatCall_EditsAServerWorkspaceAndItsCatalogue(t *testing.T) {
	backend := serverA.API(t).Chats()
	serverWorkspace(t, backend, serverA, "p9-editor")

	added, err := backend.ImportMCPServers(t.Context(), `{"mcpServers": {"p9-paperless": {"command": "uvx", "args": ["paperless-mcp"]}}}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"p9-paperless"}, added)
	t.Cleanup(func() { _ = backend.RemoveMCPServer(context.WithoutCancel(t.Context()), "p9-paperless") })

	_, err = backend.UpdateWorkspace(t.Context(), chats.WorkspaceEdit{
		Dir: "p9-editor", Name: "Edited", Command: "claude" + agentws.PromptTail, MCPs: []string{"p9-paperless"},
		Schedules: []chats.ScheduleEdit{{ID: "nightly", Cron: "0 3 * * *", Prompt: "tidy up"}},
	})
	require.NoError(t, err)

	written := manifest(t, serverA, "p9-editor")
	assert.Contains(t, written, "name: Edited")
	assert.Contains(t, written, "p9-paperless")
	assert.Contains(t, written, "nightly")

	paths, err := backend.EditPaths(t.Context(), "p9-editor")
	require.NoError(t, err)
	serverA.Shell(t, "test -d "+shellQuote(paths.Workspace)+" && test -f "+shellQuote(paths.SkillLibrary)).Ok(t)

	require.NoError(t, backend.RemoveMCPServer(t.Context(), "p9-paperless"))
	for _, item := range backend.MCPCatalogue(t.Context()) {
		assert.NotEqual(t, "p9-paperless", item.ID, "the server's catalogue lost the entry")
	}
}

// Rename and pin a server chat from the desktop and from the client's CLI;
// the server's own CLI reads both back.
func TestChatCall_RenamesAndPinsAServerChat(t *testing.T) {
	c := NewClient(t)
	backend := serverA.API(t).Chats()
	serverWorkspace(t, backend, serverA, "p9-rename")

	chat, err := backend.StartSession(t.Context(), chats.StartSession{Workspace: "p9-rename", Name: "first", Detached: true})
	require.NoError(t, err)

	renamed, err := backend.RenameSession(t.Context(), chat.ID, "second")
	require.NoError(t, err)
	assert.Equal(t, "second", renamed.Name)
	_, err = backend.PinChat(t.Context(), chat.ID, true)
	require.NoError(t, err)

	got := serverChat(t, serverA, chat.ID)
	assert.Equal(t, "second", got.Name)
	assert.Positive(t, got.PinnedAt)

	c.Hive("chat", "update", serverA.Name+":"+chat.ID, "--name", "third").Ok(t)
	assert.Equal(t, "third", serverChat(t, serverA, chat.ID).Name, "hive chat update reaches the server chat")

	view, err := backend.Chat(t.Context(), chat.ID)
	require.NoError(t, err)
	assert.Equal(t, "third", view.Name)
	assert.Equal(t, chat.Slug, view.Slug)
}

type listedChat struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	PinnedAt int64  `json:"pinnedAt"`
}

func serverChat(t *testing.T, s Server, id string) listedChat {
	t.Helper()
	listed := DecodeJSON[struct {
		Chats []listedChat `json:"chats"`
	}](t, s.Hive(t, "chat", "list").Ok(t))
	for _, chat := range listed.Chats {
		if chat.ID == id {
			return chat
		}
	}
	t.Fatalf("chat %s is not on %s", id, s.Name)
	return listedChat{}
}

// Run a server workspace's schedule from the desktop: the server launches the
// chat and records the run.
func TestChatCall_RunsAServerSchedule(t *testing.T) {
	backend := serverA.API(t).Chats()
	serverWorkspace(t, backend, serverA, "p9-schedule")

	_, err := backend.PutSchedule(t.Context(), "p9-schedule", chats.SchedulePatch{ID: "hourly", Cron: new("0 * * * *"), Prompt: new("report")})
	require.NoError(t, err)
	listed, err := backend.ScheduleList(t.Context(), "p9-schedule")
	require.NoError(t, err)
	require.Len(t, listed, 1)

	run, err := backend.ScheduleRunNow(t.Context(), "p9-schedule", "hourly")
	require.NoError(t, err)
	assert.Equal(t, "launched", run.Status, "run: %+v", run)

	require.Eventually(t, func() bool {
		runs, err := backend.ScheduleRuns(t.Context(), "p9-schedule", "hourly", 5)
		return err == nil && len(runs) == 1
	}, 10*time.Second, 200*time.Millisecond)
	sessions, err := backend.Sessions(t.Context(), "p9-schedule")
	require.NoError(t, err)
	require.NotEmpty(t, sessions, "the run launched a chat on the server")
	assert.True(t, strings.HasPrefix(sessions[0].Slug, "agentws-"))
}
