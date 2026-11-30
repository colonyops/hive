package commands

import (
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/daemon/daemontest"
	"github.com/colonyops/hive/internal/hive/daemonclient"
	"github.com/colonyops/hive/internal/hive/hivetest"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/inbox"
)

func noDesktop(t *testing.T) *DesktopClient {
	t.Helper()
	return NewDesktopClient(t.TempDir(), "", "test")
}

func TestPipelineHostsUseTheDesktopWithoutADaemon(t *testing.T) {
	t.Parallel()
	hosts := pipelineHosts(noDesktop(t), nil)

	api, err := hosts.Inbox(t.Context())
	require.NoError(t, err)
	_, err = api.InboxList(t.Context(), inbox.InboxListIn{})
	var opErr *ops.Error
	require.ErrorAs(t, err, &opErr)
	assert.Equal(t, ops.KindUnavailable, opErr.Kind)
	assert.Contains(t, opErr.Msg, "Hive Desktop is not running")
}

func TestPipelineHostsUseTheDaemonThatHostsThePipeline(t *testing.T) {
	t.Parallel()
	socket := daemontest.Socket(t, hivetest.Mux{}, daemontest.HostPipeline(t))
	daemon := daemonclient.New(daemonclient.Options{Dialer: daemonclient.UnixDialer(socket), Logger: zerolog.Nop(), ClientVersion: "test"})
	hosts := pipelineHosts(noDesktop(t), daemon)

	require.Eventually(t, func() bool {
		api, err := hosts.Inbox(t.Context())
		if err != nil {
			return false
		}
		_, err = api.InboxList(t.Context(), inbox.InboxListIn{})
		return err == nil
	}, 10*time.Second, 50*time.Millisecond, "the inbox answers from the daemon, with no desktop running")

	chats, err := hosts.Chats(t.Context())
	require.NoError(t, err)
	_, err = chats.WorkspaceList(t.Context())
	require.NoError(t, err)
}
