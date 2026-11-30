// Package refusal is the error a service under internal/hive returns when it
// refuses a request: a kind from the ops vocabulary, a message and the cause.
// Its text is the message and then the cause, which is what the desktop shows
// and what a schedule run records. ops.Error leaves the cause out of its text,
// so it does not fit here.
package refusal

import (
	"errors"
	"fmt"

	"github.com/colonyops/hive/internal/ops"
)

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

func Errorf(kind ops.Kind, format string, args ...any) *Error {
	return &Error{Kind: kind, Msg: fmt.Sprintf(format, args...)}
}

// Wrap answers nil for a nil err, so a call can wrap a store result directly.
func Wrap(err error, kind ops.Kind, format string, args ...any) error {
	if err == nil {
		return nil
	}
	return &Error{Kind: kind, Msg: fmt.Sprintf(format, args...), Err: err}
}

// KindOf answers the kind of a refusal, and internal for any other error.
func KindOf(err error) ops.Kind {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Kind
	}
	return ops.KindInternal
}

// ToOps gives a refusal its ops kind with the cause in the message, for the
// MCP wire. Any other error is left for the mount's own mapping.
func ToOps(err error) error {
	if e, ok := errors.AsType[*Error](err); ok {
		return ops.Wrap(e.Kind, err, "%s", err.Error())
	}
	return err
}
