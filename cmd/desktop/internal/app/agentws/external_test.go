package agentws

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// externalDir makes a workspace directory outside root, as a repo would hold
// one, and returns its resolved path.
func externalDir(t *testing.T, name string) string {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	writeWorkspace(t, parent, "hive", name)
	return filepath.Join(parent, "hive")
}

func TestExternalID(t *testing.T) {
	t.Parallel()

	a := ExternalID("/code/one/hive")
	b := ExternalID("/code/two/hive")
	assert.NotEqual(t, a, b, "two repos that both name the directory hive must not share an id")
	assert.Equal(t, a, ExternalID("/code/one/hive"), "the id must be stable for one path")
	assert.Regexp(t, `^hive~[0-9a-f]{8}$`, a)
}

func TestAddExternal(t *testing.T) {
	t.Parallel()

	t.Run("RegistersAndLoads", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := externalDir(t, "Shared")

		id, err := AddExternal(root, path)
		require.NoError(t, err)
		assert.Equal(t, ExternalID(path), id)

		s := NewStore(root)
		require.NoError(t, s.Reload())
		st, ok := s.Status(id)
		require.True(t, ok)
		assert.True(t, st.Valid, "%v", st.Err)
		assert.True(t, st.External)
		assert.Equal(t, path, st.Path)
		assert.Equal(t, "Shared", st.Workspace.Name)
		assert.Equal(t, id, st.Workspace.Dir)
		assert.Equal(t, []string{path}, s.ExternalPaths())
	})

	t.Run("RefusesDuplicate", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := externalDir(t, "Shared")
		_, err := AddExternal(root, path)
		require.NoError(t, err)
		_, err = AddExternal(root, path)
		require.ErrorIs(t, err, ErrExternalExists)
	})

	t.Run("RefusesRelativePath", func(t *testing.T) {
		t.Parallel()
		_, err := AddExternal(t.TempDir(), "hive")
		require.ErrorContains(t, err, "not an absolute path")
	})

	t.Run("OneDirectorySpelledTwoWaysListsOnce", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := externalDir(t, "Shared")
		require.NoError(t, os.WriteFile(filepath.Join(root, externalFileName), []byte("workspaces:\n  - "+path+"/\n"), 0o600))

		_, err := AddExternal(root, path)
		require.ErrorIs(t, err, ErrExternalExists)
		s := NewStore(root)
		require.NoError(t, s.Reload())
		assert.Len(t, s.Statuses(), 1)
		assert.Equal(t, []string{path}, s.ExternalPaths())
	})

	t.Run("RefusesDirectoryWithoutManifest", func(t *testing.T) {
		t.Parallel()
		_, err := AddExternal(t.TempDir(), t.TempDir())
		require.ErrorIs(t, err, ErrExternalNoManifest)
	})

	t.Run("RefusesWorkspaceUnderRoot", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeWorkspace(t, root, "mine", "Mine")
		_, err := AddExternal(root, filepath.Join(root, "mine"))
		require.ErrorIs(t, err, ErrExternalInRoot)
	})

	t.Run("RemoveLeavesDirectory", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := externalDir(t, "Shared")
		id, err := AddExternal(root, path)
		require.NoError(t, err)

		require.NoError(t, RemoveExternal(root, id))
		paths, err := LoadExternal(root)
		require.NoError(t, err)
		assert.Empty(t, paths)
		assert.FileExists(t, filepath.Join(path, manifestFileName))
		require.ErrorIs(t, RemoveExternal(root, id), os.ErrNotExist)
	})
}

func TestStoreExternalWorkspaces(t *testing.T) {
	t.Parallel()

	t.Run("UnreachableKeepsLastGood", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := externalDir(t, "Shared")
		id, err := AddExternal(root, path)
		require.NoError(t, err)
		s := NewStore(root)
		require.NoError(t, s.Reload())

		require.NoError(t, os.RemoveAll(path))
		require.NoError(t, s.Reload())

		st, ok := s.Status(id)
		require.True(t, ok, "an unreachable external must stay listed")
		assert.False(t, st.Valid)
		require.Error(t, st.Err)
		assert.Contains(t, st.Err.Error(), "not reachable")
		assert.Equal(t, "Shared", st.Workspace.Name)
	})

	t.Run("MissingManifestIsBroken", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := externalDir(t, "Shared")
		id, err := AddExternal(root, path)
		require.NoError(t, err)
		require.NoError(t, os.Remove(filepath.Join(path, manifestFileName)))

		s := NewStore(root)
		require.NoError(t, s.Reload())
		st, ok := s.Status(id)
		require.True(t, ok)
		assert.False(t, st.Valid)
		require.ErrorIs(t, st.Err, ErrExternalNoManifest)
		assert.Equal(t, "hive", st.Workspace.Name, "with no last-good name the row falls back to the directory name")
	})

	t.Run("BrokenRegistryKeepsLastGoodPaths", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := externalDir(t, "Shared")
		id, err := AddExternal(root, path)
		require.NoError(t, err)
		s := NewStore(root)
		require.NoError(t, s.Reload())

		require.NoError(t, os.WriteFile(filepath.Join(root, externalFileName), []byte("workspaces: [relative/path]\n"), 0o600))
		require.NoError(t, s.Reload())

		st, ok := s.Status(id)
		require.True(t, ok)
		assert.False(t, st.Valid)
		require.Error(t, st.Err)
		assert.Contains(t, st.Err.Error(), externalFileName)
		assert.Equal(t, "Shared", st.Workspace.Name)
	})

	t.Run("RootedDirectoryWinsAnIDClash", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := externalDir(t, "Shared")
		id, err := AddExternal(root, path)
		require.NoError(t, err)
		writeWorkspace(t, root, id, "Rooted")

		s := NewStore(root)
		require.NoError(t, s.Reload())
		st, ok := s.Status(id)
		require.True(t, ok)
		assert.False(t, st.External, "the rooted workspace keeps the id")
		assert.True(t, st.Valid)
		assert.Equal(t, "Rooted", st.Workspace.Name)
	})

	t.Run("OnReloadRuns", func(t *testing.T) {
		t.Parallel()
		s := NewStore(t.TempDir())
		calls := 0
		s.OnReload(func() { calls++ })
		require.NoError(t, s.Reload())
		assert.Equal(t, 1, calls)
	})
}
