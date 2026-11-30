package chats

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/chats/mcpcatalog"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/ops"
)

func TestStartSessionUsesTheResolvedWorkspaceSnapshot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	capture := filepath.Join(t.TempDir(), "prompt")
	agent := filepath.Join(t.TempDir(), "codex")
	require.NoError(t, os.WriteFile(agent, []byte("#!/bin/sh\nprintf '%s' \"$2\" > "+capture+"\nexec cat\n"), 0o755))
	writeAgentWorkspaceManifest(t, root, "demo", agentWorkspaceYAML("Demo", agent, ""))
	svc := newTestService(t, root)

	_, err := svc.StartSession(t.Context(), StartSession{
		Workspace: "demo", Name: "current", Prompt: "do not drop this", Detached: true,
	})
	require.ErrorContains(t, err, "does not pass a prompt")

	resolved := agentws.Workspace{Dir: "demo", Name: "Demo", Command: agent + agentws.PromptTail}
	started, err := svc.startSession(t.Context(), resolved, StartSession{
		Workspace: "demo", Name: "resolved", Prompt: "keep this prompt", Detached: true,
	})
	require.NoError(t, err)
	assert.Equal(t, "demo", started.Workspace)
	require.Eventually(t, func() bool {
		got, readErr := os.ReadFile(capture)
		return readErr == nil && string(got) == "keep this prompt"
	}, 10*time.Second, 10*time.Millisecond)
}

// The record is written before tmux is asked for anything, so a launch that
// fails there leaves a record for a chat that does not exist. A launch from a
// window keeps it, because the row is what the user retries from. A detached
// one does not: a schedule firing every minute against a reached cap would add
// a dead row a minute.
func TestDetachedLaunchThatNeverStartedLeavesNoRecord(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	agentCmd := fakeAgentBinary(t, "claude", "cat")
	writeAgentWorkspaceManifest(t, root, "demo", agentWorkspaceYAML("Demo", agentCmd, ""))
	svc := newTestService(t, root)

	// tmux refuses a session name it already holds, which is how a launch is
	// made to fail after its record exists.
	launchBlocked := func(name, terminalID string, detached bool) {
		rec, err := svc.sessions.Create(t.Context(), stores.AgentSessionCreate{
			Workspace: "demo", Name: name, Agent: "claude", TerminalID: terminalID,
		})
		require.NoError(t, err)
		require.NoError(t, svc.server.Run("new-session", "-d", "-s", SessionName(rec)))

		_, err = svc.launchTerminal(t.Context(), rec, terminalLaunch{dir: root, line: agentCmd, detached: detached})
		require.Error(t, err)
	}

	launchBlocked("scheduled", "blocked1", true)
	records, err := svc.sessions.List(t.Context(), "demo")
	require.NoError(t, err)
	assert.Empty(t, records, "a scheduled launch that never started must not leave a row the sidebar lists")

	launchBlocked("by hand", "blocked2", false)
	records, err = svc.sessions.List(t.Context(), "demo")
	require.NoError(t, err)
	assert.Len(t, records, 1, "a launch the user made keeps its record to retry from")
}

func TestLiveChatCapRefusesALaunchPastIt(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeAgentWorkspaceManifest(t, root, "demo", agentWorkspaceYAML("Demo", fakeAgentBinary(t, "claude", "cat"), ""))
	svc := newTestService(t, root)

	for i := range MaxLiveChats {
		_, err := svc.StartSession(t.Context(), StartSession{Workspace: "demo", Name: fmt.Sprint("chat ", i), Detached: true})
		require.NoError(t, err)
	}
	require.Equal(t, MaxLiveChats, liveChats(t, svc))

	_, err := svc.StartSession(t.Context(), StartSession{Workspace: "demo", Name: "one too many", Detached: true})
	require.Error(t, err)
	assert.Equal(t, ops.KindConflict, KindOf(err))
	assert.Equal(t, MaxLiveChats, liveChats(t, svc))
	records, err := svc.Records(t.Context(), "demo")
	require.NoError(t, err)
	assert.Len(t, records, MaxLiveChats, "the refused detached launch leaves no record")
}

// ResumeSession never attaches. It reports a live chat as running, and
// relaunches a dead one, which is then running too: the host attaches after.
func TestResumeReportsALiveChatAndRelaunchesADeadOne(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	agent := fakeAgentBinary(t, "claude", "cat")
	writeAgentWorkspaceManifest(t, root, "demo", agentWorkspaceYAML("Demo", resumableCommand(agent), ""))
	svc := newTestService(t, root)

	started, err := svc.StartSession(t.Context(), StartSession{Workspace: "demo", Name: "s1", Detached: true})
	require.NoError(t, err)
	assert.Empty(t, started.TerminalID, "the service never attaches")

	live, err := svc.ResumeSession(t.Context(), started.ID)
	require.NoError(t, err)
	assert.Equal(t, started.Slug, live.TerminalID)
	assert.True(t, live.ResumeAttempted)
	assert.Empty(t, live.WindowID)

	closed, err := svc.CloseSession(t.Context(), started.ID)
	require.NoError(t, err)
	require.True(t, closed)

	relaunched, err := svc.ResumeSession(t.Context(), started.ID)
	require.NoError(t, err)
	assert.Equal(t, started.Slug, relaunched.TerminalID, "a relaunched chat is running")
	assert.Empty(t, relaunched.WindowID)
	assert.False(t, relaunched.ExitedEarly)
	alive, err := svc.SessionLive(t.Context(), started.ID)
	require.NoError(t, err)
	assert.True(t, alive)
}

func TestEndOwnSessionDeletesTheChatAfterTheDelay(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeAgentWorkspaceManifest(t, root, "demo", agentWorkspaceYAML("Demo", fakeAgentBinary(t, "claude", "cat"), ""))
	svc := newTestService(t, root, func(d *Deps) { d.EndDelay = FixedSessionEndDelay(50 * time.Millisecond) })

	_, err := svc.EndOwnSession(t.Context(), "not-a-token")
	assert.Equal(t, ops.KindUnauthenticated, KindOf(err))
	_, err = svc.EndOwnSession(t.Context(), " ")
	assert.Equal(t, ops.KindUnauthenticated, KindOf(err))

	started, err := svc.StartSession(t.Context(), StartSession{Workspace: "demo", Name: "s1", Detached: true})
	require.NoError(t, err)
	rec, err := svc.Get(t.Context(), started.ID)
	require.NoError(t, err)

	ending, err := svc.EndOwnSession(t.Context(), rec.EndToken)
	require.NoError(t, err)
	assert.Equal(t, started.ID, ending.Session.ID)
	require.Eventually(t, func() bool {
		_, err := svc.Get(t.Context(), started.ID)
		return KindOf(err) == ops.KindNotFound
	}, 10*time.Second, 10*time.Millisecond)
	assert.Equal(t, 0, liveChats(t, svc))
}

// A chat gets its end token, and the directory of the host's hive comes
// first in its PATH, so `hive chat end` runs the host's own binary.
func TestLaunchHandsTheChatItsTokenAndPutsTheHostsHiveFirst(t *testing.T) {
	t.Parallel()
	for name, hive := range map[string]string{"known": "/opt/hive bin/hive", "unknown": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			envFile := filepath.Join(t.TempDir(), "env")
			agent := fakeAgentBinary(t, "claude", `sh -c 'env > "$0.tmp" && mv "$0.tmp" "$0"; exec cat' `+envFile)
			writeAgentWorkspaceManifest(t, root, "demo", agentWorkspaceYAML("Demo", agent, ""))
			svc := newTestService(t, root, func(d *Deps) {
				d.HiveBin = func(context.Context) string { return hive }
			})

			started, err := svc.StartSession(t.Context(), StartSession{Workspace: "demo", Name: "s1", Detached: true})
			require.NoError(t, err)
			rec, err := svc.Get(t.Context(), started.ID)
			require.NoError(t, err)

			var env string
			require.Eventually(t, func() bool {
				data, err := os.ReadFile(envFile)
				env = string(data)
				return err == nil && strings.Contains(env, "HIVE_AGENT_SESSION=")
			}, 10*time.Second, 10*time.Millisecond)
			assert.Contains(t, env, "HIVE_AGENT_SESSION="+rec.ID+"\n")
			assert.Contains(t, env, "HIVE_AGENT_SESSION_TOKEN="+rec.EndToken+"\n")
			assert.NotContains(t, env, "HIVE_AGENT_SESSION_END_URL=")
			if hive == "" {
				assert.NotRegexp(t, `(?m)^PATH=/opt/hive bin:`, env)
			} else {
				assert.Regexp(t, `(?m)^PATH=/opt/hive bin:`, env)
			}
		})
	}
}

type fakeCatalogue func(entries []agentws.CatalogueEntry) []agentws.CatalogueEntry

func (f fakeCatalogue) Resolve(_ context.Context, entries []agentws.CatalogueEntry) []agentws.CatalogueEntry {
	return f(entries)
}

func TestCatalogueTakesTheHostsAddressForTheEntriesItServes(t *testing.T) {
	t.Parallel()
	svc := newTestService(t, t.TempDir(), func(d *Deps) {
		d.Catalogue = fakeCatalogue(func(entries []agentws.CatalogueEntry) []agentws.CatalogueEntry {
			for i, entry := range entries {
				if entry.ID == "hive-desktop" {
					entries[i].Server = mcpcatalog.Server{Transport: mcpcatalog.TransportHttp, URL: "http://host/mcp"}
				}
			}
			return entries
		})
	})

	items := map[string]MCPCatalogueItem{}
	for _, item := range svc.MCPCatalogue(t.Context()) {
		items[item.ID] = item
	}
	require.Contains(t, items, "hive-desktop")
	assert.Equal(t, "http://host/mcp", items["hive-desktop"].Command)
}
