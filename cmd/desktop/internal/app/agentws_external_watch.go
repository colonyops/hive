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
	watchers map[string]externalWatch
	started  bool
	closed   bool
}

// externalWatch remembers which directory a watch was made on: a checkout or
// a re-clone can replace the directory at the same path between two reloads,
// and a watch on the old one sees nothing that happens in the new one.
type externalWatch struct {
	watcher *dirwatch.Watcher
	dir     os.FileInfo
}

func newExternalWatchers(onChange func(), logger zerolog.Logger) *externalWatchers {
	return &externalWatchers{onChange: onChange, logger: logger, watchers: map[string]externalWatch{}}
}

// reconcile runs inside a store reload, which a watcher callback can be the
// cause of, so a watcher that goes is closed on its own goroutine: Close
// waits for that callback, and the callback is waiting for this lock.
//
// A path that became unreachable, or now holds a different directory, loses
// its watch here and gets a new one on the first reload that finds it.
func (w *externalWatchers) reconcile(paths []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}

	want := make(map[string]os.FileInfo, len(paths))
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			want[path] = info
		}
	}
	for path, watch := range w.watchers {
		if info, ok := want[path]; !ok || !os.SameFile(info, watch.dir) {
			delete(w.watchers, path)
			go watch.watcher.Close()
		}
	}
	for path, info := range want {
		if _, ok := w.watchers[path]; ok {
			continue
		}
		watcher, err := dirwatch.New(path, agentws.IsWatchedFile, w.onChange, w.logger,
			dirwatch.WithoutCreate(), dirwatch.WithComponent("agentws-external-watcher"))
		if err != nil {
			w.logger.Warn().Err(err).Str("path", path).Msg("external agent workspace hot-reload unavailable")
			continue
		}
		w.watchers[path] = externalWatch{watcher: watcher, dir: info}
		if w.started {
			watcher.Start()
		}
	}
}

func (w *externalWatchers) start() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.started = true
	for _, watch := range w.watchers {
		watch.watcher.Start()
	}
}

func (w *externalWatchers) close() {
	w.mu.Lock()
	w.closed = true
	watchers := w.watchers
	w.watchers = map[string]externalWatch{}
	w.mu.Unlock()
	for _, watch := range watchers {
		watch.watcher.Close()
	}
}
