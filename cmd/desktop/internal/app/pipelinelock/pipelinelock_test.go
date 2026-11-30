package pipelinelock_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/cmd/desktop/internal/app/pipelinelock"
)

func TestSecondAcquireReportsTheOwnerPID(t *testing.T) {
	dir := t.TempDir()
	owner, err := pipelinelock.Acquire(t.Context(), dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = owner.Release() })

	_, err = pipelinelock.Acquire(t.Context(), dir)
	var held *pipelinelock.HeldError
	require.ErrorAs(t, err, &held)
	assert.Equal(t, os.Getpid(), held.PID)
}

func TestReleaseLetsTheNextProcessOwn(t *testing.T) {
	dir := t.TempDir()
	first, err := pipelinelock.Acquire(t.Context(), dir)
	require.NoError(t, err)
	require.NoError(t, first.Release())
	require.NoError(t, first.Release())

	second, err := pipelinelock.Acquire(t.Context(), dir)
	require.NoError(t, err)
	require.NoError(t, second.Release())
}

func TestAcquireCreatesTheStateDirectory(t *testing.T) {
	dir := t.TempDir() + "/desktop"
	lock, err := pipelinelock.Acquire(t.Context(), dir)
	require.NoError(t, err)
	require.NoError(t, lock.Release())
	assert.FileExists(t, pipelinelock.Path(dir))
}

func TestNilLockReleaseIsANoOp(t *testing.T) {
	var lock *pipelinelock.Lock
	assert.NoError(t, lock.Release())
}
