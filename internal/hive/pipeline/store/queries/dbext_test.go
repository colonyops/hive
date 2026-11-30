package queries

import (
	"database/sql"
	"math"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/platform/sqlite"
	"github.com/colonyops/hive/internal/store/migrate"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	database, err := Open(t.Context(), t.TempDir(), DefaultOpenOptions())
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func TestOpen_FreshDB_AppliesBaseline(t *testing.T) {
	t.Parallel()
	database := openTestDB(t)
	ctx := t.Context()

	for _, table := range []string{
		"activity_event", "agent_workspace_session", "consumer_offset", "event_log", "feed_membership_claim",
		"inbox_event", "inbox_item", "item_session", "job", "node_kv", "node_run", "output_command",
		"item_chat", "schedule_cursor", "schedule_run", "source_head", "webhook_capture",
	} {
		_, err := database.Conn().ExecContext(ctx, "SELECT 1 FROM "+table+" LIMIT 0")
		require.NoError(t, err, "%s table should exist", table)
	}

	sub, err := migrationsSub()
	require.NoError(t, err)
	migrations, err := migrate.Load(sub)
	require.NoError(t, err)
	require.Len(t, migrations, 15)

	applied, err := migrate.AppliedVersions(ctx, database.Conn())
	require.NoError(t, err)
	assert.Equal(t, map[int]bool{1: true, 2: true, 3: true, 4: true, 5: true, 6: true, 7: true, 8: true, 9: true, 10: true, 11: true, 12: true, 13: true, 14: true, 15: true}, applied)
}

func TestMigration10PreservesExistingAgentWorkspaceTmuxNames(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "migration.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	sub, err := migrationsSub()
	require.NoError(t, err)
	migrations, err := migrate.Load(sub)
	require.NoError(t, err)
	require.NoError(t, migrate.EnsureTable(ctx, conn))
	require.NoError(t, migrate.Apply(ctx, conn, migrations[:9]))
	_, err = conn.ExecContext(ctx, `INSERT INTO agent_workspace_session
		(workspace, name, agent, agent_session_id, created_at, last_opened_at)
		VALUES ('demo', 'existing', 'claude', 'conversation', 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, migrate.Apply(ctx, conn, migrations[9:10]))
	var terminalID string
	require.NoError(t, conn.QueryRowContext(ctx, `SELECT terminal_id FROM agent_workspace_session WHERE id = 1`).Scan(&terminalID))
	assert.Equal(t, "1", terminalID, "the migrated tmux name remains agentws-1")
}

func TestMigration12RekeysAgentWorkspaceReferences(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	conn, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "migration.db"), sqlite.Options{
		MaxOpenConns: 2,
		MaxIdleConns: 2,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	var foreignKeys int
	require.NoError(t, conn.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&foreignKeys))
	require.Equal(t, 1, foreignKeys)

	sub, err := migrationsSub()
	require.NoError(t, err)
	migrations, err := migrate.Load(sub)
	require.NoError(t, err)
	require.NoError(t, migrate.EnsureTable(ctx, conn))
	require.NoError(t, migrate.Apply(ctx, conn, migrations[:11]))

	_, err = conn.ExecContext(ctx, `INSERT INTO agent_workspace_session
		(workspace, name, agent, agent_session_id, terminal_id, created_at, last_opened_at, schedule_id, end_token)
		VALUES ('demo', 'existing', 'claude', 'conversation', 'terminal', 1, 1, 'daily', 'token')`)
	require.NoError(t, err)
	_, err = conn.ExecContext(ctx, `INSERT INTO agent_workspace_session
		(workspace, name, agent, agent_session_id, terminal_id, created_at, last_opened_at)
		VALUES ('demo', 'by hand', 'claude', 'other', 'manual', 2, 2)`)
	require.NoError(t, err)
	_, err = conn.ExecContext(ctx, `INSERT INTO schedule_run
		(id, workspace, schedule_id, schedule_name, scheduled_for, started_at, reason, status, session_id, prompt)
		VALUES (1, 'demo', 'daily', 'Daily', 1, 1, 'due', 'launched', 1, 'prompt'),
		       (2, 'demo', 'weekly', 'Weekly', 1, 1, 'due', 'launched', 2, 'prompt'),
		       (3, 'demo', 'weekly', 'Weekly', 2, 2, 'due', 'launched', NULL, 'prompt')`)
	require.NoError(t, err)
	_, err = conn.ExecContext(ctx, `DELETE FROM schedule_run WHERE id = 3`)
	require.NoError(t, err)
	_, err = conn.ExecContext(ctx, `INSERT INTO item_chat
		(chat_id, profile_id, source_kind, source_scope, external_id, created_at)
		VALUES (1, 'profile', 'github', 'owner/repo', '1', 1)`)
	require.NoError(t, err)

	require.NoError(t, migrate.Apply(ctx, conn, migrations[11:]))

	var sessionID, runSessionID, chatID string
	var legacyID int64
	require.NoError(t, conn.QueryRowContext(ctx, `SELECT id, legacy_id FROM agent_workspace_session WHERE legacy_id = 1`).Scan(&sessionID, &legacyID))
	require.NoError(t, conn.QueryRowContext(ctx, `SELECT session_id FROM schedule_run WHERE id = 1`).Scan(&runSessionID))
	require.NoError(t, conn.QueryRowContext(ctx, `SELECT chat_id FROM item_chat`).Scan(&chatID))
	parsedID, err := uuid.Parse(sessionID)
	require.NoError(t, err)
	assert.Equal(t, uuid.Version(7), parsedID.Version())
	assert.Equal(t, int64(1), legacyID)
	assert.Equal(t, sessionID, runSessionID)
	assert.Equal(t, sessionID, chatID)

	var reusedRunSessionID sql.NullString
	require.NoError(t, conn.QueryRowContext(ctx, `SELECT session_id FROM schedule_run WHERE id = 2`).Scan(&reusedRunSessionID))
	assert.False(t, reusedRunSessionID.Valid, "a run must not keep a link to a chat of another schedule")

	var runSeq int64
	require.NoError(t, conn.QueryRowContext(ctx, `SELECT seq FROM sqlite_sequence WHERE name = 'schedule_run'`).Scan(&runSeq))
	assert.Equal(t, int64(3), runSeq, "the run id counter keeps its high-water mark")

	require.NoError(t, conn.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&foreignKeys))
	require.Equal(t, 1, foreignKeys)
	var violations int
	require.NoError(t, conn.QueryRowContext(ctx, `SELECT count(*) FROM pragma_foreign_key_check`).Scan(&violations))
	assert.Zero(t, violations)

	_, err = conn.ExecContext(ctx, `DELETE FROM agent_workspace_session WHERE id = ?`, sessionID)
	require.NoError(t, err)
	var links int
	require.NoError(t, conn.QueryRowContext(ctx, `SELECT count(*) FROM item_chat`).Scan(&links))
	assert.Zero(t, links, "deleting a migrated chat still cascades to its inbox links")
}

func TestRecoverInterruptedOutputCommands_FailsRunningCommandWithoutRetry(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := t.Context()
	first, err := Open(t.Context(), dir, DefaultOpenOptions())
	require.NoError(t, err)
	command, err := first.ConfirmOutputCommand(ctx, ConfirmOutputCommandParams{ActionID: "review", Key: "item-1", Payload: []byte(`{}`), CreatedAt: 1})
	require.NoError(t, err)
	job, err := first.InsertJob(ctx, InsertJobParams{CreatedAt: 1, UpdatedAt: 1, Status: "queued", Label: "Review"})
	require.NoError(t, err)
	_, err = first.SetJobRunning(ctx, SetJobRunningParams{
		UpdatedAt: 2, Status: "running", Step: "Running…", CommandID: sql.NullInt64{Int64: command.ID, Valid: true}, ID: job.ID,
	})
	require.NoError(t, err)
	_, err = first.InsertJob(ctx, InsertJobParams{CreatedAt: 3, UpdatedAt: 3, Status: "queued", Label: "Interrupted before link"})
	require.NoError(t, err)
	require.NoError(t, first.Close())

	reopened, err := Open(t.Context(), dir, DefaultOpenOptions())
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopened.Close() })
	require.NoError(t, reopened.RecoverInterruptedOutputCommands(ctx))
	row, err := reopened.GetOutputCommand(ctx, command.ID)
	require.NoError(t, err)
	assert.Equal(t, "failed", row.Status)
	assert.Equal(t, int64(1), row.Attempts)
	assert.Contains(t, row.LastError.String, "interrupted")
	rows, err := reopened.ListRunnableOutputCommandsAfter(ctx, ListRunnableOutputCommandsAfterParams{ID: 0, Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, rows)
	jobs, err := reopened.ListJobs(ctx, ListJobsParams{ID: math.MaxInt64, Limit: 10})
	require.NoError(t, err)
	require.Len(t, jobs, 2)
	for _, job := range jobs {
		assert.Equal(t, "failed", job.Status)
		assert.Equal(t, "Failed", job.Step)
		assert.Contains(t, job.Error, "interrupted")
	}
}

func TestOpen_LeavesRunningCommandsToTheOwner(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := t.Context()
	first, err := Open(ctx, dir, DefaultOpenOptions())
	require.NoError(t, err)
	t.Cleanup(func() { _ = first.Close() })
	command, err := first.ConfirmOutputCommand(ctx, ConfirmOutputCommandParams{ActionID: "review", Key: "item-1", Payload: []byte(`{}`), CreatedAt: 1})
	require.NoError(t, err)

	second, err := Open(ctx, dir, DefaultOpenOptions())
	require.NoError(t, err)
	t.Cleanup(func() { _ = second.Close() })
	row, err := second.GetOutputCommand(ctx, command.ID)
	require.NoError(t, err)
	assert.Equal(t, "running", row.Status, "a second open must not fail the first process's live command")
}

func TestOpen_Idempotent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	first, err := Open(t.Context(), dir, DefaultOpenOptions())
	require.NoError(t, err)

	ctx := t.Context()
	appliedFirst, err := migrate.AppliedVersions(ctx, first.Conn())
	require.NoError(t, err)
	require.NoError(t, first.Close())

	second, err := Open(t.Context(), dir, DefaultOpenOptions())
	require.NoError(t, err, "second Open on the same dir should succeed")
	t.Cleanup(func() { _ = second.Close() })

	appliedSecond, err := migrate.AppliedVersions(ctx, second.Conn())
	require.NoError(t, err)
	assert.Equal(t, appliedFirst, appliedSecond, "applied migration set should be unchanged")
}

func TestOpen_CreatesMissingParentDir(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "does", "not", "exist")

	database, err := Open(t.Context(), dir, DefaultOpenOptions())
	require.NoError(t, err, "Open should create the target directory when it does not exist")
	t.Cleanup(func() { _ = database.Close() })

	ctx := t.Context()
	offset, err := database.Append(ctx, "source:test", "key-1", []byte(`{"v":1}`))
	require.NoError(t, err)

	msgs, next, err := database.ReadFrom(ctx, 0, 10)
	require.NoError(t, err)
	require.Len(t, msgs, 1)
	assert.Equal(t, "key-1", msgs[0].Key)
	assert.Equal(t, offset, next)
}
