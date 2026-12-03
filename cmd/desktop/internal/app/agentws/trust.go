package agentws

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"github.com/colonyops/hive/pkg/atomicfile"
)

// ScheduleTrust records the external workspaces whose manifest schedules may
// run on this machine. It lives in the app's state directory, not in the
// workspace root or the manifest: the manifest is in a repository other
// people commit to, and the root may be synced to other machines, so neither
// can say what one machine agreed to run unattended
// (ADR external-workspaces-are-referenced-never-written).
type ScheduleTrust struct {
	path string

	mu         sync.Mutex
	loaded     bool
	workspaces map[string]localWorkspace
}

// localWorkspace is what this machine records about one external workspace,
// keyed by its path. It is an object so that other per-machine settings for
// the workspace can sit beside the opt-in.
type localWorkspace struct {
	SchedulesAllowed bool `json:"schedulesAllowed,omitempty"`
}

type scheduleTrustFile struct {
	Workspaces map[string]localWorkspace `json:"workspaces"`
}

func NewScheduleTrust(path string) *ScheduleTrust {
	return &ScheduleTrust{path: path}
}

// Allowed reports whether the external workspace at path may run its
// schedules. An unreadable file allows nothing.
func (t *ScheduleTrust) Allowed(path string) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.loadLocked(); err != nil {
		return false
	}
	return t.workspaces[filepath.Clean(path)].SchedulesAllowed
}

// Set allows or stops the schedules of the external workspace at path.
func (t *ScheduleTrust) Set(path string, allowed bool) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.loadLocked(); err != nil {
		return err
	}
	path = filepath.Clean(path)
	entry := t.workspaces[path]
	if entry.SchedulesAllowed == allowed {
		return nil
	}
	entry.SchedulesAllowed = allowed
	next := maps.Clone(t.workspaces)
	if entry == (localWorkspace{}) {
		delete(next, path)
	} else {
		next[path] = entry
	}
	data, err := json.MarshalIndent(scheduleTrustFile{Workspaces: next}, "", "  ")
	if err != nil {
		return fmt.Errorf("agentws: encode schedule trust: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(t.path), 0o700); err != nil {
		return fmt.Errorf("agentws: schedule trust: %w", err)
	}
	if err := atomicfile.Write(t.path, data, 0o600); err != nil {
		return fmt.Errorf("agentws: write schedule trust %s: %w", t.path, err)
	}
	t.workspaces = next
	return nil
}

// loadLocked reads the file once: this type is its only writer.
func (t *ScheduleTrust) loadLocked() error {
	if t.loaded {
		return nil
	}
	raw, err := os.ReadFile(t.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return fmt.Errorf("agentws: read schedule trust %s: %w", t.path, err)
	default:
		var f scheduleTrustFile
		if err := json.Unmarshal(raw, &f); err != nil {
			return fmt.Errorf("agentws: parse schedule trust %s: %w", t.path, err)
		}
		t.workspaces = f.Workspaces
	}
	if t.workspaces == nil {
		t.workspaces = map[string]localWorkspace{}
	}
	t.loaded = true
	return nil
}
