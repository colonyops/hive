package chats

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/pipeline/configmigrate"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
	"github.com/colonyops/hive/internal/hive/pipeline/store/queries"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	tmuxcc "github.com/colonyops/hive/internal/platform/tmux/control"
	"github.com/colonyops/hive/internal/platform/tmuxtest"
)

// testExitWindow is for a test that expects a chat to exit early: the wait
// ends at the exit, and the exit must land inside it on a loaded machine.
const testExitWindow = 10 * time.Second

type testService struct {
	*Service
	server *tmuxtest.Server
	stores *stores.Stores
}

// newTestService builds the service over root with a tmuxcc.Manager on a
// private tmux server, a real database and no shipped skills.
func newTestService(t *testing.T, root string, opts ...func(*Deps)) *testService {
	t.Helper()
	server := tmuxtest.New(t)
	manager := tmuxcc.NewManager(t.Context(), tmuxcc.ManagerOptions{Logger: zerolog.Nop(), Runner: server})
	t.Cleanup(func() { _ = manager.Stop(context.WithoutCancel(t.Context())) })

	st := stores.New(queries.OpenForTest(t), stores.Options{})
	store := agentws.NewStore(root)
	require.NoError(t, store.Reload())

	deps := Deps{
		Store:           store,
		Terminals:       manager,
		Stores:          st,
		ProfileCommands: func() map[string]string { return nil },
		Events:          events.New(zerolog.Nop()),
		Logger:          zerolog.Nop(),
	}
	for _, opt := range opts {
		opt(&deps)
	}
	return &testService{Service: New(deps), server: server, stores: st}
}

func withEarlyExitWindow(window time.Duration) func(*Deps) {
	return func(d *Deps) { d.EarlyExitWindow = window }
}

func liveChats(t *testing.T, svc *testService) int {
	t.Helper()
	names, err := svc.terminals.SessionNames(t.Context(), SessionPrefix)
	require.NoError(t, err)
	return len(names)
}

func writeAgentWorkspaceManifest(t *testing.T, root, dir, body string) string {
	t.Helper()
	wsDir := filepath.Join(root, dir)
	require.NoError(t, os.MkdirAll(wsDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(wsDir, "agent-workspace.yaml"), []byte(body), 0o600))
	return wsDir
}

// agentWorkspaceYAML is a current-version manifest whose command is exactly
// the given launch line.
func agentWorkspaceYAML(name, command, extra string) string {
	return fmt.Sprintf("version: %d\nname: %s\ncommand: %s\n%s",
		configmigrate.AgentWorkspaceSet.Current, name, command, extra)
}

// fakeAgentBinary writes a script that ignores its arguments and execs body.
// Its file name is the agent it stands in for, because AgentFor reads the
// command's first word.
func fakeAgentBinary(t *testing.T, agent, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), agent)
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\nexec "+body+"\n"), 0o755))
	return path
}

// resumableCommand distinguishes a resume from a fresh launch, the way the
// shipped claude presets do.
func resumableCommand(binary string) string {
	return binary + " {{ if .Resume }}--resume{{ else }}--session-id{{ end }} {{ .SessionID }}"
}
