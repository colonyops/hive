package daemon_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/chats"
	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
)

// These calls start no chat: the daemon's chats run on the default tmux
// server, which a unit test must not reach.
func TestChatCallServesTheHostedChats(t *testing.T) {
	t.Parallel()
	client := pipelineDaemon(t, true, nil)
	require.Eventually(t, func() bool { return hosting(t, client) }, 10*time.Second, 50*time.Millisecond)
	backend := client.Chats()

	created, err := backend.CreateWorkspace(t.Context(), chats.WorkspaceEdit{Dir: "demo", Name: "Demo", Command: "claude" + agentws.PromptTail})
	require.NoError(t, err)
	assert.Equal(t, "demo", created.Dir)

	added, err := backend.ImportMCPServers(t.Context(), `{"mcpServers": {"paperless": {"command": "uvx", "args": ["paperless-mcp"]}}}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"paperless"}, added)
	assert.True(t, catalogued(t, backend, "paperless"))

	updated, err := backend.UpdateWorkspace(t.Context(), chats.WorkspaceEdit{
		Dir: "demo", Name: "Renamed", Command: "claude" + agentws.PromptTail, MCPs: []string{"paperless"},
		Schedules: []chats.ScheduleEdit{{ID: "daily", Cron: "0 9 * * *", Prompt: "check in"}},
	})
	require.NoError(t, err)
	assert.Equal(t, "Renamed", updated.Name)
	assert.Equal(t, []string{"paperless"}, updated.MCPs)

	scheduled, err := backend.ScheduleList(t.Context(), "demo")
	require.NoError(t, err)
	require.Len(t, scheduled, 1)
	assert.Equal(t, "daily", scheduled[0].ID)

	opened, err := backend.Open(t.Context(), "demo")
	require.NoError(t, err)
	assert.Equal(t, "Renamed", opened.Workspace.Name)

	paths, err := backend.EditPaths(t.Context(), "demo")
	require.NoError(t, err)
	assert.DirExists(t, paths.Workspace)
	assert.FileExists(t, paths.SkillLibrary)

	_, err = backend.RenameSession(t.Context(), "no-such-chat", "x")
	assert.Equal(t, ops.KindNotFound, refusal.KindOf(err), "a refusal keeps its kind across the socket")

	require.NoError(t, backend.RemoveMCPServer(t.Context(), "paperless"))
	assert.False(t, catalogued(t, backend, "paperless"))
	require.NoError(t, backend.DeleteWorkspace(t.Context(), "demo"))
	listed, err := backend.List(t.Context())
	require.NoError(t, err)
	for _, w := range listed {
		assert.NotEqual(t, "demo", w.Dir, "the workspace is deleted")
	}
}

func catalogued(t *testing.T, backend chats.Backend, id string) bool {
	t.Helper()
	for _, item := range backend.MCPCatalogue(t.Context()) {
		if item.ID == id {
			return true
		}
	}
	return false
}

func TestChatCallRefusesWhileTheDaemonHostsNoChats(t *testing.T) {
	t.Parallel()
	client := pipelineDaemon(t, false, nil)

	_, err := client.Chats().List(t.Context())
	assert.Equal(t, ops.KindUnavailable, refusal.KindOf(err))
	assert.ErrorContains(t, err, "experimental.daemon off")
}
