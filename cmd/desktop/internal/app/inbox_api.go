package app

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/colonyops/hive/internal/hive/chatapi"
	"github.com/colonyops/hive/internal/hive/inboxapi"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/ops"
	actionops "github.com/colonyops/hive/internal/ops/actions"
	"github.com/colonyops/hive/internal/ops/inbox"
)

const (
	defaultItemListLimit  = 200
	defaultEventListLimit = 50
	defaultActionRunTail  = 500
)

// InboxAPI serves the inbox operations from this process, which owns the
// pipeline.
func (a *App) InboxAPI() inboxapi.API { return inboxAPI{a: a} }

type inboxAPI struct{ a *App }

// toOps gives an app refusal its ops kind with the cause in the message: an
// app message is written as a context prefix ("listing feed x"), so without
// the cause it says nothing about why. Any other error is left for the
// mount's own mapping.
func toOps(err error) error {
	if e, ok := errors.AsType[*Error](err); ok {
		return ops.Wrap(ops.Kind(e.Kind), err, "%s", err.Error())
	}
	return err
}

// FeedList reports the union of the feeds the profile's graph declares and the
// feeds inbox rows claim. The counts alone omit a declared feed nothing has
// landed in, which makes an empty feed and a misspelled one the same answer;
// the graph alone hides a feed whose node was deleted out from under its
// items.
func (api inboxAPI) FeedList(ctx context.Context, in inbox.FeedListIn) (inboxapi.Feeds, error) {
	if in.ProfileID == "" {
		return inboxapi.Feeds{}, ops.Errorf(ops.KindInvalid, "profileId is required")
	}
	counts, err := api.a.Inbox.FeedCounts(ctx, in.ProfileID)
	if err != nil {
		return inboxapi.Feeds{}, toOps(err)
	}
	byID := make(map[string]stores.FeedCount, len(counts))
	for _, c := range counts {
		byID[c.FeedID] = c
	}

	f, err := api.a.Flows.Get(ctx, in.ProfileID)
	if err != nil && (len(counts) == 0 || KindOf(err) != KindNotFound) {
		return inboxapi.Feeds{}, toOps(err)
	}

	feeds := make([]inboxapi.Feed, 0, len(f.Nodes)+len(counts))
	for _, node := range f.FeedNodes() {
		id := f.FeedID(node.ID)
		count := byID[id]
		delete(byID, id)
		feeds = append(feeds, inboxapi.Feed{
			ID: id, Declared: true, Name: cmp.Or(node.Name, node.ID),
			Total: count.Total, Unread: count.Unread, Archived: count.Archived,
		})
	}
	for _, id := range slices.Sorted(maps.Keys(byID)) {
		count := byID[id]
		feeds = append(feeds, inboxapi.Feed{ID: id, Total: count.Total, Unread: count.Unread, Archived: count.Archived})
	}
	return inboxapi.Feeds{Feeds: feeds}, nil
}

func (api inboxAPI) InboxList(ctx context.Context, in inbox.InboxListIn) (inboxapi.Items, error) {
	if in.Feed != "" && in.ProfileID == "" {
		return inboxapi.Items{}, ops.Errorf(ops.KindInvalid, "profileId is required when feed is set")
	}
	if in.Limit < 0 {
		return inboxapi.Items{}, ops.Errorf(ops.KindInvalid, "limit must be positive")
	}
	detail := cmp.Or(in.Detail, ops.DetailSummary)
	limit := cmp.Or(in.Limit, defaultItemListLimit)

	var (
		items []stores.InboxItem
		err   error
	)
	switch {
	case in.ExternalID != "":
		items, err = api.a.Inbox.FindItems(ctx, in.ProfileID, in.ExternalID)
	case in.Feed != "" && in.Archived:
		items, err = api.a.Inbox.ListArchivedByFeed(ctx, in.ProfileID, in.Feed, limit)
	case in.Feed != "":
		items, err = api.a.Inbox.ListByFeed(ctx, in.ProfileID, in.Feed, limit)
	default:
		items, err = api.a.Inbox.ListItems(ctx, in.ProfileID, limit)
	}
	if err != nil {
		return inboxapi.Items{}, toOps(err)
	}
	if len(items) == 0 {
		if err := api.explainEmptyScope(ctx, in.ProfileID, in.Feed); err != nil {
			return inboxapi.Items{}, err
		}
	}
	views, err := api.itemsWithFeed(ctx, items, detail)
	if err != nil {
		return inboxapi.Items{}, err
	}
	return inboxapi.Items{Items: views, Detail: detail}, nil
}

// explainEmptyScope turns an empty listing into not_found when the profile or
// feed it named does not exist. It runs only after the query came back empty:
// a profile whose flow file was deleted while its inbox rows survived is a
// state worth being able to read, and gating the query on the graph would hide
// it.
func (api inboxAPI) explainEmptyScope(ctx context.Context, profile, feed string) error {
	if profile == "" {
		return nil
	}
	f, err := api.a.Flows.Get(ctx, profile)
	if err != nil || feed == "" {
		return toOps(err)
	}
	for _, node := range f.FeedNodes() {
		if f.FeedID(node.ID) == feed {
			return nil
		}
	}
	return ops.Errorf(ops.KindNotFound, "profile %q declares no feed %q", profile, feed)
}

func (api inboxAPI) itemsWithFeed(ctx context.Context, items []stores.InboxItem, detail string) ([]inboxapi.Item, error) {
	ids := make([]int64, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	feeds, err := api.a.Inbox.Feeds(ctx, ids)
	if err != nil {
		return nil, toOps(err)
	}
	out := make([]inboxapi.Item, len(items))
	for i, it := range items {
		out[i] = inboxapi.Item{InboxItem: it, FeedID: feeds[it.ID]}
		if detail == ops.DetailFull {
			out[i].Payload = &items[i].Payload
		}
	}
	return out, nil
}

func (api inboxAPI) InboxEventList(ctx context.Context, in inbox.InboxEventListIn) (inboxapi.Events, error) {
	if in.Limit < 0 {
		return inboxapi.Events{}, ops.Errorf(ops.KindInvalid, "limit must be positive")
	}
	detail := cmp.Or(in.Detail, ops.DetailSummary)
	itemID, err := api.resolveItemID(ctx, in.ItemID, in.ExternalID, in.ProfileID)
	if err != nil {
		return inboxapi.Events{}, err
	}
	events, err := api.a.Inbox.Events(ctx, itemID, cmp.Or(in.Limit, defaultEventListLimit))
	if err != nil {
		return inboxapi.Events{}, toOps(err)
	}
	views := make([]inboxapi.Event, len(events))
	for i, event := range events {
		views[i] = inboxapi.Event{InboxEvent: event}
		if detail == ops.DetailFull {
			views[i].Detail = &events[i].Detail
		}
	}
	return inboxapi.Events{Events: views, Detail: detail}, nil
}

// resolveItemID accepts an itemId, or an externalId that resolves to exactly
// one item, so every operation on one item names it the same two ways.
func (api inboxAPI) resolveItemID(ctx context.Context, itemID int64, externalID, profile string) (int64, error) {
	if itemID != 0 {
		return itemID, nil
	}
	items, err := api.a.Inbox.FindItems(ctx, profile, externalID)
	if err != nil {
		return 0, toOps(err)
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
func (api inboxAPI) InboxSessionList(ctx context.Context, in inbox.InboxSessionListIn) (inboxapi.ItemSessions, error) {
	itemID, err := api.resolveItemID(ctx, in.ItemID, in.ExternalID, in.ProfileID)
	if err != nil {
		return inboxapi.ItemSessions{}, err
	}
	views, err := api.a.Sessions.ItemSessions(ctx, itemID)
	if err != nil {
		return inboxapi.ItemSessions{}, toOps(err)
	}
	out := inboxapi.ItemSessions{Sessions: make([]inboxapi.ItemSession, 0, len(views))}
	for _, v := range views {
		out.Sessions = append(out.Sessions, inboxapi.ItemSession(v))
	}
	return out, nil
}

// InboxItemUpdate checks the revision once, then writes only the fields that
// change, each against the revision the previous write left.
func (api inboxAPI) InboxItemUpdate(ctx context.Context, in inbox.InboxItemUpdateIn) (stores.InboxItem, error) {
	item, err := api.a.Inbox.getItem(ctx, in.ItemID)
	if err != nil {
		return stores.InboxItem{}, toOps(err)
	}
	if item.Revision != in.Revision {
		return stores.InboxItem{}, ops.Errorf(ops.KindConflict, "inbox item %d is at revision %d, not %d; read it again", in.ItemID, item.Revision, in.Revision)
	}
	if in.Unread != nil && *in.Unread != item.Unread {
		if item, err = api.a.Inbox.SetUnread(ctx, item.ID, item.Revision, *in.Unread); err != nil {
			return stores.InboxItem{}, toOps(err)
		}
	}
	if in.Archived != nil && *in.Archived != (item.ArchivedAt != nil) {
		if item, err = api.a.Inbox.ToggleArchived(ctx, item.ID, item.Revision); err != nil {
			return stores.InboxItem{}, toOps(err)
		}
	}
	if in.Ignored != nil && *in.Ignored != (item.IgnoredAt != nil) {
		if item, err = api.a.Inbox.ToggleIgnored(ctx, item.ID, item.Revision); err != nil {
			return stores.InboxItem{}, toOps(err)
		}
	}
	return item, nil
}

func (api inboxAPI) SourceRefresh(ctx context.Context) (inboxapi.Refresh, error) {
	sum, err := api.a.RefreshSources(ctx)
	if err != nil {
		return inboxapi.Refresh{}, toOps(err)
	}
	return inboxapi.Refresh{Sources: sum.Sources, Appended: sum.Appended, Failed: sum.Failed}, nil
}

func (api inboxAPI) ActionList(ctx context.Context) (inboxapi.ActionCatalog, error) {
	catalog := api.a.Actions.List(ctx)
	return inboxapi.ActionCatalog{
		Path:    api.a.RuntimePaths().ActionsPath,
		Valid:   catalog.Error == "",
		Error:   catalog.Error,
		Actions: catalog.Actions,
	}, nil
}

// ActionRunList filters after the page is read, so a filtered answer can hold
// fewer runs than limit while older matches exist.
func (api inboxAPI) ActionRunList(ctx context.Context, in actionops.ActionRunListIn) (inboxapi.ActionRuns, error) {
	runs, err := api.a.ActionRuns.List(ctx, in.Before, in.Limit)
	if err != nil {
		return inboxapi.ActionRuns{}, toOps(err)
	}
	kept := make([]inboxapi.ActionRunSummary, 0, len(runs))
	for _, run := range runs {
		if in.Status != "" && run.Status != in.Status {
			continue
		}
		if in.ActionID != "" && run.ActionID != in.ActionID {
			continue
		}
		kept = append(kept, inboxapi.ActionRunSummary(run))
	}
	return inboxapi.ActionRuns{Runs: kept}, nil
}

func (api inboxAPI) ActionRunGet(ctx context.Context, in actionops.ActionRunGetIn) (inboxapi.ActionRun, error) {
	if in.ID <= 0 {
		return inboxapi.ActionRun{}, ops.Errorf(ops.KindInvalid, "id is required")
	}
	run, err := api.a.ActionRuns.Get(ctx, in.ID)
	if err != nil {
		return inboxapi.ActionRun{}, toOps(err)
	}
	result, err := api.a.Inbox.ActionRun(ctx, in.ID)
	if err != nil {
		return inboxapi.ActionRun{}, toOps(err)
	}
	lines := in.Lines
	if lines <= 0 {
		lines = defaultActionRunTail
	}
	var page ActionRunLogPage
	if in.AfterID > 0 {
		page, err = api.a.ActionRuns.Log(ctx, in.ID, in.AfterID, lines)
	} else {
		page, err = api.a.ActionRuns.Tail(ctx, in.ID, lines)
	}
	if err != nil {
		return inboxapi.ActionRun{}, toOps(err)
	}
	log := inboxapi.ActionRunLogPage{NextAfterID: page.NextAfterID, More: page.More, Lines: make([]inboxapi.ActionRunLogLine, 0, len(page.Lines))}
	for _, line := range page.Lines {
		log.Lines = append(log.Lines, inboxapi.ActionRunLogLine(line))
	}
	return inboxapi.ActionRun{Run: inboxapi.ActionRunSummary(run), Result: result, Log: log}, nil
}

// ChatsAPI serves the chat operations from this process, which runs the chats.
func (a *App) ChatsAPI() chatapi.API { return a.chatsAPI }
