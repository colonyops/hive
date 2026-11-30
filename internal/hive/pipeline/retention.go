package pipeline

import (
	"github.com/colonyops/hive/internal/hive/pipeline/settings"
	"github.com/colonyops/hive/internal/hive/pipeline/store/queries"
)

// retentionPolicy applies retention.action_runs over the defaults. It is read
// once at startup, like polling.interval, so a change needs a restart.
func retentionPolicy(r settings.RetentionSettings) queries.RetentionPolicy {
	policy := queries.DefaultRetentionPolicy()
	if r.ActionRuns > 0 {
		policy.ActionRunLimit = int64(r.ActionRuns)
	}
	return policy
}
