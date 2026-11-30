package chats

import (
	"errors"
	"fmt"

	"github.com/colonyops/hive/internal/ops"
	tmuxcc "github.com/colonyops/hive/internal/platform/tmux/control"
)

// Error is a refusal with a kind from the ops vocabulary. Its text is the
// message and then the cause, which is what the desktop shows and what a
// schedule run records. ops.Error leaves the cause out of its text, so it does
// not fit here.
type Error struct {
	Kind ops.Kind
	Msg  string
	Err  error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Msg
	}
	return e.Msg + ": " + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

func errorf(kind ops.Kind, format string, args ...any) *Error {
	return &Error{Kind: kind, Msg: fmt.Sprintf(format, args...)}
}

func wrap(err error, kind ops.Kind, format string, args ...any) error {
	if err == nil {
		return nil
	}
	return &Error{Kind: kind, Msg: fmt.Sprintf(format, args...), Err: err}
}

// KindOf answers the kind of a chats refusal, and internal for any other error.
func KindOf(err error) ops.Kind {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Kind
	}
	return ops.KindInternal
}

func terminalError(err error, format string, args ...any) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, tmuxcc.ErrLaunchPending):
		return &Error{Kind: ops.KindConflict, Msg: fmt.Sprintf(format, args...) + ": " + err.Error(), Err: err}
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
