package agentws

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalSettings(t *testing.T) {
	t.Parallel()

	t.Run("PersistsAcrossInstances", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "state", "trust.json")
		trust := NewLocalSettings(file)
		assert.False(t, trust.SchedulesAllowed("/code/repo/hive"))

		require.NoError(t, trust.SetSchedulesAllowed("/code/repo/hive/", true))
		assert.True(t, trust.SchedulesAllowed("/code/repo/hive"))
		assert.True(t, NewLocalSettings(file).SchedulesAllowed("/code/repo/hive"), "a restart keeps the opt-in")

		require.NoError(t, trust.SetSchedulesAllowed("/code/repo/hive", false))
		assert.False(t, NewLocalSettings(file).SchedulesAllowed("/code/repo/hive"))
	})

	t.Run("BrokenFileAllowsNothing", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "trust.json")
		require.NoError(t, os.WriteFile(file, []byte("{not json"), 0o600))
		trust := NewLocalSettings(file)
		assert.False(t, trust.SchedulesAllowed("/code/repo/hive"))
		require.Error(t, trust.SetSchedulesAllowed("/code/repo/hive", true))
	})

	t.Run("CommandSitsBesideTheOptIn", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "local.json")
		local := NewLocalSettings(file)
		require.NoError(t, local.SetSchedulesAllowed("/code/repo/hive", true))
		require.NoError(t, local.SetCommand("/code/repo/hive", " pi "))

		reread := NewLocalSettings(file)
		assert.Equal(t, "pi", reread.Command("/code/repo/hive"))
		assert.True(t, reread.SchedulesAllowed("/code/repo/hive"), "setting the command keeps the opt-in")

		require.NoError(t, local.Forget("/code/repo/hive"))
		reread = NewLocalSettings(file)
		assert.Empty(t, reread.Command("/code/repo/hive"))
		assert.False(t, reread.SchedulesAllowed("/code/repo/hive"))
	})

	t.Run("StoreMergesTheCommand", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := externalDir(t, "Shared")
		id, err := AddExternal(root, path)
		require.NoError(t, err)
		local := NewLocalSettings(filepath.Join(t.TempDir(), "local.json"))
		s := NewStore(root)
		s.SetLocalSettings(local)
		require.NoError(t, s.Reload())
		ext, _ := s.Status(id)
		manifest := ext.Workspace.Command
		assert.Equal(t, manifest, ext.ManifestCommand)
		assert.Empty(t, ext.LocalCommand)

		require.NoError(t, local.SetCommand(path, "pi"))
		require.NoError(t, s.Reload())
		ext, _ = s.Status(id)
		assert.Equal(t, "pi", ext.Workspace.Command)
		assert.Equal(t, "pi", ext.LocalCommand)
		assert.Equal(t, manifest, ext.ManifestCommand)
	})

	t.Run("NilAllowsNothing", func(t *testing.T) {
		t.Parallel()
		var trust *LocalSettings
		assert.False(t, trust.SchedulesAllowed("/code/repo/hive"))
	})

	t.Run("StoreReportsTheOptIn", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeWorkspace(t, root, "mine", "Mine")
		path := externalDir(t, "Shared")
		id, err := AddExternal(root, path)
		require.NoError(t, err)
		trust := NewLocalSettings(filepath.Join(t.TempDir(), "trust.json"))
		s := NewStore(root)
		s.SetLocalSettings(trust)
		require.NoError(t, s.Reload())

		rooted, _ := s.Status("mine")
		assert.True(t, rooted.SchedulesAllowed, "a rooted workspace needs no opt-in")
		ext, _ := s.Status(id)
		assert.False(t, ext.SchedulesAllowed, "an external workspace starts without one")

		require.NoError(t, trust.SetSchedulesAllowed(path, true))
		require.NoError(t, s.Reload())
		ext, _ = s.Status(id)
		assert.True(t, ext.SchedulesAllowed)
	})
}
