package app

import (
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/daemon"
	"github.com/colonyops/hive/internal/hive/daemon/daemontest"
	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/hivetest"
	"github.com/colonyops/hive/internal/hive/pipeline"
	"github.com/colonyops/hive/internal/hive/pipeline/store/queries"
	"github.com/colonyops/hive/internal/platform/desktopendpoint"
)

// claimBeside runs a daemon with experimental.daemon set to flag, asks it
// the way New does, and claims the pipeline on the daemon's state dir.
func claimBeside(t *testing.T, flag bool) *App {
	t.Helper()
	hostPipeline := daemontest.HostPipeline(t)
	var stateDir string
	socket := daemontest.Socket(t, hivetest.Mux{}, func(o *daemon.Options) {
		hostPipeline(o)
		o.Config.Experimental.Daemon = flag
		stateDir = filepath.Join(o.Config.DataDir, "desktop")
	})
	a := &App{
		logger:     zerolog.Nop(),
		hiveDaemon: daemonclient.New(daemonclient.Options{Dialer: daemonclient.UnixDialer(socket), Logger: zerolog.Nop()}),
	}
	a.joinDaemonPipeline(t.Context())

	db, err := queries.Open(t.Context(), stateDir, queries.DefaultOpenOptions())
	require.NoError(t, err)
	a.ownership, err = pipeline.Claim(t.Context(), zerolog.Nop(), stateDir, db)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = db.Close()
		_ = a.ownership.Release()
	})
	return a
}

func TestDesktopBecomesTheClientOfADaemonThatHostsThePipeline(t *testing.T) {
	t.Parallel()
	a := claimBeside(t, true)

	assert.False(t, a.OwnsPipeline())
	assert.True(t, a.PipelineClient())
	assert.Equal(t, desktopendpoint.PipelineClient, a.PipelineMode())
}

func TestDesktopOwnsThePipelineBesideADaemonThatDoesNotHostIt(t *testing.T) {
	t.Parallel()
	a := claimBeside(t, false)

	assert.True(t, a.OwnsPipeline())
	assert.False(t, a.PipelineClient())
	assert.Equal(t, desktopendpoint.PipelineOwner, a.PipelineMode())
}

func TestMockModesNeverAskTheDaemon(t *testing.T) {
	t.Parallel()
	a := &App{logger: zerolog.Nop(), mock: "feed", hiveDaemon: daemonclient.New(daemonclient.Options{
		Dialer: daemonclient.UnixDialer(filepath.Join(t.TempDir(), "none.sock")),
		Logger: zerolog.Nop(),
	})}
	a.joinDaemonPipeline(t.Context())
	assert.False(t, a.daemonPipeline.Load())
}
