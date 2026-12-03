package app

import (
	"os"
	"sync"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/cmd/desktop/internal/app/agentws"
	"github.com/colonyops/hive/cmd/desktop/internal/app/dirwatch"
)

// externalWatchers keeps one watch per reachable external workspace
// directory, so a hand edit to a repo's agent-workspace.yaml reloads like one
// under the root. The root watch cannot see these: they live anywhere.
type externalWatchers struct {
	onChange func()
	logger   zerolog.Logger

	mu       sync.Mutex
	watchers map[string]*dirwatch.Watcher
	started  bool
	closed   bool
}

func newExternalWatchers(onChange func(), logger zerolog.Logger) *externalWatchers {
	return &externalWatchers{onChange: onChange, logger: logger, watchers: map[string]*dirwatch.Watcher{}}
}

// reconcile runs inside a store reload, which a watcher callback can be the
// cause of, so a watcher that goes is closed on its own goroutine: Close
// waits for that callback, and the callback is waiting for this lock.
//
// A path that became unreachable loses its watch here and gets a new one on
// the first reload after it comes back.
func (w *externalWatchers) reconcile(paths []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}

	want := make(map[string]bool, len(paths))
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			want[path] = true
		}
	}
	for path, watcher := range w.watchers {
		if !want[path] {
			delete(w.watchers, path)
			go watcher.Close()
		}
	}
	for path := range want {
		if w.watchers[path] != nil {
			continue
		}
		watcher, err := dirwatch.New(path, agentws.IsWatchedFile, w.onChange, w.logger,
			dirwatch.WithoutCreate(), dirwatch.WithComponent("agentws-external-watcher"))
		if err != nil {
			w.logger.Warn().Err(err).Str("path", path).Msg("external agent workspace hot-reload unavailable")
			continue
		}
		w.watchers[path] = watcher
		if w.started {
			watcher.Start()
		}
	}
}

func (w *externalWatchers) start() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.started = true
	for _, watcher := range w.watchers {
		watcher.Start()
	}
}

func (w *externalWatchers) close() {
	w.mu.Lock()
	w.closed = true
	watchers := w.watchers
	w.watchers = map[string]*dirwatch.Watcher{}
	w.mu.Unlock()
	for _, watcher := range watchers {
		watcher.Close()
	}
}
