// Package inboxapi is the seam the engine's inbox and action operations call:
// the process that owns the inbox pipeline serves it, and every other process
// reaches that owner through it.
package inboxapi

import (
	"context"
	"encoding/json"
	"time"

	"github.com/colonyops/hive/internal/hive/pipeline/actions"
	"github.com/colonyops/hive/internal/hive/pipeline/dispatch"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	actionops "github.com/colonyops/hive/internal/ops/actions"
	"github.com/colonyops/hive/internal/ops/inbox"
)

// API answers the inbox operations. Every error it returns is an *ops.Error.
type API interface {
	FeedList(ctx context.Context, in inbox.FeedListIn) (Feeds, error)
	InboxList(ctx context.Context, in inbox.InboxListIn) (Items, error)
	InboxEventList(ctx context.Context, in inbox.InboxEventListIn) (Events, error)
	InboxSessionList(ctx context.Context, in inbox.InboxSessionListIn) (ItemSessions, error)
	InboxItemUpdate(ctx context.Context, in inbox.InboxItemUpdateIn) (stores.InboxItem, error)
	SourceRefresh(ctx context.Context) (Refresh, error)
	ActionList(ctx context.Context) (ActionCatalog, error)
	ActionRunList(ctx context.Context, in actionops.ActionRunListIn) (ActionRuns, error)
	ActionRunGet(ctx context.Context, in actionops.ActionRunGetIn) (ActionRun, error)
}

// Feed is one feed and what has landed in it. Name comes from the graph and
// the counts from inbox membership, so a feed can list with either half
// missing.
type Feed struct {
	ID string `json:"id"`
	// Declared is false for a feed that only inbox rows still claim: its node
	// was removed from the graph but its items were never reassigned.
	Declared bool   `json:"declared"`
	Name     string `json:"name,omitempty"`
	Total    int64  `json:"total"`
	Unread   int64  `json:"unread"`
	Archived int64  `json:"archived"`
}

type Feeds struct {
	Feeds []Feed `json:"feeds"`
}

// Item is the store view plus the feed that claims the item. Payload shadows
// the embedded field so a summary listing can omit it: it is the one field
// whose size the source decides, and a listing repeats it per item.
type Item struct {
	stores.InboxItem
	FeedID  string           `json:"feedId"`
	Payload *json.RawMessage `json:"payload,omitempty"`
}

type Items struct {
	Items  []Item `json:"items"`
	Detail string `json:"detail"`
}

// Event drops its raw detail at summary, for the reason Item drops a payload.
type Event struct {
	stores.InboxEvent
	Detail *json.RawMessage `json:"detail,omitempty"`
}

type Events struct {
	Events []Event `json:"events"`
	Detail string  `json:"detail"`
}

// ItemSession is a hive session an inbox item started, as hive reports it now.
type ItemSession struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	Repo      string    `json:"repo"`
	State     string    `json:"state"`
	Tags      []string  `json:"tags"`
	Running   bool      `json:"running"`
	CreatedAt time.Time `json:"createdAt"`
}

type ItemSessions struct {
	Sessions []ItemSession `json:"sessions"`
}

type Refresh struct {
	Sources  int `json:"sources"  jsonschema:"Number of sources that ran this tick."`
	Appended int `json:"appended" jsonschema:"Number of inbox items appended across all sources."`
	Failed   int `json:"failed"   jsonschema:"Number of sources that failed this tick."`
}

// ActionCatalog is the actions catalog as the owner holds it. An actions.yml
// that fails to parse leaves the previous catalog in effect, so Valid and
// Error are what tell an editor whether its write was accepted, and Path
// names the file to fix.
type ActionCatalog struct {
	Path    string                   `json:"path"`
	Valid   bool                     `json:"valid"`
	Error   string                   `json:"error"`
	Actions []actions.EditableAction `json:"actions"`
}

type ActionRunSummary struct {
	ID         int64  `json:"id"`
	ActionID   string `json:"actionId"`
	Label      string `json:"label"`
	Type       string `json:"type,omitempty"`
	Status     string `json:"status"`
	Attempts   int64  `json:"attempts"`
	Lane       string `json:"lane"`
	Rerun      bool   `json:"rerun"`
	Key        string `json:"key"`
	CreatedAt  int64  `json:"createdAt"`
	StartedAt  int64  `json:"startedAt,omitempty"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
	Error      string `json:"error,omitempty"`
	ProfileID  string `json:"profileId,omitempty"`
	ItemID     int64  `json:"itemId,omitempty"`
	ItemTitle  string `json:"itemTitle,omitempty"`
}

type ActionRuns struct {
	Runs []ActionRunSummary `json:"runs"`
}

type ActionRunLogLine struct {
	ID      int64  `json:"id"`
	Attempt int64  `json:"attempt"`
	Stream  string `json:"stream"`
	Text    string `json:"text"`
	At      int64  `json:"at"`
}

type ActionRunLogPage struct {
	Lines       []ActionRunLogLine `json:"lines"`
	NextAfterID int64              `json:"nextAfterId"`
	More        bool               `json:"more"`
}

type ActionRun struct {
	Run    ActionRunSummary       `json:"run"`
	Result dispatch.ActionRunView `json:"result"`
	Log    ActionRunLogPage       `json:"log"`
}
