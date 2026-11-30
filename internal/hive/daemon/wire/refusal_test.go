package wire_test

import (
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/daemon/wire"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
)

func TestRefusalsKeepTheirKindAcrossTheWire(t *testing.T) {
	t.Parallel()
	for _, kind := range []ops.Kind{ops.KindInvalid, ops.KindNotFound, ops.KindConflict, ops.KindUnavailable, ops.KindUnauthenticated, ops.KindInternal} {
		sent := refusal.Wrap(errors.New("cause"), kind, "action %q", "open")
		got, ok := errors.AsType[*refusal.Error](wire.RefusalFromConnect(wire.RefusalToConnect(sent)))
		require.True(t, ok, kind)
		assert.Equal(t, kind, got.Kind)
		assert.Equal(t, `action "open": cause`, got.Msg)
	}
}

func TestAnErrorThatIsNotARefusalIsInternal(t *testing.T) {
	t.Parallel()
	assert.Equal(t, connect.CodeInternal, connect.CodeOf(wire.RefusalToConnect(errors.New("boom"))))
}

func TestATransportFailureIsNotARefusal(t *testing.T) {
	t.Parallel()
	err := wire.RefusalFromConnect(connect.NewError(connect.CodeUnavailable, errors.New("dial unix: connection refused")))
	_, isRefusal := errors.AsType[*refusal.Error](err)
	assert.False(t, isRefusal)
}
