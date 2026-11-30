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

// refusalKindKey marks a Connect error a server built from a refusal, so the
// client never mistakes a transport failure with the same code for one.
const refusalKindKey = "Hive-Refusal-Kind"

// RefusalToConnect carries a refusal's kind as the Connect code and as error
// metadata, and its text as the message, so RefusalFromConnect rebuilds the
// same kind on the client. Any other error is internal.
func RefusalToConnect(err error) error {
	if err == nil {
		return nil
	}
	if r, ok := errors.AsType[*refusal.Error](err); ok {
		if code, known := kindCodes[r.Kind]; known {
			out := connect.NewError(code, errors.New(r.Error()))
			out.Meta().Set(refusalKindKey, string(r.Kind))
			return out
		}
	}
	return connect.NewError(connect.CodeInternal, err)
}

// RefusalFromConnect turns a refusal that RefusalToConnect sent back into a
// refusal. Everything else, a transport failure included, goes through
// FromConnectError.
func RefusalFromConnect(err error) error {
	if err == nil {
		return nil
	}
	connectErr, ok := errors.AsType[*connect.Error](err)
	if !ok {
		return FromConnectError(err)
	}
	kind := ops.Kind(connectErr.Meta().Get(refusalKindKey))
	if _, known := kindCodes[kind]; !known {
		return FromConnectError(err)
	}
	return &refusal.Error{Kind: kind, Msg: connectErr.Message()}
}
