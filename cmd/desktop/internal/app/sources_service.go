package app

import (
	"context"

	"github.com/colonyops/hive/internal/hive/pipeline/ingest"
)

// SourcesService is ingestion on demand: a producer tick someone asked for
// rather than the next one settings.polling.interval would have run. Both
// entry points force the tick, so a source that declared an hourly cadence
// still runs.
//
// They differ in what happens to the fetch caches. A user pressing refresh is
// asserting that something upstream changed, so Refresh drops the caches and
// pays for the refetch. A flow edit asserts nothing about upstream — an added
// or retyped source node has nothing cached under its query anyway — so Run
// keeps them and stays cheap enough to fire on every deploy.
type SourcesService struct {
	runner sourceRunner
}

type sourceRunner interface {
	RefreshSources(ctx context.Context) (ingest.TickSummary, error)
	RunSources(ctx context.Context) (ingest.TickSummary, error)
}

func newSourcesService(runner sourceRunner) *SourcesService {
	return &SourcesService{runner: runner}
}

// Refresh clears the fetch caches and drains every source now. Engine commits
// are asynchronous, so a caller reading items back should retry briefly. Mock
// modes have no producer and return KindUnavailable.
func (s *SourcesService) Refresh(ctx context.Context) (ingest.TickSummary, error) {
	return fromRefusal1(s.runner.RefreshSources(ctx))
}

// Run drains every source now against whatever the fetch caches already hold.
func (s *SourcesService) Run(ctx context.Context) (ingest.TickSummary, error) {
	return fromRefusal1(s.runner.RunSources(ctx))
}
