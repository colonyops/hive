package daemon_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/daemon"
	"github.com/colonyops/hive/internal/hive/daemon/daemontest"
	"github.com/colonyops/hive/internal/hive/daemon/wire"
	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/hivetest"
	"github.com/colonyops/hive/internal/hive/pipeline"
	"github.com/colonyops/hive/internal/hive/pipeline/settings"
	"github.com/colonyops/hive/internal/platform/desktopendpoint"
)

// pipelineDaemon runs a daemon that may host the pipeline, with the desktop
// paths in temp dirs and the feed mock mode, so no keychain or producer runs.
// before runs with the daemon's data dir before the daemon starts.
func pipelineDaemon(t *testing.T, host bool, before func(dataDir string)) *daemonclient.Client {
	t.Helper()
	configDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(configDir, "settings.yaml"),
		[]byte("development:\n  mocks:\n    mode: feed\n"), 0o600))
	socket := daemontest.Socket(t, hivetest.Mux{}, func(o *daemon.Options) {
		dataDir := o.Config.DataDir
		env := map[string]string{settings.EnvDataDir: dataDir, settings.EnvConfigDir: configDir}
		o.HostPipeline = host
		o.OwnershipCheckInterval = 50 * time.Millisecond
		o.PipelineEnv = func(name string) string { return env[name] }
		if before != nil {
			before(dataDir)
		}
	})
	return daemonclient.New(daemonclient.Options{Dialer: daemonclient.UnixDialer(socket), Logger: zerolog.Nop(), CheckProtocol: true, ClientVersion: "test"})
}

func hosting(t *testing.T, client *daemonclient.Client) bool {
	t.Helper()
	info, err := client.Hello(t.Context())
	require.NoError(t, err)
	return info.Has(wire.CapabilityPipeline) && info.Has(wire.CapabilityChats)
}

func inboxList(t *testing.T, client *daemonclient.Client) (string, bool) {
	t.Helper()
	res, err := client.CallEngine(t.Context(), daemonclient.EngineCall{Tool: "inbox_list", Args: map[string]any{}, Read: true})
	require.NoError(t, err)
	return toolText(res), res.IsError
}

func TestDaemonHostsThePipelineWhenTheLockIsFree(t *testing.T) {
	t.Parallel()
	client := pipelineDaemon(t, true, nil)

	require.Eventually(t, func() bool { return hosting(t, client) }, 10*time.Second, 50*time.Millisecond)
	text, refused := inboxList(t, client)
	assert.False(t, refused, text)

	require.NoError(t, client.Reload(t.Context(), wire.ReloadCredentials))
	require.NoError(t, client.Reload(t.Context(), wire.ReloadPipeline))
}

func TestDaemonWithoutTheGateHostsNothing(t *testing.T) {
	t.Parallel()
	client := pipelineDaemon(t, false, nil)

	assert.False(t, hosting(t, client))
	text, refused := inboxList(t, client)
	assert.True(t, refused)
	assert.Contains(t, text, "does not serve the inbox")
	require.Error(t, client.Reload(t.Context(), wire.ReloadCredentials))
}

func TestDaemonTakesThePipelineWhenTheOwnerLetsGo(t *testing.T) {
	t.Parallel()
	var lock *pipeline.Lock
	client := pipelineDaemon(t, true, func(dataDir string) {
		var err error
		lock, err = pipeline.AcquireLock(t.Context(), filepath.Join(dataDir, "desktop"))
		require.NoError(t, err)
	})

	// Several ticks pass while another process owns the pipeline.
	time.Sleep(300 * time.Millisecond)
	assert.False(t, hosting(t, client))
	text, refused := inboxList(t, client)
	assert.True(t, refused)
	assert.Contains(t, text, "does not host the inbox pipeline")
	require.Error(t, client.Reload(t.Context(), wire.ReloadCredentials))

	require.NoError(t, lock.Release())
	require.Eventually(t, func() bool { return hosting(t, client) }, 10*time.Second, 50*time.Millisecond)
}

// A desktop from before the pipeline lock runs its pipeline without it, so
// the daemon must not start a second one beside it.
func TestDaemonLeavesThePipelineToADesktopWithoutTheLock(t *testing.T) {
	t.Parallel()
	var dir string
	client := pipelineDaemon(t, true, func(dataDir string) {
		dir = dataDir
		require.NoError(t, desktopendpoint.Write(dataDir, desktopendpoint.Endpoint{URL: "http://127.0.0.1:1", PID: os.Getpid()}))
	})

	time.Sleep(300 * time.Millisecond)
	assert.False(t, hosting(t, client))

	require.NoError(t, desktopendpoint.Write(dir, desktopendpoint.Endpoint{URL: "http://127.0.0.1:1", PID: os.Getpid(), Pipeline: desktopendpoint.PipelineOwner}))
	require.Eventually(t, func() bool { return hosting(t, client) }, 10*time.Second, 50*time.Millisecond)
}
