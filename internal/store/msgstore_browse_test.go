package store

import (
	"testing"
	"time"

	"github.com/colonyops/hive/internal/domain/messaging"
	"github.com/colonyops/hive/internal/store/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMessageBrowseFilters(t *testing.T) {
	t.Parallel()
	store := NewMessageStore(db.OpenForTest(t), 0)
	ctx := t.Context()
	for _, msg := range []messaging.Message{
		{Topic: "agent.bob.inbox", Sender: "alice", SessionID: "session-a", Payload: "Build 100% complete", CreatedAt: time.Unix(10, 0)},
		{Topic: "build.events", Sender: "hive-desktop", Payload: "Deploy _ready_", CreatedAt: time.Unix(20, 0)},
		{Topic: "agent.alice.inbox", Sender: "bob", Payload: "Thanks", CreatedAt: time.Unix(30, 0)},
	} {
		_, err := store.Publish(ctx, msg, []string{msg.Topic})
		require.NoError(t, err)
	}
	for _, tc := range []struct {
		name   string
		filter messaging.BrowseFilter
		want   []string
	}{
		{"all newest first", messaging.BrowseFilter{}, []string{"Thanks", "Deploy _ready_", "Build 100% complete"}},
		{"case insensitive", messaging.BrowseFilter{Query: "BUILD"}, []string{"Deploy _ready_", "Build 100% complete"}},
		{"literal percent", messaging.BrowseFilter{Query: "%"}, []string{"Build 100% complete"}},
		{"literal underscore", messaging.BrowseFilter{Query: "_"}, []string{"Deploy _ready_"}},
		{"sender", messaging.BrowseFilter{Sender: "alice"}, []string{"Build 100% complete"}},
		{"exact topic", messaging.BrowseFilter{Topic: "build.events"}, []string{"Deploy _ready_"}},
		{"direct", messaging.BrowseFilter{Kind: "direct"}, []string{"Thanks", "Build 100% complete"}},
		{"other", messaging.BrowseFilter{Kind: "topic"}, []string{"Deploy _ready_"}},
		{"participant either direction", messaging.BrowseFilter{Participant: "bob"}, []string{"Thanks", "Build 100% complete"}},
		{"participant ignores another session sender alias", messaging.BrowseFilter{Participant: "alice"}, []string{"Thanks"}},
		{"participant session", messaging.BrowseFilter{Participant: "session-a"}, []string{"Build 100% complete"}},
		{"combined", messaging.BrowseFilter{Sender: "alice", Kind: "topic"}, []string{}},
		{"missing", messaging.BrowseFilter{Topic: "missing"}, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := store.Browse(ctx, tc.filter)
			require.NoError(t, err)
			got := make([]string, 0, len(rows))
			for _, row := range rows {
				got = append(got, row.Payload)
			}
			assert.Equal(t, tc.want, got)
		})
	}
	unread, err := store.GetUnread(ctx, "observer", "agent.bob.inbox")
	require.NoError(t, err)
	require.Len(t, unread, 1)
}

func TestMessageBrowseCursorSurvivesDeletedRowsAndEqualTimestamps(t *testing.T) {
	t.Parallel()
	store := NewMessageStore(db.OpenForTest(t), 0)
	ctx := t.Context()
	for range 5 {
		_, err := store.Publish(ctx, messaging.Message{Payload: "same time", CreatedAt: time.Unix(100, 123456789)}, []string{"events"})
		require.NoError(t, err)
	}
	var ids []string
	cursor := ""
	var before time.Time
	for range 3 {
		rows, err := store.Browse(ctx, messaging.BrowseFilter{BeforeID: cursor, BeforeCreatedAt: before, Limit: 2})
		require.NoError(t, err)
		require.NotEmpty(t, rows)
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		cursor = rows[len(rows)-1].ID
		before = rows[len(rows)-1].CreatedAt
		_, err = store.db.Conn().ExecContext(ctx, "DELETE FROM messages WHERE id = ?", cursor)
		require.NoError(t, err)
	}
	require.Len(t, ids, 5)
	assert.IsDecreasing(t, ids)
	rows, err := store.Browse(ctx, messaging.BrowseFilter{BeforeID: cursor, BeforeCreatedAt: before, Limit: 2})
	require.NoError(t, err)
	assert.Empty(t, rows)
}
