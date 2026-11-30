package pipeline_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/pipeline"
)

func TestSecondAcquireReportsTheOwnerPID(t *testing.T) {
	dir := t.TempDir()
	owner, err := pipeline.AcquireLock(t.Context(), dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = owner.Release() })

	_, err = pipeline.AcquireLock(t.Context(), dir)
	var held *pipeline.HeldError
	require.ErrorAs(t, err, &held)
	assert.Equal(t, os.Getpid(), held.PID)
}

func TestReleaseLetsTheNextProcessOwn(t *testing.T) {
	dir := t.TempDir()
	first, err := pipeline.AcquireLock(t.Context(), dir)
	require.NoError(t, err)
	require.NoError(t, first.Release())
	require.NoError(t, first.Release())

	second, err := pipeline.AcquireLock(t.Context(), dir)
	require.NoError(t, err)
	require.NoError(t, second.Release())
}

func TestAcquireCreatesTheStateDirectory(t *testing.T) {
	dir := t.TempDir() + "/desktop"
	lock, err := pipeline.AcquireLock(t.Context(), dir)
	require.NoError(t, err)
	require.NoError(t, lock.Release())
	assert.FileExists(t, pipeline.LockPath(dir))
}

func TestNilLockReleaseIsANoOp(t *testing.T) {
	var lock *pipeline.Lock
	assert.NoError(t, lock.Release())
}

func TestWaitTakesTheLockWhenTheOwnerReleases(t *testing.T) {
	dir := t.TempDir()
	owner, err := pipeline.AcquireLock(t.Context(), dir)
	require.NoError(t, err)

	got := make(chan *pipeline.Lock, 1)
	go func() {
		lock, err := pipeline.WaitLock(t.Context(), dir)
		assert.NoError(t, err)
		got <- lock
	}()
	require.NoError(t, owner.Release())
	lock := <-got
	require.NotNil(t, lock)
	require.NoError(t, lock.Release())
}

func TestWaitStopsWithTheContext(t *testing.T) {
	dir := t.TempDir()
	owner, err := pipeline.AcquireLock(t.Context(), dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = owner.Release() })

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = pipeline.WaitLock(ctx, dir)
	assert.ErrorIs(t, err, context.Canceled)
}
