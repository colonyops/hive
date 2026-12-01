package settings

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKeepSentPruneBefore(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

	_, prune := KeepSentForever.PruneBefore(now)
	assert.False(t, prune, "forever prunes nothing")

	before, prune := KeepSentOff.PruneBefore(now)
	assert.True(t, prune)
	assert.True(t, before.After(now.AddDate(100, 0, 0)), "off removes every record")

	for keep, days := range map[KeepSent]int{KeepSent30d: 30, KeepSent90d: 90, KeepSent365d: 365} {
		before, prune := keep.PruneBefore(now)
		assert.True(t, prune)
		assert.Equal(t, now.AddDate(0, 0, -days), before, keep)
	}
}

func TestReviewSettingsValidateKeepSent(t *testing.T) {
	t.Parallel()
	assert.NoError(t, ReviewSettings{}.Validate())
	assert.NoError(t, ReviewSettings{KeepSent: KeepSentOff}.Validate())
	require.Error(t, ReviewSettings{KeepSent: "7d"}.Validate())
	assert.Equal(t, DefaultKeepSent, ReviewSettings{}.EffectiveKeepSent())
}
