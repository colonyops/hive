package agentws

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
)

const (
	libraryFileName      = "mcps.yaml"
	skillLibraryFileName = "skills.yml"
	manifestFileName     = "agent-workspace.yaml"
	sharedDirName        = ".shared"
	skillsDirName        = "skills"
	skillFileName        = "SKILL.md"
	installedListName    = ".hive-installed"
)

// IsWatchedFile reports whether a change to path needs a reload. AGENTS.md is
// left out because nothing reads it between opens.
func IsWatchedFile(path string) bool {
	switch filepath.Base(path) {
	case libraryFileName, skillLibraryFileName, manifestFileName, externalFileName:
		return true
	}
	return false
}

// WorkspaceStatus is one workspace's load outcome, keyed by Dir: the
// directory name under the root, or ExternalID for an external one. A valid
// manifest carries Workspace; a broken one carries Err and the last-good
// Workspace, so a listing UI shows why it broke rather than having it vanish.
type WorkspaceStatus struct {
	Dir string
	// Path is the absolute workspace directory.
	Path string
	// External marks a workspace registered from outside the root. Hive
	// reads its manifest but never writes into its directory.
	External bool
	// SchedulesAllowed is whether the scheduler may run this workspace's
	// schedules: always for a rooted workspace, and for an external one only
	// once this machine opted in (LocalSettings).
	SchedulesAllowed bool
	// ManifestCommand is the command agent-workspace.yaml declares. It
	// differs from Workspace.Command only when LocalCommand replaces it.
	ManifestCommand string
	// LocalCommand is an external workspace's command from LocalSettings,
	// which Workspace.Command carries in place of the manifest's.
	LocalCommand string
	Workspace    Workspace
	Valid        bool
	Err          error
}

// LibraryStatus is mcps.yaml's own outcome. It is separate from the workspace
// statuses because it has no directory: a broken library is one problem about
// one file, not a problem about a workspace.
type LibraryStatus struct {
	Library Library
	Valid   bool
	Err     error
}

// SkillLibraryStatus is skills.yml's outcome, kept the same way and for the
// same reason as mcps.yaml's.
type SkillLibraryStatus struct {
	Library SkillLibrary
	Valid   bool
	Err     error
}

// Store holds a per-workspace last-good snapshot of the workspace root,
// reloading on demand (Reload) or from a Watcher. It follows flow.FlowStore
// rather than actions.ActionStore: the root is a directory of N independently
// authored manifests, not one file, so one broken manifest must not freeze
// the whole set. Unlike FlowStore, a broken entry keeps its own previous
// value rather than dropping out — see WorkspaceStatus.
//
// Thread-safe: every method takes the same mutex.
type Store struct {
	root string

	mu       sync.Mutex
	library  LibraryStatus
	skills   SkillLibraryStatus
	statuses map[string]WorkspaceStatus
	// external is the last-good registry, so a hand edit that breaks the file
	// keeps listing what was registered.
	external []string
	onReload func()
	local    *LocalSettings
}

// NewStore returns a store over root (typically settings.Paths.AgentWorkspacesDir).
// Nothing is read from disk until the first Reload; before it, reads report an
// empty snapshot.
func NewStore(root string) *Store {
	return &Store{root: root, statuses: map[string]WorkspaceStatus{}}
}

// Root returns the workspace root this store was constructed over.
func (s *Store) Root() string { return s.root }

// Reload re-reads mcps.yaml, skills.yml, every workspace directory under the
// root, and every path external-workspaces.yml registers. It errors only when
// the root directory itself cannot be read (and a missing root is not that:
// it just means nothing has been created yet, so this reports an empty, valid
// snapshot). Per-file failures, a broken registry, and an unreachable external
// path never make Reload error; they land in Library()/Statuses() instead.
func (s *Store) Reload() error {
	s.mu.Lock()
	err := s.reloadLocked()
	onReload := s.onReload
	s.mu.Unlock()
	if onReload != nil {
		onReload()
	}
	return err
}

// OnReload sets a callback that runs after every Reload, outside the lock.
// The external watchers hang off it, because only a reload knows which
// paths are registered.
func (s *Store) OnReload(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onReload = fn
}

// SetLocalSettings sets where this machine's choices about external
// workspaces are read. Without one, no external workspace's schedules run and
// every one launches with its manifest's command.
func (s *Store) SetLocalSettings(local *LocalSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.local = local
}

// LocalSettings returns what SetLocalSettings set, or nil.
func (s *Store) LocalSettings() *LocalSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.local
}

// ExternalPaths returns the registered external paths, reachable or not.
func (s *Store) ExternalPaths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.external)
}

// Statuses returns one WorkspaceStatus per recognized workspace directory,
// sorted by Dir — valid and broken alike, for a listing UI that must surface
// why an entry broke.
func (s *Store) Statuses() []WorkspaceStatus {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]WorkspaceStatus, 0, len(s.statuses))
	for _, st := range s.statuses {
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out
}

// Status returns one workspace directory's WorkspaceStatus, valid or broken.
// ok is false for a directory the root does not hold.
func (s *Store) Status(dir string) (WorkspaceStatus, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.statuses[dir]
	return st, ok
}

// Library returns mcps.yaml's last-good outcome.
func (s *Store) Library() LibraryStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.library
}

// SkillLibrary returns skills.yml's last-good outcome.
func (s *Store) SkillLibrary() SkillLibraryStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.skills
}

func (s *Store) reloadLocked() error {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("agentws: read workspace root %s: %w", s.root, err)
		}
		entries = nil
	}

	s.library = s.reloadLibraryLocked()
	s.skills = s.reloadSkillLibraryLocked()

	statuses := make(map[string]WorkspaceStatus, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() {
			continue
		}

		manifestPath := filepath.Join(s.root, name, manifestFileName)
		ws, wsErr := LoadWorkspace(manifestPath)
		if wsErr != nil {
			if errors.Is(wsErr, os.ErrNotExist) {
				// No manifest: this directory is not a workspace (yet), and
				// that is not an error (spec §14) — nor does it keep a stale
				// entry around from before the manifest was removed.
				continue
			}
			prev := s.statuses[name].Workspace
			prev.Dir = name
			statuses[name] = WorkspaceStatus{Dir: name, Path: filepath.Join(s.root, name), SchedulesAllowed: true, ManifestCommand: prev.Command, Workspace: prev, Valid: false, Err: wsErr}
			continue
		}
		statuses[name] = WorkspaceStatus{Dir: name, Path: filepath.Join(s.root, name), SchedulesAllowed: true, ManifestCommand: ws.Command, Workspace: ws, Valid: true}
	}
	s.reloadExternalLocked(statuses)
	s.statuses = statuses
	return nil
}

// reloadExternalLocked adds every registered path to statuses. An external
// workspace never drops out on its own: a path that is unmounted, deleted, or
// has lost its manifest stays listed as broken, because only the user can say
// it is gone for good.
func (s *Store) reloadExternalLocked(statuses map[string]WorkspaceStatus) {
	paths, registryErr := LoadExternal(s.root)
	if registryErr != nil {
		paths = s.external
	}
	s.external = paths

	for _, path := range paths {
		id := ExternalID(path)
		st := WorkspaceStatus{
			Dir: id, Path: path, External: true,
			SchedulesAllowed: s.local.SchedulesAllowed(path),
			LocalCommand:     s.local.Command(path),
		}
		// A root directory named exactly like an id would have to be made on
		// purpose; it keeps the id, since that is what its records store.
		if _, clash := statuses[id]; clash {
			continue
		}
		if registryErr != nil {
			st.Err = registryErr
			statuses[id] = s.brokenExternal(st)
			continue
		}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			st.Err = fmt.Errorf("agentws: %s is not reachable", path)
			statuses[id] = s.brokenExternal(st)
			continue
		}
		ws, err := LoadWorkspace(filepath.Join(path, manifestFileName))
		switch {
		case errors.Is(err, os.ErrNotExist):
			st.Err = fmt.Errorf("%w: %s", ErrExternalNoManifest, path)
			statuses[id] = s.brokenExternal(st)
		case err != nil:
			st.Err = err
			statuses[id] = s.brokenExternal(st)
		default:
			st.ManifestCommand = ws.Command
			if st.LocalCommand != "" {
				ws.Command = st.LocalCommand
			}
			st.Workspace = ws.withDir(id)
			// The manifest can gain schedules after the local command was
			// set, and the loader checked only the manifest's command.
			if len(ws.Schedules) > 0 && !SupportsPrompt(ws.Command) {
				st.Err = fmt.Errorf("the command on this machine does not pass the prompt, so the manifest's schedules cannot run; add%s or clear it", PromptTail)
				statuses[id] = st
				continue
			}
			st.Valid = true
			statuses[id] = st
		}
	}
}

func (s *Store) brokenExternal(st WorkspaceStatus) WorkspaceStatus {
	prev := s.statuses[st.Dir]
	if prev.External {
		st.Workspace = prev.Workspace
		st.ManifestCommand = prev.ManifestCommand
	}
	st.Workspace.Dir = st.Dir
	if st.Workspace.Name == "" {
		st.Workspace.Name = filepath.Base(st.Path)
	}
	return st
}

// reloadLibraryLocked loads mcps.yaml, keeping the previous last-good Library
// when the file is present but broken. A missing file is a valid, empty
// library — mcps.yaml is normally seeded, but nothing here depends on that.
func (s *Store) reloadLibraryLocked() LibraryStatus {
	lib, err := LoadLibrary(filepath.Join(s.root, libraryFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return LibraryStatus{Library: Library{}, Valid: true}
		}
		return LibraryStatus{Library: s.library.Library, Valid: false, Err: err}
	}
	return LibraryStatus{Library: lib, Valid: true}
}

// reloadSkillLibraryLocked loads skills.yml, keeping the previous last-good
// value when the file is present but broken — a typo in a package pattern
// must not empty every workspace's skill set on the next reload.
func (s *Store) reloadSkillLibraryLocked() SkillLibraryStatus {
	lib, err := LoadSkillLibrary(filepath.Join(s.root, skillLibraryFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SkillLibraryStatus{Library: SkillLibrary{}, Valid: true}
		}
		return SkillLibraryStatus{Library: s.skills.Library, Valid: false, Err: err}
	}
	return SkillLibraryStatus{Library: lib, Valid: true}
}
