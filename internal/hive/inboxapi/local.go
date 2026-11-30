package inboxapi

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/colonyops/hive/internal/hive/pipeline"
	"github.com/colonyops/hive/internal/hive/pipeline/actions"
	"github.com/colonyops/hive/internal/hive/pipeline/flow"
	"github.com/colonyops/hive/internal/hive/pipeline/ingest"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
	actionops "github.com/colonyops/hive/internal/ops/actions"
	"github.com/colonyops/hive/internal/ops/inbox"
)

const (
	defaultItemListLimit  = 200
	defaultEventListLimit = 50
	defaultActionRunTail  = 500
)

// LocalDeps are the pipeline parts the owner serves the inbox from.
type LocalDeps struct {
	Inbox        *pipeline.Inbox
	ActionRuns   *pipeline.ActionRuns
	ItemSessions *pipeline.ItemSessions
	Flows        *flow.FlowStore
	Actions      *actions.ActionStore
	// ActionsPath is the actions.yml an editor fixes when the catalog is invalid.
	ActionsPath string
	Sources     interface {
		RefreshSources(ctx context.Context) (ingest.TickSummary, error)
	}
}

// NewLocal serves the inbox from this process, which owns the pipeline.
func NewLocal(d LocalDeps) API { return local{d: d} }

type local struct{ d LocalDeps }

func profileNotFound(id string) error {
	return ops.Errorf(ops.KindNotFound, "profile %q not found", id)
}

// FeedList reports the union of the feeds the profile's graph declares and the
// feeds inbox rows claim. The counts alone omit a declared feed nothing has
// landed in, which makes an empty feed and a misspelled one the same answer;
// the graph alone hides a feed whose node was deleted out from under its
// items.
func (api local) FeedList(ctx context.Context, in inbox.FeedListIn) (Feeds, error) {
	if in.ProfileID == "" {
		return Feeds{}, ops.Errorf(ops.KindInvalid, "profileId is required")
	}
	counts, err := api.d.Inbox.FeedCounts(ctx, in.ProfileID)
	if err != nil {
		return Feeds{}, refusal.ToOps(err)
	}
	byID := make(map[string]stores.FeedCount, len(counts))
	for _, c := range counts {
		byID[c.FeedID] = c
	}

	f, ok := api.d.Flows.Get(in.ProfileID)
	if !ok && len(counts) == 0 {
		return Feeds{}, profileNotFound(in.ProfileID)
	}

	feeds := make([]Feed, 0, len(f.Nodes)+len(counts))
	for _, node := range f.FeedNodes() {
		id := f.FeedID(node.ID)
		count := byID[id]
		delete(byID, id)
		feeds = append(feeds, Feed{
			ID: id, Declared: true, Name: cmp.Or(node.Name, node.ID),
			Total: count.Total, Unread: count.Unread, Archived: count.Archived,
		})
	}
	for _, id := range slices.Sorted(maps.Keys(byID)) {
		count := byID[id]
		feeds = append(feeds, Feed{ID: id, Total: count.Total, Unread: count.Unread, Archived: count.Archived})
	}
	return Feeds{Feeds: feeds}, nil
}

func (api local) InboxList(ctx context.Context, in inbox.InboxListIn) (Items, error) {
	if in.Feed != "" && in.ProfileID == "" {
		return Items{}, ops.Errorf(ops.KindInvalid, "profileId is required when feed is set")
	}
	if in.Limit < 0 {
		return Items{}, ops.Errorf(ops.KindInvalid, "limit must be positive")
	}
	detail := cmp.Or(in.Detail, ops.DetailSummary)
	limit := cmp.Or(in.Limit, defaultItemListLimit)

	var (
		items []stores.InboxItem
		err   error
	)
	switch {
	case in.ExternalID != "":
		items, err = api.d.Inbox.FindItems(ctx, in.ProfileID, in.ExternalID)
	case in.Feed != "" && in.Archived:
		items, err = api.d.Inbox.ListArchivedByFeed(ctx, in.ProfileID, in.Feed, limit)
	case in.Feed != "":
		items, err = api.d.Inbox.ListByFeed(ctx, in.ProfileID, in.Feed, limit)
	default:
		items, err = api.d.Inbox.ListItems(ctx, in.ProfileID, limit)
	}
	if err != nil {
		return Items{}, refusal.ToOps(err)
	}
	if len(items) == 0 {
		if err := api.explainEmptyScope(ctx, in.ProfileID, in.Feed); err != nil {
			return Items{}, err
		}
	}
	views, err := api.itemsWithFeed(ctx, items, detail)
	if err != nil {
		return Items{}, err
	}
	return Items{Items: views, Detail: detail}, nil
}

// explainEmptyScope turns an empty listing into not_found when the profile or
// feed it named does not exist. It runs only after the query came back empty:
// a profile whose flow file was deleted while its inbox rows survived is a
// state worth being able to read, and gating the query on the graph would hide
// it.
func (api local) explainEmptyScope(ctx context.Context, profile, feed string) error {
	if profile == "" {
		return nil
	}
	f, ok := api.d.Flows.Get(profile)
	if !ok {
		return profileNotFound(profile)
	}
	if feed == "" {
		return nil
	}
	for _, node := range f.FeedNodes() {
		if f.FeedID(node.ID) == feed {
			return nil
		}
	}
	return ops.Errorf(ops.KindNotFound, "profile %q declares no feed %q", profile, feed)
}

func (api local) itemsWithFeed(ctx context.Context, items []stores.InboxItem, detail string) ([]Item, error) {
	ids := make([]int64, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	feeds, err := api.d.Inbox.Feeds(ctx, ids)
	if err != nil {
		return nil, refusal.ToOps(err)
	}
	out := make([]Item, len(items))
	for i, it := range items {
		out[i] = Item{InboxItem: it, FeedID: feeds[it.ID]}
		if detail == ops.DetailFull {
			out[i].Payload = &items[i].Payload
		}
	}
	return out, nil
}

func (api local) InboxEventList(ctx context.Context, in inbox.InboxEventListIn) (Events, error) {
	if in.Limit < 0 {
		return Events{}, ops.Errorf(ops.KindInvalid, "limit must be positive")
	}
	detail := cmp.Or(in.Detail, ops.DetailSummary)
	itemID, err := api.resolveItemID(ctx, in.ItemID, in.ExternalID, in.ProfileID)
	if err != nil {
		return Events{}, err
	}
	events, err := api.d.Inbox.Events(ctx, itemID, cmp.Or(in.Limit, defaultEventListLimit))
	if err != nil {
		return Events{}, refusal.ToOps(err)
	}
	views := make([]Event, len(events))
	for i, event := range events {
		views[i] = Event{InboxEvent: event}
		if detail == ops.DetailFull {
			views[i].Detail = &events[i].Detail
		}
	}
	return Events{Events: views, Detail: detail}, nil
}

// resolveItemID accepts an itemId, or an externalId that resolves to exactly
// one item, so every operation on one item names it the same two ways.
func (api local) resolveItemID(ctx context.Context, itemID int64, externalID, profile string) (int64, error) {
	if itemID != 0 {
		return itemID, nil
	}
	items, err := api.d.Inbox.FindItems(ctx, profile, externalID)
	if err != nil {
		return 0, refusal.ToOps(err)
	}
	switch len(items) {
	case 0:
		return 0, ops.Errorf(ops.KindNotFound, "no item with external id %q", externalID)
	case 1:
		return items[0].ID, nil
	default:
		return 0, ops.Errorf(ops.KindConflict, "external id %q matches %d items; add profileId to disambiguate", externalID, len(items))
	}
}

// InboxSessionList drops, as a side effect, the links a successful hive
// listing cannot account for; a failed listing drops nothing.
func (api local) InboxSessionList(ctx context.Context, in inbox.InboxSessionListIn) (ItemSessions, error) {
	itemID, err := api.resolveItemID(ctx, in.ItemID, in.ExternalID, in.ProfileID)
	if err != nil {
		return ItemSessions{}, err
	}
	views, err := api.d.ItemSessions.List(ctx, itemID)
	if err != nil {
		return ItemSessions{}, refusal.ToOps(err)
	}
	out := ItemSessions{Sessions: make([]ItemSession, 0, len(views))}
	for _, v := range views {
		out.Sessions = append(out.Sessions, ItemSession(v))
	}
	return out, nil
}

// InboxItemUpdate checks the revision once, then writes only the fields that
// change, each against the revision the previous write left.
func (api local) InboxItemUpdate(ctx context.Context, in inbox.InboxItemUpdateIn) (stores.InboxItem, error) {
	item, err := api.d.Inbox.Item(ctx, in.ItemID)
	if err != nil {
		return stores.InboxItem{}, refusal.ToOps(err)
	}
	if item.Revision != in.Revision {
		return stores.InboxItem{}, ops.Errorf(ops.KindConflict, "inbox item %d is at revision %d, not %d; read it again", in.ItemID, item.Revision, in.Revision)
	}
	if in.Unread != nil && *in.Unread != item.Unread {
		if item, err = api.d.Inbox.SetUnread(ctx, item.ID, item.Revision, *in.Unread); err != nil {
			return stores.InboxItem{}, refusal.ToOps(err)
		}
	}
	if in.Archived != nil && *in.Archived != (item.ArchivedAt != nil) {
		if item, err = api.d.Inbox.ToggleArchived(ctx, item.ID, item.Revision); err != nil {
			return stores.InboxItem{}, refusal.ToOps(err)
		}
	}
	if in.Ignored != nil && *in.Ignored != (item.IgnoredAt != nil) {
		if item, err = api.d.Inbox.ToggleIgnored(ctx, item.ID, item.Revision); err != nil {
			return stores.InboxItem{}, refusal.ToOps(err)
		}
	}
	return item, nil
}

func (api local) SourceRefresh(ctx context.Context) (Refresh, error) {
	sum, err := api.d.Sources.RefreshSources(ctx)
	if err != nil {
		return Refresh{}, refusal.ToOps(err)
	}
	return Refresh{Sources: sum.Sources, Appended: sum.Appended, Failed: sum.Failed}, nil
}

func (api local) ActionList(ctx context.Context) (ActionCatalog, error) {
	catalog := api.d.Actions.ListEditable()
	return ActionCatalog{
		Path:    api.d.ActionsPath,
		Valid:   catalog.Error == "",
		Error:   catalog.Error,
		Actions: catalog.Actions,
	}, nil
}

// ActionRunList filters after the page is read, so a filtered answer can hold
// fewer runs than limit while older matches exist.
func (api local) ActionRunList(ctx context.Context, in actionops.ActionRunListIn) (ActionRuns, error) {
	runs, err := api.d.ActionRuns.List(ctx, in.Before, in.Limit)
	if err != nil {
		return ActionRuns{}, refusal.ToOps(err)
	}
	kept := make([]ActionRunSummary, 0, len(runs))
	for _, run := range runs {
		if in.Status != "" && run.Status != in.Status {
			continue
		}
		if in.ActionID != "" && run.ActionID != in.ActionID {
			continue
		}
		kept = append(kept, ActionRunSummary(run))
	}
	return ActionRuns{Runs: kept}, nil
}

func (api local) ActionRunGet(ctx context.Context, in actionops.ActionRunGetIn) (ActionRun, error) {
	if in.ID <= 0 {
		return ActionRun{}, ops.Errorf(ops.KindInvalid, "id is required")
	}
	run, err := api.d.ActionRuns.Get(ctx, in.ID)
	if err != nil {
		return ActionRun{}, refusal.ToOps(err)
	}
	result, err := api.d.Inbox.ActionRun(ctx, in.ID)
	if err != nil {
		return ActionRun{}, refusal.ToOps(err)
	}
	lines := in.Lines
	if lines <= 0 {
		lines = defaultActionRunTail
	}
	var page pipeline.ActionRunLogPage
	if in.AfterID > 0 {
		page, err = api.d.ActionRuns.Log(ctx, in.ID, in.AfterID, lines)
	} else {
		page, err = api.d.ActionRuns.Tail(ctx, in.ID, lines)
	}
	if err != nil {
		return ActionRun{}, refusal.ToOps(err)
	}
	log := ActionRunLogPage{NextAfterID: page.NextAfterID, More: page.More, Lines: make([]ActionRunLogLine, 0, len(page.Lines))}
	for _, line := range page.Lines {
		log.Lines = append(log.Lines, ActionRunLogLine(line))
	}
	return ActionRun{Run: ActionRunSummary(run), Result: result, Log: log}, nil
}
