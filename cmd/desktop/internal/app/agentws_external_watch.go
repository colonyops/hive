package app

import (
	"os"
	"sync"
	"time"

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
	// recheck is how often an unreachable path is looked at again. A reload
	// that runs while a re-clone has the directory gone drops its watch, and
	// no event reaches a watch that does not exist, so only a look finds the
	// directory when it comes back.
	recheck time.Duration

	mu          sync.Mutex
	watchers    map[string]externalWatch
	unreachable []string
	started     bool
	closed      bool
	stop        chan struct{}
}

// externalWatch remembers which directory a watch was made on: a checkout or
// a re-clone can replace the directory at the same path between two reloads,
// and a watch on the old one sees nothing that happens in the new one.
type externalWatch struct {
	watcher *dirwatch.Watcher
	dir     os.FileInfo
}

func newExternalWatchers(onChange func(), logger zerolog.Logger) *externalWatchers {
	return &externalWatchers{
		onChange: onChange, logger: logger, recheck: 5 * time.Second,
		watchers: map[string]externalWatch{}, stop: make(chan struct{}),
	}
}

// reconcile runs inside a store reload, which a watcher callback can be the
// cause of, so a watcher that goes is closed on its own goroutine: Close
// waits for that callback, and the callback is waiting for this lock.
//
// A path that became unreachable, or now holds a different directory, loses
// its watch here and gets a new one on the first reload that finds it.
// SameFile alone misses a directory replaced in place on Linux, which can
// reuse the inode, so a watch whose root went away is replaced as well.
func (w *externalWatchers) reconcile(paths []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}

	want := make(map[string]os.FileInfo, len(paths))
	w.unreachable = w.unreachable[:0]
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			want[path] = info
		} else {
			w.unreachable = append(w.unreachable, path)
		}
	}
	for path, watch := range w.watchers {
		if info, ok := want[path]; !ok || watch.watcher.Gone() || !os.SameFile(info, watch.dir) {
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
	if w.started || w.closed {
		return
	}
	w.started = true
	for _, watch := range w.watchers {
		watch.watcher.Start()
	}
	go w.recheckUnreachable()
}

// recheckUnreachable reloads once an unreachable path is a directory again.
// It only stats, so an unmounted volume that stays away costs nothing more.
func (w *externalWatchers) recheckUnreachable() {
	ticker := time.NewTicker(w.recheck)
	defer ticker.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-ticker.C:
		}
		if w.anyCameBack() {
			w.onChange()
		}
	}
}

func (w *externalWatchers) anyCameBack() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, path := range w.unreachable {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

func (w *externalWatchers) close() {
	w.mu.Lock()
	if !w.closed {
		close(w.stop)
	}
	w.closed = true
	watchers := w.watchers
	w.watchers = map[string]externalWatch{}
	w.mu.Unlock()
	for _, watch := range watchers {
		watch.watcher.Close()
	}
}
