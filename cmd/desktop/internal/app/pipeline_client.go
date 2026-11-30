package app

import (
	"context"
	"errors"

	"github.com/colonyops/hive/internal/hive/inboxapi"
	"github.com/colonyops/hive/internal/hive/pipeline"
	"github.com/colonyops/hive/internal/hive/pipeline/dispatch"
	"github.com/colonyops/hive/internal/hive/pipeline/ingest"
	"github.com/colonyops/hive/internal/hive/refusal"
	"github.com/colonyops/hive/internal/ops"
)

// daemonInbox serves the inbox operations from the daemon's pipeline.
func (a *App) daemonInbox() inboxapi.API { return inboxapi.NewDaemon(a.hiveDaemon) }

// routedSources runs a source tick where the pipeline runs: here while this
// app owns it, in the daemon while this app is its client.
type routedSources struct{ a *App }

func (s routedSources) RefreshSources(ctx context.Context) (ingest.TickSummary, error) {
	if !s.a.PipelineClient() {
		return s.a.pipeline.RefreshSources(ctx)
	}
	r, err := s.a.daemonInbox().SourceRefresh(ctx)
	if err != nil {
		return ingest.TickSummary{}, opsRefusal(err)
	}
	return ingest.TickSummary{Sources: r.Sources, Appended: r.Appended, Failed: r.Failed}, nil
}

// RunSources follows a flow edit. A client has nothing to do: the daemon's
// own flow watch sees the same edit and drains its sources.
func (s routedSources) RunSources(ctx context.Context) (ingest.TickSummary, error) {
	if !s.a.PipelineClient() {
		return s.a.pipeline.RunSources(ctx)
	}
	return ingest.TickSummary{}, nil
}

// routedActions runs a confirmed action where the pipeline runs. Only the
// desktop reaches the daemon's InvokeAction; no MCP or CLI operation does
// (hc-sydc5n7q, option c).
type routedActions struct{ a *App }

func (r routedActions) InvokeAction(ctx context.Context, req pipeline.InvokeActionRequest) (dispatch.ActionRunView, error) {
	if !r.a.PipelineClient() {
		return r.a.inbox.InvokeAction(ctx, req)
	}
	return r.a.hiveDaemon.InvokeAction(ctx, req.ActionID, req.ItemID, req.Input)
}

// opsRefusal turns a daemon's operation error into the refusal the Wails
// services convert, so the frontend sees the same kinds either way.
func opsRefusal(err error) error {
	if e, ok := errors.AsType[*ops.Error](err); ok {
		return refusal.Errorf(e.Kind, "%s", e.Msg)
	}
	return err
}
