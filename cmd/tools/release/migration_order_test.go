package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigrationOrderScript(t *testing.T) {
	t.Parallel()
	repoRoot := testCommandOutput(t, "", "git", "rev-parse", "--show-toplevel")
	script, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "check-migration-order.sh"))
	require.NoError(t, err)

	dir := t.TempDir()
	migrationDir := filepath.Join(dir, "cmd", "desktop", "internal", "app", "data", "queries", "migrations")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "scripts"), 0o755))
	require.NoError(t, os.MkdirAll(migrationDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "scripts", "check-migration-order.sh"), script, 0o755))
	first := filepath.Join(migrationDir, "0001_baseline.up.sql")
	require.NoError(t, os.WriteFile(first, []byte("CREATE TABLE baseline (id INTEGER);\n"), 0o644))

	testCommandOutput(t, dir, "git", "init", "--quiet")
	testCommandOutput(t, dir, "git", "add", ".")
	testCommandOutput(t, dir, "git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--quiet", "-m", "baseline")
	testCommandOutput(t, dir, "git", "tag", "v0.60.0")

	output, err := testMigrationOrder(t, dir)
	require.NoError(t, err, output)

	require.NoError(t, os.WriteFile(first, []byte("CREATE TABLE changed (id INTEGER);\n"), 0o644))
	output, err = testMigrationOrder(t, dir)
	require.Error(t, err)
	assert.Contains(t, output, "released migration was modified")

	require.NoError(t, os.WriteFile(first, []byte("CREATE TABLE baseline (id INTEGER);\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(migrationDir, "0003_gap.up.sql"), []byte("SELECT 1;\n"), 0o644))
	output, err = testMigrationOrder(t, dir)
	require.Error(t, err)
	assert.Contains(t, output, "expected 0002")
}

func TestMigrationOrderScriptFollowsAMovedDirectory(t *testing.T) {
	t.Parallel()
	repoRoot := testCommandOutput(t, "", "git", "rev-parse", "--show-toplevel")
	script, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "check-migration-order.sh"))
	require.NoError(t, err)

	dir := t.TempDir()
	oldRel := filepath.Join("old", "migrations")
	newRel := filepath.Join("new", "migrations")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "scripts"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, oldRel), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "scripts", "check-migration-order.sh"), script, 0o755))
	for name, body := range map[string]string{"0001_baseline.up.sql": "CREATE TABLE a (id INTEGER);\n", "0002_second.up.sql": "CREATE TABLE b (id INTEGER);\n"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, oldRel, name), []byte(body), 0o644))
	}
	testCommandOutput(t, dir, "git", "init", "--quiet")
	testCommandOutput(t, dir, "git", "add", ".")
	testCommandOutput(t, dir, "git", "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--quiet", "-m", "baseline")
	testCommandOutput(t, dir, "git", "tag", "v0.60.0")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "new"), 0o755))
	require.NoError(t, os.Rename(filepath.Join(dir, oldRel), filepath.Join(dir, newRel)))

	output, err := testMigrationOrderAt(t, dir, newRel, oldRel)
	require.NoError(t, err, output)
	assert.Contains(t, output, "released history unchanged")

	second := filepath.Join(dir, newRel, "0002_second.up.sql")
	require.NoError(t, os.WriteFile(second, []byte("CREATE TABLE changed (id INTEGER);\n"), 0o644))
	output, err = testMigrationOrderAt(t, dir, newRel, oldRel)
	require.Error(t, err)
	assert.Contains(t, output, "released migration was modified")

	require.NoError(t, os.Remove(second))
	require.NoError(t, os.WriteFile(filepath.Join(dir, newRel, "0002_other.up.sql"), []byte("SELECT 1;\n"), 0o644))
	output, err = testMigrationOrderAt(t, dir, newRel, oldRel)
	require.Error(t, err)
	assert.Contains(t, output, "released migration was removed")
}

func testMigrationOrder(t *testing.T, dir string) (string, error) {
	t.Helper()
	return testMigrationOrderAt(t, dir, filepath.Join("cmd", "desktop", "internal", "app", "data", "queries", "migrations"))
}

func testMigrationOrderAt(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(filepath.Join(dir, "scripts", "check-migration-order.sh"), args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func testCommandOutput(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
	return strings.TrimSpace(string(output))
}
