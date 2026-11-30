package pipeline_test

import (
	"context"
	"math"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/pipeline"
	"github.com/colonyops/hive/internal/hive/pipeline/actions"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
	"github.com/colonyops/hive/internal/hive/pipeline/flow"
	"github.com/colonyops/hive/internal/hive/pipeline/store/queries"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/platform/execenv"
)

// fakeComponent counts atomically, because a takeover starts it on the
// Runner's goroutine.
type fakeComponent struct{ started, stopped atomic.Int32 }

func (c *fakeComponent) Start(_ context.Context) { c.started.Add(1) }
func (c *fakeComponent) Stop()                   { c.stopped.Add(1) }

// node is one process on a state directory: its own database handle, its
// claim and its Runner.
type node struct {
	runner *pipeline.Runner
	own    *pipeline.Ownership
	db     *queries.DB
	bus    *events.Bus
}

// shutdown runs the host's order: stop, close, close the database, then
// release the claim.
func (n node) shutdown(t *testing.T) {
	t.Helper()
	n.runner.Stop()
	n.runner.Close()
	require.NoError(t, n.db.Close())
	require.NoError(t, n.own.Release())
}

func newNode(t *testing.T, stateDir string, mock bool) node {
	t.Helper()
	db, err := queries.Open(t.Context(), stateDir, queries.DefaultOpenOptions())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	own, err := pipeline.Claim(t.Context(), zerolog.Nop(), stateDir, db)
	require.NoError(t, err)
	t.Cleanup(func() { _ = own.Release() })

	bus := events.New(zerolog.Nop())
	t.Cleanup(bus.Close)
	actionStore := actions.NewActionStore(filepath.Join(t.TempDir(), "actions.yml"))
	r := pipeline.New(t.Context(), zerolog.Nop(), pipeline.Config{
		Ownership:    own,
		DB:           db,
		Stores:       stores.New(db, stores.Options{}),
		Bus:          bus,
		Flows:        flow.NewFlowStore(t.TempDir(), actions.NewRefs(actionStore)),
		Actions:      actionStore,
		Env:          execenv.NewResolver(execenv.Options{}),
		PollInterval: time.Hour,
		Mock:         mock,
	}, pipeline.Ports{})
	return node{runner: r, own: own, db: db, bus: bus}
}

func queuedJob(t *testing.T, db *queries.DB) {
	t.Helper()
	_, err := db.InsertJob(t.Context(), queries.InsertJobParams{CreatedAt: 1, UpdatedAt: 1, Status: "queued", Label: "unlinked"})
	require.NoError(t, err)
}

func jobStatus(t *testing.T, db *queries.DB) string {
	t.Helper()
	jobs, err := db.ListJobs(t.Context(), queries.ListJobsParams{ID: math.MaxInt64, Limit: 10})
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	return jobs[0].Status
}

// TestRunnerLifecycle runs the live configuration -- producer, output worker,
// retention, engine and an owned component -- and checks that the shutdown
// leaves no goroutine behind and frees the lock.
func TestRunnerLifecycle(t *testing.T) {
	settle()
	before := goruntime.NumGoroutine()

	stateDir := t.TempDir()
	n := newNode(t, stateDir, false)
	require.True(t, n.runner.OwnsPipeline())
	require.NotNil(t, n.runner.Producer())
	component := &fakeComponent{}
	n.runner.Own(component)

	require.NoError(t, n.runner.Start(t.Context()))
	n.runner.PublishLogAppended(0)
	n.shutdown(t)
	n.runner.Close()
	require.NoError(t, n.own.Release(), "Close and Release are safe to call twice")
	assert.Equal(t, int32(1), component.started.Load())
	assert.Equal(t, int32(1), component.stopped.Load())

	lock, err := pipeline.AcquireLock(t.Context(), stateDir)
	require.NoError(t, err)
	require.NoError(t, lock.Release())
	n.bus.Close()

	after := goruntime.NumGoroutine()
	for range 500 {
		if after <= before {
			break
		}
		time.Sleep(20 * time.Millisecond)
		after = goruntime.NumGoroutine()
	}
	if after > before {
		buf := make([]byte, 1<<20)
		t.Log(string(buf[:goruntime.Stack(buf, true)]))
	}
	assert.LessOrEqual(t, after, before, "the shutdown leaked a goroutine")
}

func TestMockRunnerHasNoProducer(t *testing.T) {
	n := newNode(t, t.TempDir(), true)
	t.Cleanup(func() { n.shutdown(t) })
	assert.Nil(t, n.runner.Producer())
	assert.NotNil(t, n.runner.Worker(), "the worker still runs explicit confirmations")
}

func TestClaimRecoversOnlyInTheOwner(t *testing.T) {
	stateDir := t.TempDir()
	owner := newNode(t, stateDir, true)
	require.True(t, owner.own.Owns())
	queuedJob(t, owner.db)

	reader := newNode(t, stateDir, true)
	assert.False(t, reader.own.Owns())
	assert.Equal(t, os.Getpid(), reader.own.OwnerPID())
	assert.Contains(t, reader.own.Refusal(), "owned by pid")
	assert.Equal(t, "queued", jobStatus(t, reader.db), "a reader leaves the owner's work alone")

	owner.shutdown(t)
	reader.shutdown(t)
	next := newNode(t, stateDir, true)
	require.True(t, next.own.Owns())
	assert.Equal(t, "failed", jobStatus(t, next.db), "the next owner recovers what the last one left")
}

func TestReaderTakesOverWhenTheOwnerReleases(t *testing.T) {
	stateDir := t.TempDir()
	owner := newNode(t, stateDir, true)
	require.NoError(t, owner.runner.Start(t.Context()))

	reader := newNode(t, stateDir, true)
	component := &fakeComponent{}
	reader.runner.Own(component)
	var tookOver atomic.Bool
	reader.runner.OnTakeover(func(context.Context) { tookOver.Store(reader.runner.OwnsPipeline()) })
	require.NoError(t, reader.runner.Start(t.Context()))
	assert.Zero(t, component.started.Load(), "a reader does not run owned components")
	queuedJob(t, reader.db)

	owner.runner.Stop()
	owner.runner.Close()
	assert.Never(t, reader.runner.OwnsPipeline, 200*time.Millisecond, 20*time.Millisecond, "the lock holds until the owner releases it")
	require.NoError(t, owner.db.Close())
	require.NoError(t, owner.own.Release())

	assert.Eventually(t, reader.runner.OwnsPipeline, 5*time.Second, 20*time.Millisecond, "a reader takes over when the owner releases")
	assert.Empty(t, reader.own.Refusal())
	assert.Equal(t, "failed", jobStatus(t, reader.db), "the new owner recovers what the old one left")
	assert.Equal(t, int32(1), component.started.Load())
	assert.Eventually(t, tookOver.Load, 5*time.Second, 20*time.Millisecond, "the takeover hook runs once this process owns the pipeline")

	next := newNode(t, stateDir, true)
	assert.False(t, next.runner.OwnsPipeline())
	require.NoError(t, next.runner.Start(t.Context()))
	next.shutdown(t)
	reader.shutdown(t)
}

// settle waits for goroutines left over from earlier tests in this package to
// exit, so the baseline is this test's own.
func settle() {
	baseline := goruntime.NumGoroutine()
	for range 50 {
		time.Sleep(10 * time.Millisecond)
		current := goruntime.NumGoroutine()
		if current >= baseline {
			return
		}
		baseline = current
	}
}
