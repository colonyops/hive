package events_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/pipeline/events"
)

func TestRelayedEventsRoundTrip(t *testing.T) {
	t.Parallel()
	for _, e := range []events.Event{
		events.LogAppended{NextOffset: 42},
		events.InboxUpdated{},
		events.ActivityAppended{ID: 7},
		events.JobsUpdated{JobID: 3},
		events.FlowsUpdated{Reason: "reload"},
		events.ActionsUpdated{Count: 2},
		events.AgentWorkspacesUpdated{Count: 1},
		events.AgentChatsUpdated{},
		events.SchedulesUpdated{Workspace: "ops"},
		events.ConnectionUpdated{Provider: "github"},
		events.NotificationRaised{ProfileID: "work", ItemID: 9, Title: "t", InApp: true},
		events.NotificationRequested{Title: "t", Body: "b", Sound: true, Data: map[string]any{"profileId": "work"}},
	} {
		payload, err := json.Marshal(e)
		require.NoError(t, err)
		got, err := events.Decode(events.Name(e), payload)
		require.NoError(t, err)
		assert.Equal(t, e, got)
	}
	assert.Len(t, events.RelayedNames(), 12)
}

func TestDecodeRefusesAnEventThatIsNotRelayed(t *testing.T) {
	t.Parallel()
	_, err := events.Decode(events.Name(events.MenuBarUpdated{}), []byte("{}"))
	require.Error(t, err)
}

func TestSubscribeRelayedFiltersByTopic(t *testing.T) {
	t.Parallel()
	bus := events.New(zerolog.Nop())
	defer bus.Close()
	got := make(chan events.Event, 4)
	cancel := events.SubscribeRelayed(t.Context(), bus, "test", []string{"inbox.updated"}, func(_ context.Context, e events.Event) { got <- e })
	defer cancel()

	bus.Publish(t.Context(), events.FlowsUpdated{})
	bus.Publish(t.Context(), events.MenuBarUpdated{})
	bus.Publish(t.Context(), events.InboxUpdated{})
	select {
	case e := <-got:
		assert.Equal(t, events.InboxUpdated{}, e)
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	select {
	case e := <-got:
		t.Fatalf("unexpected %T", e)
	case <-time.After(50 * time.Millisecond):
	}
}
