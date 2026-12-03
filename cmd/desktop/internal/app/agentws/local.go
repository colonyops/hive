package agentws

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/colonyops/hive/pkg/atomicfile"
)

// LocalSettings records what this machine decided about each external
// workspace: whether its manifest schedules may run, and a launch command that
// replaces the manifest's. It lives in the app's state directory, not in the
// workspace root or the manifest: the manifest is in a repository other
// people commit to, and the root may be synced to other machines, so neither
// can hold one person's choices (ADR external-workspaces-are-referenced-never-written).
type LocalSettings struct {
	path string

	mu         sync.Mutex
	loaded     bool
	workspaces map[string]localWorkspace
}

// localWorkspace is what this machine records about one external workspace,
// keyed by its path.
type localWorkspace struct {
	SchedulesAllowed bool   `json:"schedulesAllowed,omitempty"`
	Command          string `json:"command,omitempty"`
}

type localSettingsFile struct {
	Workspaces map[string]localWorkspace `json:"workspaces"`
}

func NewLocalSettings(path string) *LocalSettings {
	return &LocalSettings{path: path}
}

// SchedulesAllowed reports whether the external workspace at path may run its
// schedules. An unreadable file allows nothing.
func (l *LocalSettings) SchedulesAllowed(path string) bool {
	return l.get(path).SchedulesAllowed
}

// Command returns the launch command this machine uses for the external
// workspace at path instead of the manifest's, or "" when it has none.
func (l *LocalSettings) Command(path string) string {
	return l.get(path).Command
}

// SetSchedulesAllowed allows or stops the schedules of the external
// workspace at path.
func (l *LocalSettings) SetSchedulesAllowed(path string, allowed bool) error {
	return l.update(path, func(w *localWorkspace) { w.SchedulesAllowed = allowed })
}

// SetCommand sets the launch command for the external workspace at path. An
// empty command goes back to the manifest's. The caller validates it.
func (l *LocalSettings) SetCommand(path, command string) error {
	return l.update(path, func(w *localWorkspace) { w.Command = strings.TrimSpace(command) })
}

// Forget drops everything recorded for path, so adding it again starts over.
func (l *LocalSettings) Forget(path string) error {
	return l.update(path, func(w *localWorkspace) { *w = localWorkspace{} })
}

func (l *LocalSettings) get(path string) localWorkspace {
	if l == nil {
		return localWorkspace{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.loadLocked(); err != nil {
		return localWorkspace{}
	}
	return l.workspaces[filepath.Clean(path)]
}

func (l *LocalSettings) update(path string, change func(*localWorkspace)) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.loadLocked(); err != nil {
		return err
	}
	path = filepath.Clean(path)
	prev := l.workspaces[path]
	entry := prev
	change(&entry)
	if entry == prev {
		return nil
	}
	next := maps.Clone(l.workspaces)
	if entry == (localWorkspace{}) {
		delete(next, path)
	} else {
		next[path] = entry
	}
	data, err := json.MarshalIndent(localSettingsFile{Workspaces: next}, "", "  ")
	if err != nil {
		return fmt.Errorf("agentws: encode local settings: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return fmt.Errorf("agentws: local settings: %w", err)
	}
	if err := atomicfile.Write(l.path, data, 0o600); err != nil {
		return fmt.Errorf("agentws: write local settings %s: %w", l.path, err)
	}
	l.workspaces = next
	return nil
}

// loadLocked reads the file once: this type is its only writer.
func (l *LocalSettings) loadLocked() error {
	if l.loaded {
		return nil
	}
	raw, err := os.ReadFile(l.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return fmt.Errorf("agentws: read local settings %s: %w", l.path, err)
	default:
		var f localSettingsFile
		if err := json.Unmarshal(raw, &f); err != nil {
			return fmt.Errorf("agentws: parse local settings %s: %w", l.path, err)
		}
		l.workspaces = f.Workspaces
	}
	if l.workspaces == nil {
		l.workspaces = map[string]localWorkspace{}
	}
	l.loaded = true
	return nil
}
