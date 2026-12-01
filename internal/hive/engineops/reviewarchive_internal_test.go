package engineops

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSince(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	got, err := parseTimeBack("since", "", now)
	require.NoError(t, err)
	assert.True(t, got.IsZero())

	got, err = parseTimeBack("since", "168h", now)
	require.NoError(t, err)
	assert.Equal(t, now.Add(-7*24*time.Hour), got)

	got, err = parseTimeBack("since", "2026-11-01T00:00:00Z", now)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), got)

	for _, bad := range []string{"last week", "-1h"} {
		_, err := parseTimeBack("since", bad, now)
		assert.Error(t, err, bad)
	}
}
