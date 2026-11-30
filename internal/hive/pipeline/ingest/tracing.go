package ingest

import "github.com/colonyops/hive/internal/platform/observe"

// The scope name keeps the path from before the move to internal/hive/pipeline,
// so existing dashboards and queries keep their series.
var tracer = observe.Tracer("/internal/app/ingest")

// Span attributes, not metric labels, which is why an unbounded source id is
// safe here.
const (
	attrForced    = "ingest.forced"
	attrSources   = "ingest.sources"
	attrDrained   = "ingest.drained"
	attrFailed    = "ingest.failed"
	attrAppended  = "ingest.appended"
	attrSourceID  = "ingest.source.id"
	attrSourceKnd = "ingest.source.kind"
	attrTopic     = "ingest.source.topic"
)
