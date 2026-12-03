package agentws

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScheduleTrust(t *testing.T) {
	t.Parallel()

	t.Run("PersistsAcrossInstances", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "state", "trust.json")
		trust := NewScheduleTrust(file)
		assert.False(t, trust.Allowed("/code/repo/hive"))

		require.NoError(t, trust.Set("/code/repo/hive/", true))
		assert.True(t, trust.Allowed("/code/repo/hive"))
		assert.True(t, NewScheduleTrust(file).Allowed("/code/repo/hive"), "a restart keeps the opt-in")

		require.NoError(t, trust.Set("/code/repo/hive", false))
		assert.False(t, NewScheduleTrust(file).Allowed("/code/repo/hive"))
	})

	t.Run("BrokenFileAllowsNothing", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "trust.json")
		require.NoError(t, os.WriteFile(file, []byte("{not json"), 0o600))
		trust := NewScheduleTrust(file)
		assert.False(t, trust.Allowed("/code/repo/hive"))
		require.Error(t, trust.Set("/code/repo/hive", true))
	})

	t.Run("NilAllowsNothing", func(t *testing.T) {
		t.Parallel()
		var trust *ScheduleTrust
		assert.False(t, trust.Allowed("/code/repo/hive"))
	})

	t.Run("StoreReportsTheOptIn", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeWorkspace(t, root, "mine", "Mine")
		path := externalDir(t, "Shared")
		id, err := AddExternal(root, path)
		require.NoError(t, err)
		trust := NewScheduleTrust(filepath.Join(t.TempDir(), "trust.json"))
		s := NewStore(root)
		s.SetScheduleTrust(trust)
		require.NoError(t, s.Reload())

		rooted, _ := s.Status("mine")
		assert.True(t, rooted.SchedulesAllowed, "a rooted workspace needs no opt-in")
		ext, _ := s.Status(id)
		assert.False(t, ext.SchedulesAllowed, "an external workspace starts without one")

		require.NoError(t, trust.Set(path, true))
		require.NoError(t, s.Reload())
		ext, _ = s.Status(id)
		assert.True(t, ext.SchedulesAllowed)
	})
}
