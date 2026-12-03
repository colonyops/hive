package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newReloadingWatchers wires onChange to reconcile, the way the store's
// OnReload hook does in the app, and reports each change on the channel.
func newReloadingWatchers(t *testing.T, paths func() []string) (*externalWatchers, chan struct{}) {
	t.Helper()
	changed := make(chan struct{}, 16)
	var w *externalWatchers
	w = newExternalWatchers(func() {
		changed <- struct{}{}
		w.reconcile(paths())
	}, zerolog.Nop())
	w.recheck = 20 * time.Millisecond
	w.reconcile(paths())
	w.start()
	t.Cleanup(w.close)
	return w, changed
}

func externalWatchDir(t *testing.T) (dir, manifest string) {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	dir = filepath.Join(parent, "ws")
	manifest = filepath.Join(dir, "agent-workspace.yaml")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(manifest, []byte("name: a\n"), 0o600))
	return dir, manifest
}

func waitChanged(t *testing.T, changed chan struct{}, why string) {
	t.Helper()
	select {
	case <-changed:
	case <-time.After(3 * time.Second):
		t.Fatal(why)
	}
}

// drainChanged waits out the debounce, so a later edit is the only event left.
func drainChanged(changed chan struct{}) {
	time.Sleep(500 * time.Millisecond)
	for len(changed) > 0 {
		<-changed
	}
}

func TestExternalWatchersReloadOnAManifestEdit(t *testing.T) {
	t.Parallel()
	dir, manifest := externalWatchDir(t)
	_, changed := newReloadingWatchers(t, func() []string { return []string{dir} })

	require.NoError(t, os.WriteFile(manifest, []byte("name: b\n"), 0o600))
	waitChanged(t, changed, "an edit to an external manifest must reload")
}

func TestExternalWatchersFollowAReplacedDirectory(t *testing.T) {
	t.Parallel()
	dir, manifest := externalWatchDir(t)
	_, changed := newReloadingWatchers(t, func() []string { return []string{dir} })

	require.NoError(t, os.RemoveAll(dir))
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(manifest, []byte("name: b\n"), 0o600))
	waitChanged(t, changed, "no reload after the replace")
	drainChanged(changed)

	require.NoError(t, os.WriteFile(manifest, []byte("name: c\n"), 0o600))
	waitChanged(t, changed, "an edit in the replaced directory must reload")
}

// A reload that runs while the directory is gone drops its watch; the
// recheck must find the directory when it comes back.
func TestExternalWatchersRewatchAPathThatComesBack(t *testing.T) {
	t.Parallel()
	dir, manifest := externalWatchDir(t)
	require.NoError(t, os.RemoveAll(dir))
	w, changed := newReloadingWatchers(t, func() []string { return []string{dir} })
	w.mu.Lock()
	assert.Empty(t, w.watchers)
	w.mu.Unlock()

	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(manifest, []byte("name: b\n"), 0o600))
	waitChanged(t, changed, "a path that came back must reload")
	drainChanged(changed)

	require.NoError(t, os.WriteFile(manifest, []byte("name: c\n"), 0o600))
	waitChanged(t, changed, "an edit in the directory that came back must reload")
}

func TestExternalWatchersDropAnUnregisteredPath(t *testing.T) {
	t.Parallel()
	dir, _ := externalWatchDir(t)
	w := newExternalWatchers(func() {}, zerolog.Nop())
	t.Cleanup(w.close)

	w.reconcile([]string{dir})
	assert.Len(t, w.watchers, 1)
	w.reconcile(nil)
	assert.Empty(t, w.watchers)
	w.reconcile([]string{filepath.Join(dir, "missing")})
	assert.Empty(t, w.watchers, "an unreachable path gets no watch")
	assert.NoDirExists(t, filepath.Join(dir, "missing"))
}
