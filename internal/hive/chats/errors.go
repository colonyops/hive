package chats

import (
	"errors"

	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
	tmuxcc "github.com/colonyops/hive/internal/platform/tmux/control"
)

// Error is a chats refusal.
type Error = refusal.Error

func errorf(kind ops.Kind, format string, args ...any) *Error {
	return refusal.Errorf(kind, format, args...)
}

func wrap(err error, kind ops.Kind, format string, args ...any) error {
	return refusal.Wrap(err, kind, format, args...)
}

// KindOf answers the kind of a chats refusal, and internal for any other error.
func KindOf(err error) ops.Kind { return refusal.KindOf(err) }

func terminalError(err error, format string, args ...any) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, tmuxcc.ErrLaunchPending):
		return wrap(err, ops.KindConflict, format, args...)
	case errors.Is(err, tmuxcc.ErrUnavailable):
		return wrap(err, ops.KindUnavailable, format, args...)
	case errors.Is(err, tmuxcc.ErrInvalidSize), errors.Is(err, tmuxcc.ErrInvalidName),
		errors.Is(err, tmuxcc.ErrInvalidPosition), errors.Is(err, tmuxcc.ErrInvalidDirection):
		return wrap(err, ops.KindInvalid, format, args...)
	case errors.Is(err, tmuxcc.ErrNotAttached), errors.Is(err, tmuxcc.ErrUnknownWindow), errors.Is(err, tmuxcc.ErrUnknownPane):
		return wrap(err, ops.KindNotFound, format, args...)
	default:
		return wrap(err, ops.KindInternal, format, args...)
	}
}
