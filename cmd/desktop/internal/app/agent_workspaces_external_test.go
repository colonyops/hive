package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/cmd/desktop/internal/app/agentws"
)

// externalWorkspace writes a manifest into a directory outside any root, the
// way a shared repo would carry one, and returns its resolved path.
func externalWorkspace(t *testing.T, manifest string) string {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return writeAgentWorkspaceManifest(t, parent, "hive-workspace", manifest)
}

func snapshotTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	require.NoError(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if d.IsDir() {
			files[rel+"/"] = ""
			return nil
		}
		body, err := os.ReadFile(path)
		files[rel] = string(body)
		return err
	}))
	return files
}

func addExternal(t *testing.T, svc *AgentWorkspacesService, path string) WorkspaceView {
	t.Helper()
	view, err := svc.AddExternalWorkspace(t.Context(), path)
	require.NoError(t, err)
	return view
}

func TestAddExternalWorkspaceListsIt(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := externalWorkspace(t, agentWorkspaceYAML("Shared", "claude", "mcps: [github]\n"))
	svc := newManifestOnlyService(t, root, nil)

	view := addExternal(t, svc, path)
	assert.Equal(t, agentws.ExternalID(path), view.Dir)
	assert.Equal(t, "Shared", view.Name)
	assert.Equal(t, path, view.Path)
	assert.True(t, view.External)
	assert.Equal(t, externalNotice, view.Notice)
	assert.Empty(t, view.Problem)

	listed, err := svc.List(t.Context())
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.True(t, listed[0].External)
}

func TestAddExternalWorkspaceRefusals(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	svc := newManifestOnlyService(t, root, nil)

	_, err := svc.AddExternalWorkspace(t.Context(), t.TempDir())
	assert.Equal(t, KindInvalid, KindOf(err), "a directory with no manifest: %v", err)

	_, err = svc.AddExternalWorkspace(t.Context(), filepath.Join(t.TempDir(), "missing"))
	assert.Equal(t, KindNotFound, KindOf(err), "%v", err)

	path := externalWorkspace(t, agentWorkspaceYAML("Shared", "claude", ""))
	addExternal(t, svc, path)
	_, err = svc.AddExternalWorkspace(t.Context(), path)
	assert.Equal(t, KindConflict, KindOf(err), "%v", err)

	writeAgentWorkspaceManifest(t, root, "mine", agentWorkspaceYAML("Mine", "claude", ""))
	_, err = svc.AddExternalWorkspace(t.Context(), filepath.Join(root, "mine"))
	assert.Equal(t, KindInvalid, KindOf(err), "%v", err)

	// A rooted directory named like an external id would take that id, and
	// the external workspace's chat history with it.
	_, err = svc.CreateWorkspace(t.Context(), WorkspaceEdit{Dir: agentws.ExternalID(path), Name: "Clash", Command: "claude"})
	assert.Equal(t, KindConflict, KindOf(err), "%v", err)
	assert.NoDirExists(t, filepath.Join(root, agentws.ExternalID(path)))
}

func TestExternalWorkspaceRefusesEdits(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := externalWorkspace(t, agentWorkspaceYAML("Shared", "claude"+agentws.PromptTail, ""))
	svc := newManifestOnlyService(t, root, nil)
	id := addExternal(t, svc, path).Dir
	before := snapshotTree(t, path)

	_, err := svc.UpdateWorkspace(t.Context(), WorkspaceEdit{Dir: id, Name: "Renamed", Command: "claude"})
	require.ErrorContains(t, err, "managed outside Hive")
	assert.Equal(t, KindInvalid, KindOf(err))

	cron, prompt := "@daily", "check in"
	_, err = svc.PutSchedule(t.Context(), id, SchedulePatch{ID: "daily", Cron: &cron, Prompt: &prompt})
	assert.Equal(t, KindInvalid, KindOf(err), "%v", err)

	assert.Equal(t, before, snapshotTree(t, path))
}

func TestOpenExternalWorkspaceWritesNothing(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeMCPLibrary(t, root, "version: 1\nservers:\n  demo:\n    command: \"true\"\n")
	path := externalWorkspace(t, agentWorkspaceYAML("Shared", "true", "mcps: [demo]\nskills: [nope]\ncontext: be nice\n"))
	svc := newTestAgentWorkspacesService(t, root, nil)
	id := addExternal(t, svc, path).Dir
	before := snapshotTree(t, path)

	result, err := svc.Open(t.Context(), id)
	require.NoError(t, err)
	assert.Empty(t, result.MissingMCPs)
	assert.Empty(t, result.MissingPackages)
	assert.True(t, result.Workspace.External)

	assert.Equal(t, before, snapshotTree(t, path), "Open must not generate anything into an external workspace")
}

func TestStartSessionInExternalWorkspaceRunsThere(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	capture := filepath.Join(t.TempDir(), "cwd")
	agent := filepath.Join(t.TempDir(), "codex")
	require.NoError(t, os.WriteFile(agent, []byte("#!/bin/sh\npwd -P > "+capture+"\nexec cat\n"), 0o755))
	path := externalWorkspace(t, agentWorkspaceYAML("Shared", agent, ""))
	svc := newTestAgentWorkspacesService(t, root, nil)
	id := addExternal(t, svc, path).Dir
	before := snapshotTree(t, path)

	started, err := svc.StartSession(t.Context(), StartSession{Workspace: id, Name: "s1", Detached: true})
	require.NoError(t, err)
	assert.Equal(t, id, started.Workspace)
	require.Eventually(t, func() bool {
		got, readErr := os.ReadFile(capture)
		return readErr == nil && strings.TrimSpace(string(got)) == path
	}, 10*time.Second, 10*time.Millisecond)
	assert.Equal(t, before, snapshotTree(t, path))
}

func TestDeleteExternalWorkspaceKeepsTheDirectory(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := externalWorkspace(t, agentWorkspaceYAML("Shared", "true", ""))
	svc := newTestAgentWorkspacesService(t, root, nil)
	id := addExternal(t, svc, path).Dir
	_, err := svc.StartSession(t.Context(), StartSession{Workspace: id, Name: "s1", Cols: 80, Rows: 24})
	require.NoError(t, err)
	before := snapshotTree(t, path)

	require.NoError(t, svc.DeleteWorkspace(t.Context(), id))

	assert.Equal(t, before, snapshotTree(t, path), "removing an external workspace only unregisters it")
	sessions, err := svc.sessions.List(t.Context(), id)
	require.NoError(t, err)
	assert.Empty(t, sessions)
	listed, err := svc.List(t.Context())
	require.NoError(t, err)
	assert.Empty(t, listed)
}

func TestUnreachableExternalWorkspaceRecoversOnOpen(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := externalWorkspace(t, agentWorkspaceYAML("Shared", "true", ""))
	svc := newTestAgentWorkspacesService(t, root, nil)
	id := addExternal(t, svc, path).Dir

	moved := path + ".away"
	require.NoError(t, os.Rename(path, moved))
	require.NoError(t, svc.store.Reload())
	listed, err := svc.List(t.Context())
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Contains(t, listed[0].Problem, "not reachable")
	assert.Equal(t, "Shared", listed[0].Name)

	require.NoError(t, os.Rename(moved, path))
	_, err = svc.Open(t.Context(), id)
	require.NoError(t, err, "opening rechecks a path that came back")
}

const externalScheduleYAML = "schedules:\n  - id: nightly\n    cron: \"0 2 * * *\"\n    prompt: tidy up\n"

func withLocalSettings(t *testing.T, svc *AgentWorkspacesService) *agentws.LocalSettings {
	t.Helper()
	local := agentws.NewLocalSettings(filepath.Join(t.TempDir(), "external-workspaces.json"))
	svc.store.SetLocalSettings(local)
	return local
}

func trustedService(t *testing.T, root string) (*AgentWorkspacesService, *agentws.LocalSettings) {
	t.Helper()
	svc := newManifestOnlyService(t, root, nil)
	return svc, withLocalSettings(t, svc)
}

func TestExternalSchedulesNeedAMachineOptIn(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := externalWorkspace(t, agentWorkspaceYAML("Shared", "claude"+agentws.PromptTail, externalScheduleYAML))
	svc, local := trustedService(t, root)
	view := addExternal(t, svc, path)
	assert.False(t, view.SchedulesAllowed)
	assert.Contains(t, view.Notice, "do not run on this machine")

	snapshot := scheduleWorkspaces{store: svc.store}.Snapshot()
	assert.Empty(t, snapshot.Specs, "an external schedule must not reach the scheduler before the opt-in")
	assert.NotContains(t, snapshot.Workspaces, view.Dir, "its cursors are left alone until then")

	_, err := svc.StartScheduledSession(t.Context(), StartScheduledSession{Workspace: view.Dir, ScheduleID: "nightly", Name: "nightly", Prompt: "tidy up"})
	require.ErrorContains(t, err, "not allowed on this machine")

	allowed, err := svc.AllowExternalSchedules(t.Context(), view.Dir, true)
	require.NoError(t, err)
	assert.True(t, allowed.SchedulesAllowed)
	assert.Equal(t, externalNotice, allowed.Notice)
	assert.True(t, local.SchedulesAllowed(path))
	snapshot = scheduleWorkspaces{store: svc.store}.Snapshot()
	require.Len(t, snapshot.Specs, 1)
	assert.Equal(t, view.Dir, snapshot.Specs[0].Workspace)

	stopped, err := svc.AllowExternalSchedules(t.Context(), view.Dir, false)
	require.NoError(t, err)
	assert.False(t, stopped.SchedulesAllowed)
	assert.Empty(t, scheduleWorkspaces{store: svc.store}.Snapshot().Specs)
}

func TestAllowExternalSchedulesRefusesARootedWorkspace(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeAgentWorkspaceManifest(t, root, "mine", agentWorkspaceYAML("Mine", "claude", ""))
	svc, _ := trustedService(t, root)
	require.NoError(t, svc.store.Reload())

	_, err := svc.AllowExternalSchedules(t.Context(), "mine", true)
	assert.Equal(t, KindInvalid, KindOf(err), "%v", err)
}

func TestRemovingAnExternalWorkspaceForgetsItsOptIn(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := externalWorkspace(t, agentWorkspaceYAML("Shared", "claude"+agentws.PromptTail, externalScheduleYAML))
	svc, local := trustedService(t, root)
	id := addExternal(t, svc, path).Dir
	_, err := svc.AllowExternalSchedules(t.Context(), id, true)
	require.NoError(t, err)

	require.NoError(t, svc.DeleteWorkspace(t.Context(), id))
	assert.False(t, local.SchedulesAllowed(path), "adding the directory back must ask again")
}

func TestExternalLocalCommandReplacesTheManifestCommand(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := externalWorkspace(t, agentWorkspaceYAML("Shared", "claude"+agentws.PromptTail, ""))
	svc, local := trustedService(t, root)
	id := addExternal(t, svc, path).Dir
	before := snapshotTree(t, path)

	view, err := svc.SetExternalCommand(t.Context(), id, "  pi  ")
	require.NoError(t, err)
	assert.Equal(t, "pi", view.Command, "the local command is what launches")
	assert.Equal(t, "pi", view.LocalCommand)
	assert.Equal(t, "claude"+agentws.PromptTail, view.ManifestCommand)
	assert.Equal(t, "pi", local.Command(path))
	assert.Equal(t, before, snapshotTree(t, path), "the manifest is not touched")

	_, err = svc.SetExternalCommand(t.Context(), id, "pi {{ .Nope }}")
	assert.Equal(t, KindInvalid, KindOf(err), "%v", err)

	cleared, err := svc.SetExternalCommand(t.Context(), id, "")
	require.NoError(t, err)
	assert.Equal(t, "claude"+agentws.PromptTail, cleared.Command)
	assert.Empty(t, cleared.LocalCommand)

	_, err = svc.SetExternalCommand(t.Context(), id, "pi")
	require.NoError(t, err)
	require.NoError(t, svc.DeleteWorkspace(t.Context(), id))
	assert.Empty(t, local.Command(path), "adding the directory back starts from the manifest")
}

func TestSetExternalCommandRefusesARootedWorkspace(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeAgentWorkspaceManifest(t, root, "mine", agentWorkspaceYAML("Mine", "claude", ""))
	svc, _ := trustedService(t, root)
	require.NoError(t, svc.store.Reload())

	_, err := svc.SetExternalCommand(t.Context(), "mine", "pi")
	assert.Equal(t, KindInvalid, KindOf(err), "%v", err)
}

func TestStartSessionInExternalWorkspaceUsesTheLocalCommand(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	capture := filepath.Join(t.TempDir(), "agent")
	script := func(name string) string {
		bin := filepath.Join(t.TempDir(), name)
		require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\necho "+name+" > "+capture+"\nexec cat\n"), 0o755))
		return bin
	}
	path := externalWorkspace(t, agentWorkspaceYAML("Shared", script("manifest"), ""))
	svc := newTestAgentWorkspacesService(t, root, nil)
	withLocalSettings(t, svc)
	id := addExternal(t, svc, path).Dir
	_, err := svc.SetExternalCommand(t.Context(), id, script("local"))
	require.NoError(t, err)

	_, err = svc.StartSession(t.Context(), StartSession{Workspace: id, Name: "s1", Detached: true})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		got, readErr := os.ReadFile(capture)
		return readErr == nil && strings.TrimSpace(string(got)) == "local"
	}, 10*time.Second, 10*time.Millisecond)
}

func TestExternalLocalCommandMustPassThePromptWhenTheManifestHasSchedules(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := externalWorkspace(t, agentWorkspaceYAML("Shared", "claude"+agentws.PromptTail, externalScheduleYAML))
	svc, local := trustedService(t, root)
	id := addExternal(t, svc, path).Dir
	_, err := svc.AllowExternalSchedules(t.Context(), id, true)
	require.NoError(t, err)

	_, err = svc.SetExternalCommand(t.Context(), id, "pi")
	assert.Equal(t, KindInvalid, KindOf(err), "%v", err)
	require.ErrorContains(t, err, "this workspace has schedules")
	assert.NotContains(t, err.Error(), "shipped command", "the external editor has no presets to pick")
	assert.Empty(t, local.Command(path))

	// A command set before the manifest gained schedules: the workspace
	// reports the problem and nothing reaches the scheduler.
	require.NoError(t, local.SetCommand(path, "pi"))
	view, err := svc.savedView(t.Context(), id)
	require.NoError(t, err)
	assert.Contains(t, view.Problem, "command on this machine does not pass the prompt")
	assert.Empty(t, scheduleWorkspaces{store: svc.store}.Snapshot().Specs)

	cleared, err := svc.SetExternalCommand(t.Context(), id, "")
	require.NoError(t, err, "a broken workspace can still go back to the manifest's command")
	assert.Empty(t, cleared.Problem)
}
