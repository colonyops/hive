package pipeline

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/colonyops/hive/internal/hive/pipeline/settings"
	"github.com/colonyops/hive/internal/hive/pipeline/store/queries"
)

func TestRetentionPolicyAppliesActionRunsOverTheDefaults(t *testing.T) {
	t.Parallel()
	assert.Equal(t, int64(queries.DefaultActionRunLimit), retentionPolicy(settings.RetentionSettings{}).ActionRunLimit)
	assert.Equal(t, int64(7), retentionPolicy(settings.RetentionSettings{ActionRuns: 7}).ActionRunLimit)
	assert.Equal(t, queries.DefaultRetentionPolicy().JobLimit, retentionPolicy(settings.RetentionSettings{ActionRuns: 7}).JobLimit)
}
