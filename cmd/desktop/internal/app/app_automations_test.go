package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/cmd/desktop/internal/app/data/stores"
	"github.com/colonyops/hive/cmd/desktop/internal/app/schedule"
	"github.com/colonyops/hive/cmd/desktop/internal/app/settings"
)

func TestAppScheduledAutomations(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		name := "enabled"
		if disabled {
			name = "disabled"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv(settings.EnvDataDir, filepath.Join(root, "data"))
			t.Setenv(settings.EnvConfigDir, filepath.Join(root, "config"))
			t.Setenv(settings.EnvAgentWorkspacesDir, filepath.Join(root, "workspaces"))
			t.Setenv("HIVE_CONFIG", filepath.Join(root, "hive.yaml"))
			t.Setenv("HIVE_DEFAULT_AGENT", "")
			t.Setenv(settings.EnvMockMode, "feed")

			cfg := settings.DefaultSettings()
			cfg.Development.DisableAutomations = disabled
			core, err := New(t.Context(), Config{
				Settings: cfg, MockMode: settings.MockMode(), Logger: zerolog.Nop(),
			})
			require.NoError(t, err)
			fixture := newTestSchedulesService(t)
			t.Cleanup(func() { require.NoError(t, core.Close()) })
			fixture.declare(t, schedule.Spec{ID: "hourly", Cron: "@hourly", Prompt: "go"})
			cursor := stores.ScheduleCursor{
				Workspace: "demo", ScheduleID: "hourly", Cron: "@hourly",
				EvaluatedThrough: time.Now().Add(-2 * time.Hour).UnixMilli(),
			}
			require.NoError(t, fixture.stores.Schedules.SaveCursor(t.Context(), cursor))
			core.scheduler = fixture.scheduler
			core.Schedules = fixture.svc

			require.NoError(t, core.Start(t.Context()))
			if disabled {
				core.scheduler.Reload()
				assert.Never(t, func() bool { return len(fixture.launcher.requests()) > 0 },
					150*time.Millisecond, 10*time.Millisecond)
				unchanged, ok, err := fixture.stores.Schedules.Cursor(t.Context(), "demo", "hourly")
				require.NoError(t, err)
				require.True(t, ok)
				assert.Equal(t, cursor, unchanged)
			} else {
				require.Eventually(t, func() bool { return len(fixture.launcher.requests()) == 1 },
					2*time.Second, 10*time.Millisecond)
			}

			before := len(fixture.launcher.requests())
			run, err := core.Schedules.RunNow(t.Context(), "demo", "hourly")
			require.NoError(t, err)
			assert.Equal(t, "launched", run.Status)
			assert.Len(t, fixture.launcher.requests(), before+1)
			require.NoError(t, core.Close())
		})
	}
}
