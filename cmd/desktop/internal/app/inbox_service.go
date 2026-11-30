package app

import (
	"context"

	"github.com/colonyops/hive/internal/hive/pipeline"
	"github.com/colonyops/hive/internal/hive/pipeline/actions"
	"github.com/colonyops/hive/internal/hive/pipeline/dispatch"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
)

// InboxService is the durable inbox as a reader and triager sees it: the item
// views the sidebar renders and the explicit action invocations a user
// confirms from the detail pane. pipeline.Inbox does the work.
type InboxService struct {
	inbox   *pipeline.Inbox
	invoker actionInvoker
}

// actionInvoker runs a confirmed action where the pipeline runs.
type actionInvoker interface {
	InvokeAction(ctx context.Context, req pipeline.InvokeActionRequest) (dispatch.ActionRunView, error)
}

func newInboxService(inbox *pipeline.Inbox) *InboxService {
	return &InboxService{inbox: inbox, invoker: inbox}
}

func (s *InboxService) ListByFeed(ctx context.Context, profileID, feedID string, limit int) ([]stores.InboxItem, error) {
	return fromRefusal1(s.inbox.ListByFeed(ctx, profileID, feedID, limit))
}

func (s *InboxService) ListArchivedByFeed(ctx context.Context, profileID, feedID string, limit int) ([]stores.InboxItem, error) {
	return fromRefusal1(s.inbox.ListArchivedByFeed(ctx, profileID, feedID, limit))
}

// ListTrash returns unrouted and ignored items for the Trash view.
func (s *InboxService) ListTrash(ctx context.Context, profileID string, limit int) ([]stores.InboxItem, error) {
	return fromRefusal1(s.inbox.ListTrash(ctx, profileID, limit))
}

// Feed returns the claiming feed, or empty for an unrouted item.
func (s *InboxService) Feed(ctx context.Context, profileID string, itemID int64) (string, error) {
	return fromRefusal1(s.inbox.Feed(ctx, profileID, itemID))
}

func (s *InboxService) Feeds(ctx context.Context, itemIDs []int64) (map[int64]string, error) {
	return fromRefusal1(s.inbox.Feeds(ctx, itemIDs))
}

// Events returns KindNotFound when the item does not exist; an existing item
// can have an empty event list.
func (s *InboxService) Events(ctx context.Context, itemID int64, limit int) ([]stores.InboxEvent, error) {
	return fromRefusal1(s.inbox.Events(ctx, itemID, limit))
}

func (s *InboxService) SetUnread(ctx context.Context, itemID, revision int64, unread bool) (stores.InboxItem, error) {
	return fromRefusal1(s.inbox.SetUnread(ctx, itemID, revision, unread))
}

// MarkRead clears unread in one feed, or the whole profile when feedID is
// empty. Archived and ignored items retain their state.
func (s *InboxService) MarkRead(ctx context.Context, profileID, feedID string) (int64, error) {
	return fromRefusal1(s.inbox.MarkRead(ctx, profileID, feedID))
}

func (s *InboxService) ToggleArchived(ctx context.Context, itemID, revision int64) (stores.InboxItem, error) {
	return fromRefusal1(s.inbox.ToggleArchived(ctx, itemID, revision))
}

func (s *InboxService) ToggleIgnored(ctx context.Context, itemID, revision int64) (stores.InboxItem, error) {
	return fromRefusal1(s.inbox.ToggleIgnored(ctx, itemID, revision))
}

func (s *InboxService) FeedCounts(ctx context.Context, profileID string) ([]stores.FeedCount, error) {
	return fromRefusal1(s.inbox.FeedCounts(ctx, profileID))
}

// ListItems returns inbox items newest-first, optionally scoped to a profile
// (empty matches all), unfiltered by feed or triage — a debug/observation read.
func (s *InboxService) ListItems(ctx context.Context, profileID string, limit int) ([]stores.InboxItem, error) {
	return fromRefusal1(s.inbox.ListItems(ctx, profileID, limit))
}

// FindItems returns every inbox item sharing an external id, optionally scoped
// to a profile (empty profileID matches all). The same external id can exist
// across profiles and source scopes, hence a slice.
func (s *InboxService) FindItems(ctx context.Context, profileID, externalID string) ([]stores.InboxItem, error) {
	return fromRefusal1(s.inbox.FindItems(ctx, profileID, externalID))
}

// ActionViews returns the configured actions applicable to an inbox item:
// shown-in-detail, applies_to matches the item's canonical kind, and every
// hard template capability is satisfiable for the item's payload.
func (s *InboxService) ActionViews(ctx context.Context, itemID int64) ([]actions.View, error) {
	return fromRefusal1(s.inbox.ActionViews(ctx, itemID))
}

// NewSessionDraft projects ordered inbox items into one prefilled New Session form.
func (s *InboxService) NewSessionDraft(ctx context.Context, itemIDs []int64) (dispatch.SessionDraft, error) {
	return fromRefusal1(s.inbox.NewSessionDraft(ctx, itemIDs))
}

// InvokeActionRequest is one explicit, user-confirmed action invocation.
type InvokeActionRequest struct {
	ActionID string
	ItemID   int64
	Input    dispatch.ActionInvocationInput
}

// InvokeAction records the user's explicit confirmation and executes.
//
// It carries the whole authorization chain: the item must decode, the action
// must exist in the catalog, be shown in the detail pane, apply to the item's
// kind, and the item must have an id. Executable configuration is always
// re-resolved from the catalog rather than taken from the caller.
func (s *InboxService) InvokeAction(ctx context.Context, req InvokeActionRequest) (dispatch.ActionRunView, error) {
	return fromRefusal1(s.invoker.InvokeAction(ctx, pipeline.InvokeActionRequest(req)))
}

// RenderClipboardAction renders one clipboard action once per ordered item and
// joins the entries into the single block the desktop writes to the clipboard.
// It never enqueues an output command, so copying remains repeatable.
func (s *InboxService) RenderClipboardAction(ctx context.Context, actionID string, itemIDs []int64, inputs map[string]string) (string, error) {
	return fromRefusal1(s.inbox.RenderClipboardAction(ctx, actionID, itemIDs, inputs))
}

// NodeRuns returns up to limit of a flow's most recent node_run rows, newest
// first, for the canvas's live per-node status and recent activity list.
func (s *InboxService) NodeRuns(ctx context.Context, flowID string, limit int) ([]stores.NodeRunRecord, error) {
	return fromRefusal1(s.inbox.NodeRuns(ctx, flowID, limit))
}

func (s *InboxService) ActionRun(ctx context.Context, commandID int64) (dispatch.ActionRunView, error) {
	return fromRefusal1(s.inbox.ActionRun(ctx, commandID))
}

type ActionRunLocation struct {
	ItemID    int64  `json:"itemId"`
	ProfileID string `json:"profileId"`
	FeedID    string `json:"feedId,omitempty"`
}

func (s *InboxService) ActionRunLocation(ctx context.Context, commandID int64) (ActionRunLocation, error) {
	loc, err := s.inbox.ActionRunLocation(ctx, commandID)
	return ActionRunLocation(loc), fromRefusal(err)
}
