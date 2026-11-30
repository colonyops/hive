package wire

import (
	"errors"

	"connectrpc.com/connect"

	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
)

var kindCodes = map[ops.Kind]connect.Code{
	ops.KindInvalid:         connect.CodeInvalidArgument,
	ops.KindNotFound:        connect.CodeNotFound,
	ops.KindConflict:        connect.CodeAborted,
	ops.KindUnavailable:     connect.CodeUnavailable,
	ops.KindUnauthenticated: connect.CodeUnauthenticated,
	ops.KindInternal:        connect.CodeInternal,
}

// RefusalToConnect carries a refusal's kind as the Connect code and its text
// as the message, so RefusalFromConnect rebuilds the same kind on the client.
// Any other error is internal.
func RefusalToConnect(err error) error {
	if err == nil {
		return nil
	}
	if r, ok := errors.AsType[*refusal.Error](err); ok {
		if code, known := kindCodes[r.Kind]; known {
			return connect.NewError(code, errors.New(r.Error()))
		}
	}
	return connect.NewError(connect.CodeInternal, err)
}

// RefusalFromConnect turns a Connect error from a call that answers with
// RefusalToConnect back into a refusal. A transport failure, a code with no
// kind, and a non-Connect error pass through FromConnectError.
func RefusalFromConnect(err error) error {
	if err == nil {
		return nil
	}
	connectErr, ok := errors.AsType[*connect.Error](err)
	if !ok {
		return FromConnectError(err)
	}
	for kind, code := range kindCodes {
		if code == connectErr.Code() {
			return &refusal.Error{Kind: kind, Msg: connectErr.Message()}
		}
	}
	return FromConnectError(err)
}
