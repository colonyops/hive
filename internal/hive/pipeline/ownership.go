package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/hive/pipeline/store/queries"
)

// Ownership is this process's claim on the pipeline of one state directory.
// The host claims it right after it opens the database and releases it after
// it closes the database, so no write from this process lands after another
// process takes over.
type Ownership struct {
	logger zerolog.Logger
	dir    string
	db     *queries.DB

	held atomic.Pointer[HeldError]
	mu   sync.Mutex
	lock *Lock
}

// Claim takes the pipeline lock for stateDir. A held lock is not an error: the
// process is then a reader. An owner compacts the database and recovers
// interrupted commands, because both rewrite rows another process may be
// using.
func Claim(ctx context.Context, logger zerolog.Logger, stateDir string, db *queries.DB) (*Ownership, error) {
	o := &Ownership{logger: logger, dir: stateDir, db: db}
	lock, err := AcquireLock(ctx, stateDir)
	if held, ok := errors.AsType[*HeldError](err); ok {
		o.held.Store(held)
		logger.Warn().Int("owner_pid", held.PID).Msg("another process owns the pipeline on this data directory; ingest is paused here")
		return o, nil
	}
	if err != nil {
		return nil, err
	}
	compactAtStartup(ctx, db, queries.DatabasePath(stateDir), logger)
	if err := db.RecoverInterruptedOutputCommands(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("recover interrupted commands: %w", err), lock.Release())
	}
	o.lock = lock
	return o, nil
}

// Owns reports whether this process polls sources, runs flows and dispatches
// actions.
func (o *Ownership) Owns() bool { return o.held.Load() == nil }

// OwnerPID returns the pid of the process that owns the pipeline, or 0 when
// another process owns it and its pid is unknown.
func (o *Ownership) OwnerPID() int {
	if held := o.held.Load(); held != nil {
		return held.PID
	}
	return os.Getpid()
}

// Refusal is empty in the owner, and otherwise says who owns the pipeline,
// for the errors a reader returns.
func (o *Ownership) Refusal() string {
	if held := o.held.Load(); held != nil {
		return held.Error()
	}
	return ""
}

// Release gives up the lock. It is safe to call more than once and on a
// reader.
func (o *Ownership) Release() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := o.lock.Release(); err != nil {
		return fmt.Errorf("release pipeline lock: %w", err)
	}
	return nil
}

// await blocks until the lock is free and takes it. The previous owner is
// gone, so whatever it left running is interrupted, exactly as at an owner's
// start. The process stays a reader until adopt.
func (o *Ownership) await(ctx context.Context) (*Lock, error) {
	lock, err := WaitLock(ctx, o.dir)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		_ = lock.Release()
		return nil, ctx.Err()
	}
	if err := o.db.RecoverInterruptedOutputCommands(ctx); err != nil {
		o.logger.Warn().Err(err).Msg("recover interrupted commands on pipeline takeover")
	}
	return lock, nil
}

func (o *Ownership) adopt(lock *Lock) {
	o.mu.Lock()
	o.lock = lock
	o.mu.Unlock()
	o.held.Store(nil)
}
