// Package pipelinelock keeps one pipeline owner per data directory. The owner
// is the only process that polls sources, runs the flow engine, dispatches
// output commands and recovers interrupted ones; any other process on the same
// directory only reads (ADR the-pipeline-has-one-owner-per-data-directory).
package pipelinelock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/colonyops/hive/pkg/flock"
)

// FileName is the lock file inside the desktop state directory.
const FileName = "pipeline.lock"

// HeldError reports that another process owns the pipeline. PID is 0 when the
// owner's pid could not be read.
type HeldError struct {
	PID int
}

func (e *HeldError) Error() string {
	if e.PID == 0 {
		return "pipeline is owned by another process"
	}
	return fmt.Sprintf("pipeline is owned by pid %d", e.PID)
}

// Lock is a held pipeline lock.
type Lock struct {
	unlock func() error
}

// Path returns the lock file path inside dir.
func Path(dir string) string {
	return filepath.Join(dir, FileName)
}

// Acquire takes the pipeline lock for dir without waiting. It returns a
// *HeldError when another process holds it. The lock ends with Release or when
// the process exits, so a crashed owner never strands it.
func Acquire(ctx context.Context, dir string) (*Lock, error) {
	return take(ctx, dir, false)
}

// Wait blocks until the pipeline lock for dir is free and takes it, or returns
// ctx's error.
func Wait(ctx context.Context, dir string) (*Lock, error) {
	return take(ctx, dir, true)
}

func take(ctx context.Context, dir string, wait bool) (*Lock, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create pipeline lock directory: %w", err)
	}
	path := Path(dir)
	unlock, err := flock.Lock(ctx, path, wait)
	if errors.Is(err, flock.ErrLocked) {
		return nil, &HeldError{PID: readPID(path)}
	}
	if err != nil {
		return nil, fmt.Errorf("take pipeline lock: %w", err)
	}
	// The pid only feeds a non-owner's message, and flock is the lock. A reader
	// that reads between the lock and this write sees the previous owner's pid.
	if err := os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600); err != nil {
		return nil, errors.Join(fmt.Errorf("record pipeline owner pid: %w", err), unlock())
	}
	return &Lock{unlock: unlock}, nil
}

// Release gives up the lock. It is safe to call on a nil Lock and more than once.
func (l *Lock) Release() error {
	if l == nil || l.unlock == nil {
		return nil
	}
	unlock := l.unlock
	l.unlock = nil
	return unlock()
}

func readPID(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0
	}
	return pid
}
