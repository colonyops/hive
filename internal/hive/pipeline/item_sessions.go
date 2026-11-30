package pipeline

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/domain/session"
	"github.com/colonyops/hive/internal/hive/pipeline/store/models"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
)

// ItemSession is one hive session an inbox item spawned. Only CreatedAt comes
// from the link. Everything else is read live from hive, so a session renamed
// or recycled outside the pipeline reports what it is now.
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

type ItemSessionsDeps struct {
	Items interface {
		RefByID(ctx context.Context, itemID int64) (models.ItemRef, error)
	}
	Links interface {
		List(ctx context.Context, ref models.ItemRef) ([]stores.ItemSession, error)
		Unlink(ctx context.Context, sessionIDs []string) error
	}
	// Sessions lists the host's hive sessions.
	Sessions func(ctx context.Context) ([]session.Session, error)
	// Running reports which of ids have a live terminal. Nil reports none.
	Running func(ctx context.Context, sessions []session.Session, ids []string) (map[string]bool, error)
	Logger  zerolog.Logger
}

// ItemSessions joins an item's session links to the sessions hive has now.
type ItemSessions struct{ d ItemSessionsDeps }

func NewItemSessions(d ItemSessionsDeps) *ItemSessions { return &ItemSessions{d: d} }

// List returns the hive sessions an inbox item spawned, newest first. The read
// also drops the links to sessions hive no longer has (ADR
// a-session-can-link-to-many-inbox-items).
func (s *ItemSessions) List(ctx context.Context, itemID int64) ([]ItemSession, error) {
	ref, err := s.d.Items.RefByID(ctx, itemID)
	if err != nil {
		if stores.IsNotFound(err) {
			return nil, refusal.Wrap(err, ops.KindNotFound, "inbox item %d not found", itemID)
		}
		return nil, refusal.Wrap(err, ops.KindInternal, "reading inbox item %d", itemID)
	}
	links, err := s.d.Links.List(ctx, ref)
	if err != nil {
		return nil, refusal.Wrap(err, ops.KindInternal, "listing sessions for item %d", itemID)
	}
	if len(links) == 0 {
		return []ItemSession{}, nil
	}

	sessions, err := s.d.Sessions(ctx)
	if err != nil {
		return nil, err
	}
	known := make(map[string]session.Session, len(sessions))
	for _, sess := range sessions {
		known[sess.ID] = sess
	}

	views := make([]ItemSession, 0, len(links))
	ids := make([]string, 0, len(links))
	var gone []string
	for _, link := range links {
		summary, ok := known[link.SessionID]
		if !ok {
			gone = append(gone, link.SessionID)
			continue
		}
		ids = append(ids, summary.ID)
		views = append(views, ItemSession{
			ID:        summary.ID,
			Name:      summary.Name,
			Slug:      summary.Slug,
			Repo:      summary.Remote,
			State:     string(summary.State),
			Tags:      append([]string{}, summary.Tags...),
			CreatedAt: time.UnixMilli(link.CreatedAt),
		})
	}
	if err := s.d.Links.Unlink(ctx, gone); err != nil {
		// The views are already correct without the prune; failing the read
		// over a cleanup would hide the sessions that do still exist.
		s.d.Logger.Warn().Err(err).Int64("item_id", itemID).Msg("dropping links to deleted sessions")
	}
	if s.d.Running == nil {
		return views, nil
	}

	running, err := s.d.Running(ctx, sessions, ids)
	if err != nil {
		// Same reason: the views are correct without liveness.
		s.d.Logger.Warn().Err(err).Int64("item_id", itemID).Msg("reading session status")
		return views, nil
	}
	for i := range views {
		views[i].Running = running[views[i].ID]
	}
	return views, nil
}
