// Package daemontest serves a hive daemon over its own hive.db for a test, so
// anything a client reads or writes there can only have gone through the
// daemon's API.
package daemontest

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive"
	"github.com/colonyops/hive/internal/hive/daemon"
	"github.com/colonyops/hive/internal/hive/hivetest"
	"github.com/colonyops/hive/internal/hive/pipeline/settings"
	sessionsvc "github.com/colonyops/hive/internal/hive/session"
	"github.com/colonyops/hive/pkg/executil/executiltest"
)

// Socket runs a daemon until the test ends and answers its socket path.
func Socket(t *testing.T, mux sessionsvc.Multiplexer, configure ...func(*daemon.Options)) string {
	t.Helper()
	dataDir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	ready := make(chan string, 1)
	done := make(chan error, 1)
	opts := daemon.Options{
		Config:  hivetest.LoadConfig(t, dataDir),
		Ports:   hive.Ports{Executor: &executiltest.Exec{}, Mux: mux, DataDir: dataDir, Logger: zerolog.Nop()},
		Version: "test",
		OnReady: func(path string) { ready <- path },
	}
	for _, apply := range configure {
		apply(&opts)
	}
	go func() {
		done <- daemon.Run(ctx, opts)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("daemon did not stop")
		}
	})
	select {
	case socket := <-ready:
		return socket
	case err := <-done:
		t.Fatalf("daemon exited before it listened: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("daemon did not start listening")
	}
	return ""
}

// HostPipeline turns experimental.daemon on, so the daemon hosts the inbox
// pipeline and the chats, over
// desktop paths in temp dirs and the feed mock mode, so no keychain, producer
// or real settings take part. Ticks run every 50ms.
func HostPipeline(t *testing.T) func(*daemon.Options) {
	t.Helper()
	configDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(configDir, "settings.yaml"),
		[]byte("development:\n  mocks:\n    mode: feed\n"), 0o600))
	return func(o *daemon.Options) {
		env := map[string]string{settings.EnvDataDir: o.Config.DataDir, settings.EnvConfigDir: configDir}
		o.Config.Experimental.Daemon = true
		o.OwnershipCheckInterval = 50 * time.Millisecond
		o.PipelineEnv = func(name string) string { return env[name] }
	}
}
