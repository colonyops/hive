package app

import (
	"testing"

	"github.com/colonyops/hive/internal/domain/messaging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMessagesUnavailable(t *testing.T) {
	t.Parallel()
	_, err := newMessagesService(nil).Browse(t.Context(), messaging.BrowseFilter{})
	assert.Equal(t, KindUnavailable, KindOf(err))
}

func TestMessagesBrowse(t *testing.T) {
	h := newHiveHarness(t, engineOptions{})
	svc := newMessagesService(h.engine)
	ctx := t.Context()
	page, err := svc.Browse(ctx, messaging.BrowseFilter{})
	require.NoError(t, err)
	assert.Empty(t, page.Messages)
	assert.False(t, page.More)

	for range 3 {
		_, err = h.engine.Messages().Publish(ctx, messaging.Message{Sender: "alice", Payload: "hello"}, []string{"agent.bob.inbox"})
		require.NoError(t, err)
	}
	page, err = svc.Browse(ctx, messaging.BrowseFilter{Limit: 2})
	require.NoError(t, err)
	require.Len(t, page.Messages, 2)
	assert.True(t, page.More)
	assert.Equal(t, []string{"agent.bob.inbox"}, page.Topics)
	older, err := svc.Browse(ctx, messaging.BrowseFilter{Limit: 2, BeforeID: page.Messages[1].ID, BeforeCreatedAt: page.Messages[1].CreatedAt})
	require.NoError(t, err)
	require.Len(t, older.Messages, 1)
	assert.False(t, older.More)
	assert.NotEqual(t, page.Messages[0].ID, older.Messages[0].ID)
	unread, err := h.engine.Messages().GetUnread(ctx, "bob", "agent.bob.inbox")
	require.NoError(t, err)
	assert.Len(t, unread, 3)

	_, err = svc.Browse(ctx, messaging.BrowseFilter{Kind: "invalid"})
	assert.Equal(t, KindInvalid, KindOf(err))
	page, err = svc.Browse(ctx, messaging.BrowseFilter{Limit: -1})
	require.NoError(t, err)
	assert.Len(t, page.Messages, 3)
}
