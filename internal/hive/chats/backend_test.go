package chats

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
)

func TestChatAnswersOneChatsView(t *testing.T) {
	t.Parallel()
	svc := newTestService(t, t.TempDir())
	rec, err := svc.stores.AgentSessions.Create(t.Context(), stores.AgentSessionCreate{Workspace: "demo", Name: "first", Agent: "claude"})
	require.NoError(t, err)

	view, err := svc.Chat(t.Context(), rec.ID)
	require.NoError(t, err)
	assert.Equal(t, rec.ID, view.ID)
	assert.Equal(t, "first", view.Name)
	assert.Equal(t, SessionName(rec), view.Slug)
	assert.Empty(t, view.TerminalID, "nothing runs it")

	_, err = svc.Chat(t.Context(), "nope")
	assert.Equal(t, ops.KindNotFound, refusal.KindOf(err))
}

func TestEditPathsSeedsTheSkillLibraryAndRefusesAnUnknownWorkspace(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeAgentWorkspaceManifest(t, root, "demo", agentWorkspaceYAML("Demo", "claude", ""))
	svc := newTestService(t, root)
	require.NoError(t, svc.store.Reload())

	paths, err := svc.EditPaths(t.Context(), "demo")
	require.NoError(t, err)
	assert.Equal(t, EditPaths{
		Workspace:    filepath.Join(root, "demo"),
		SkillLibrary: agentws.SkillLibraryPath(root),
		SharedSkills: agentws.SharedSkillsDir(root),
	}, paths)
	assert.FileExists(t, paths.SkillLibrary)
	assert.DirExists(t, paths.SharedSkills)

	library, err := svc.EditPaths(t.Context(), "")
	require.NoError(t, err)
	assert.Empty(t, library.Workspace, "no workspace was asked for")

	_, err = svc.EditPaths(t.Context(), "missing")
	assert.Equal(t, ops.KindNotFound, refusal.KindOf(err))
	_, err = svc.EditPaths(t.Context(), "../etc")
	assert.Equal(t, ops.KindInvalid, refusal.KindOf(err))
}
