package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/cmd/desktop/internal/app/data/queries"
	"github.com/colonyops/hive/cmd/desktop/internal/app/data/stores"
	"github.com/colonyops/hive/cmd/desktop/internal/app/ingest"
	"github.com/colonyops/hive/cmd/desktop/internal/app/settings"
	"github.com/colonyops/hive/cmd/desktop/internal/app/sources/connector"
	ghsource "github.com/colonyops/hive/cmd/desktop/internal/app/sources/github"
	ghclient "github.com/colonyops/hive/cmd/desktop/internal/app/sources/github/ghclient"
	"github.com/colonyops/hive/internal/platform/credentials"
)

// TestNewSettingsServiceReadsNotifications proves the adapter-facing
// constructor is a real settings-only view, not a stub: it reads the same
// settings.yaml a full SettingsService would, which is what lets
// wailsui.NotificationGate resolve policy through the core before app.New
// has built core.Settings itself.
func TestNewSettingsServiceReadsNotifications(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	cfg := settings.DefaultSettings()
	cfg.Notifications.Enabled = false
	cfg.Notifications.Delivery = settings.DeliverySystem
	require.NoError(t, settings.SaveSettings(cfg))

	service := NewSettingsService(settings.NewStore(settings.SettingsPath()))

	got, err := service.Notifications(t.Context())
	require.NoError(t, err)
	require.Equal(t, NotificationSettings{Enabled: false, Delivery: settings.DeliverySystem, Sound: true}, got)
}

func TestSettingsServiceSetGithubSettingsRejectsBelowFloor(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})

	err := service.SetGithub(t.Context(), GithubSettings{PollInterval: settings.MinPollInterval - time.Second})
	require.Error(t, err)
	require.Equal(t, KindInvalid, KindOf(err), "a caller below the floor is asking for something invalid, not hitting a fault")
}

func TestSettingsServiceNotificationSettings(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})

	got, err := service.Notifications(t.Context())
	require.NoError(t, err)
	require.Equal(t, NotificationSettings{Enabled: true, Delivery: settings.DeliveryAuto, Sound: true}, got)
}

func TestSettingsServiceSetNotificationSettingsHealsUnknownDelivery(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})

	require.NoError(t, service.SetNotifications(t.Context(), NotificationSettings{
		Enabled: true, Delivery: "banner", Sound: true,
	}))

	got, err := settings.LoadSettings()
	require.NoError(t, err)
	require.Equal(t, settings.DeliveryAuto, got.Notifications.Delivery)
}

func TestSettingsServiceSetNotificationSettingsPreservesUnrelatedFields(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	cfg := settings.DefaultSettings()
	cfg.Updates.Enabled = false
	require.NoError(t, settings.SaveSettings(cfg))

	service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})
	want := NotificationSettings{Enabled: false, Delivery: settings.DeliveryApp, Sound: false}
	require.NoError(t, service.SetNotifications(t.Context(), want))

	got, err := settings.LoadSettings()
	require.NoError(t, err)
	require.Equal(t, 5*time.Minute, got.Polling.Interval)
	require.False(t, got.Updates.Enabled)
	require.False(t, got.Notifications.Enabled)
	require.Equal(t, settings.DeliveryApp, got.Notifications.Delivery)
	require.False(t, got.Notifications.Sound)
}

func TestSettingsServiceSetGithubSettingsPreservesAutoUpdate(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	// Seed an explicit updates.enabled:false alongside a poll interval.
	cfg := settings.DefaultSettings()
	cfg.Updates.Enabled = false
	require.NoError(t, settings.SaveSettings(cfg))

	service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})
	require.NoError(t, service.SetGithub(t.Context(), GithubSettings{PollInterval: 2 * time.Minute}))

	got, err := settings.LoadSettings()
	require.NoError(t, err)
	require.Equal(t, 2*time.Minute, got.Polling.Interval)
	require.False(t, got.Updates.Enabled, "updates.enabled must survive a poll-interval save")
}

// settingsServiceSources is the producer's Sources seam: one pull instance
// over the counting source below, so the test can assert a re-tick happened
// without standing up the connector registry.
type settingsServiceSources struct{ source connector.PullSource }

func (s settingsServiceSources) PullInstances(context.Context) []connector.Instance {
	return []connector.Instance{{
		Type:     "sources.test",
		Node:     connector.Node{FlowID: "profile", NodeID: "github"},
		Metadata: connector.Metadata{ProfileID: "profile", SourceKind: "generic"},
		Pull:     s.source,
	}}
}

func (settingsServiceSources) Prefetch(context.Context, []connector.Instance) error { return nil }

type settingsServiceSource struct {
	mu    sync.Mutex
	calls int
}

func (s *settingsServiceSource) Produce(_ context.Context, _ func(ingest.Msg) error) error {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	return nil
}

func (s *settingsServiceSource) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func TestSettingsServiceSetGithubSettingsPersistsAndApplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
		fetchers := ghsource.NewFetchers(ghclient.NewClient(), credentials.NewMemoryStore(), zerolog.Nop())
		db := queries.OpenForTest(t)
		source := &settingsServiceSource{}
		st := stores.New(db, stores.Options{})
		producer := ingest.NewProducer(ingest.ProducerDeps{
			Ingester:  st.InboxItems,
			Snapshots: st.EventLog,
			Heads:     st.SourceHeads,
			Sources:   settingsServiceSources{source},
			Interval:  time.Hour,
			Logger:    zerolog.Nop(),
		})
		service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath()), Producer: producer, Fetchers: fetchers})

		require.NoError(t, service.SetGithub(t.Context(), GithubSettings{PollInterval: 2 * time.Minute}))
		saved, err := settings.LoadSettings()
		require.NoError(t, err)
		require.Equal(t, 2*time.Minute, saved.Polling.Interval)

		got, err := service.Github(t.Context())
		require.NoError(t, err)
		require.Equal(t, 2*time.Minute, got.PollInterval)
		require.Equal(t, settings.MinPollInterval, got.MinPollInterval)

		producer.Start(t.Context())
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		producer.Stop()
		require.Equal(t, 1, source.callCount(), "saved settings reset the live producer cadence")
	})
}

func TestSettingsServiceAppearanceSettingsDefaultsToUnset(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})

	got, err := service.Appearance(t.Context())
	require.NoError(t, err)
	require.Empty(t, got.Theme)
	require.Equal(t, settings.DefaultScale, got.InterfaceScale)
	require.Equal(t, settings.DefaultScale, got.DocumentScale)
	require.Equal(t, settings.DefaultScale, got.CodeScale)
	require.Equal(t, settings.DefaultScale, got.TerminalScale)
	require.Empty(t, got.CanvasLineSpacing)
	require.Empty(t, got.CanvasPageWidth)
	require.False(t, got.TerminalShowScrollbars, "terminal scrollbars ship hidden")
	require.False(t, got.TerminalMonochromeAgentIcons, "agent icons ship in full color")
	require.True(t, got.TerminalShowWindows, "the terminal window listing ships on")
	require.True(t, got.TerminalShowStatusBar, "the session status bar ships on")
	require.Equal(t, 3, got.TerminalPoolSize, "the attach pool ships at three sessions")
	require.True(t, got.TerminalShowSessionAge, "session age badges ship on")
	require.Equal(t, settings.DefaultTerminalSessionAgeThresholdDays, got.TerminalSessionAgeThresholdDays)
}

func TestSettingsServiceSetAppearanceSettingsPreservesUnrelatedFields(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	cfg := settings.DefaultSettings()
	cfg.Updates.Enabled = false
	require.NoError(t, settings.SaveSettings(cfg))

	service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})
	require.NoError(t, service.SetTheme(t.Context(), "midnight"))
	require.NoError(t, service.SetInterfaceScale(t.Context(), 110))
	require.NoError(t, service.SetDocumentScale(t.Context(), 130))
	require.NoError(t, service.SetCodeScale(t.Context(), 90))
	require.NoError(t, service.SetTerminalScale(t.Context(), 120))
	require.NoError(t, service.SetCanvasLineSpacing(t.Context(), "relaxed"))
	require.NoError(t, service.SetCanvasPageWidth(t.Context(), "full"))
	require.NoError(t, service.SetTerminalShowWindows(t.Context(), false))
	require.NoError(t, service.SetTerminalPoolSize(t.Context(), 5))
	require.NoError(t, service.SetTerminalSessionAge(t.Context(), true, 7))

	got, err := settings.LoadSettings()
	require.NoError(t, err)
	require.Equal(t, "midnight", got.Appearance.Theme)
	require.Equal(t, 110, got.Appearance.InterfaceScale)
	require.Equal(t, 130, got.Appearance.DocumentScale)
	require.Equal(t, 90, got.Appearance.CodeScale)
	require.Equal(t, 120, got.Appearance.TerminalScale)
	require.Equal(t, "relaxed", got.Appearance.CanvasLineSpacing)
	require.Equal(t, "full", got.Appearance.CanvasPageWidth)
	require.False(t, got.Appearance.TerminalShowWindows)
	require.Equal(t, 5, got.Appearance.TerminalPoolSize)
	require.True(t, got.Appearance.TerminalShowSessionAge)
	require.Equal(t, 7, got.Appearance.TerminalSessionAgeThresholdDays)
	require.Equal(t, 5*time.Minute, got.Polling.Interval)
	require.False(t, got.Updates.Enabled)

	roundTripped, err := service.Appearance(t.Context())
	require.NoError(t, err)
	require.Equal(t, "midnight", roundTripped.Theme)
	require.Equal(t, 110, roundTripped.InterfaceScale, "one appearance setter must not clobber the other field")
	require.Equal(t, 130, roundTripped.DocumentScale)
	require.Equal(t, 90, roundTripped.CodeScale)
	require.Equal(t, 120, roundTripped.TerminalScale)
	require.Equal(t, "relaxed", roundTripped.CanvasLineSpacing)
	require.Equal(t, "full", roundTripped.CanvasPageWidth)
	require.False(t, roundTripped.TerminalShowWindows)
	require.Equal(t, 5, roundTripped.TerminalPoolSize)
	require.True(t, roundTripped.TerminalShowSessionAge)
	require.Equal(t, 7, roundTripped.TerminalSessionAgeThresholdDays)
}

func TestSettingsServiceReadsOldTextSizesAsScales(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	path := settings.SettingsPath()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	raw := "version: 5\nappearance:\n  terminal_font_size: large\n  canvas_font_size: xl\n"
	require.NoError(t, os.WriteFile(path, []byte(raw), 0o600))
	service := newSettingsService(SettingsDeps{Store: settings.NewStore(path)})

	got, err := service.Appearance(t.Context())
	require.NoError(t, err)
	require.Equal(t, 108, got.TerminalScale)
	require.Equal(t, 133, got.DocumentScale)
}

func TestSettingsServiceClampsScalesPerSurface(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})

	require.NoError(t, service.SetInterfaceScale(t.Context(), 300))
	require.NoError(t, service.SetTerminalScale(t.Context(), 30))

	got, err := service.Appearance(t.Context())
	require.NoError(t, err)
	require.Equal(t, settings.MaxInterfaceScale, got.InterfaceScale)
	require.Equal(t, settings.MinTerminalScale, got.TerminalScale)
}

func TestSettingsServiceTerminalShowWindowsOffSurvivesUnrelatedSaves(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})

	require.NoError(t, service.SetTerminalShowWindows(t.Context(), false))
	// False is the only non-default appearance value here, so the section is
	// all-zero — a save that omitted it would resurrect the default.
	require.NoError(t, service.SetKeybindings(t.Context(), map[string][]string{"feed.next": {"j"}}))

	got, err := service.Appearance(t.Context())
	require.NoError(t, err)
	require.False(t, got.TerminalShowWindows)
}

func TestSettingsServiceSetReviewLabels(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := NewSettingsService(settings.NewStore(settings.SettingsPath()))
	ctx := t.Context()

	require.NoError(t, service.SetReviewLabels(ctx, []settings.ReviewLabel{{Title: " Nit ", Icon: "scissors"}}))
	got, err := service.ReviewLabels(ctx)
	require.NoError(t, err)
	require.Equal(t, []settings.ReviewLabel{{Title: "Nit", Icon: "scissors"}}, got)

	err = service.SetReviewLabels(ctx, []settings.ReviewLabel{{Title: "a"}, {Title: "a"}})
	require.Equal(t, KindInvalid, KindOf(err))

	require.NoError(t, service.SetReviewLabels(ctx, settings.DefaultReviewLabels))
	data, err := os.ReadFile(settings.SettingsPath())
	require.NoError(t, err)
	require.NotContains(t, string(data), "review:", "the shipped labels are stored as no labels")
	got, err = service.ReviewLabels(ctx)
	require.NoError(t, err)
	require.Equal(t, settings.DefaultReviewLabels, got)
}

func TestSettingsServiceReviewKeepSent(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := NewSettingsService(settings.NewStore(settings.SettingsPath()))
	ctx := t.Context()

	got, err := service.ReviewKeepSent(ctx)
	require.NoError(t, err)
	require.Equal(t, settings.KeepSent90d, got, "the default")

	pruned := 0
	service.OnReviewKeepSentChange(func(context.Context) error { pruned++; return nil })
	require.NoError(t, service.SetReviewKeepSent(ctx, settings.KeepSentOff))
	require.Equal(t, 1, pruned, "a change prunes at once")
	got, err = service.ReviewKeepSent(ctx)
	require.NoError(t, err)
	require.Equal(t, settings.KeepSentOff, got, "off survives the write")

	require.NoError(t, service.SetReviewLabels(ctx, []settings.ReviewLabel{{Title: "Nit"}}))
	got, err = service.ReviewKeepSent(ctx)
	require.NoError(t, err)
	require.Equal(t, settings.KeepSentOff, got, "saving labels keeps the preset")

	err = service.SetReviewKeepSent(ctx, "7d")
	require.Equal(t, KindInvalid, KindOf(err))

	require.NoError(t, service.SetReviewKeepSent(ctx, settings.KeepSent90d))
	data, err := os.ReadFile(settings.SettingsPath())
	require.NoError(t, err)
	require.NotContains(t, string(data), "keep_sent", "the default is stored as nothing")
}

func TestSettingsServiceSetCodeViews(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := NewSettingsService(settings.NewStore(settings.SettingsPath()))
	ctx := t.Context()

	views := []settings.SessionView{{
		ID:   "bugs",
		Name: "Bugs",
		Filter: settings.SessionFilter{Match: "all", Conditions: []settings.SessionCondition{
			{Field: "tag", Op: "any", Values: []string{"bug"}},
			{Field: "future-field", Op: "whatever", Value: "kept"},
		}},
	}}
	require.NoError(t, service.SetCodeViews(ctx, views))
	reopened := NewSettingsService(settings.NewStore(settings.SettingsPath()))
	got, err := reopened.CodeViews(ctx)
	require.NoError(t, err)
	require.Equal(t, views, got, "conditions round-trip, including fields this build does not know")

	err = service.SetCodeViews(ctx, []settings.SessionView{{ID: "a", Name: "A"}, {ID: "a", Name: "B"}})
	require.Equal(t, KindInvalid, KindOf(err))
	err = service.SetCodeViews(ctx, []settings.SessionView{{ID: "a", Name: " "}})
	require.Equal(t, KindInvalid, KindOf(err))

	require.NoError(t, service.SetCodeViews(ctx, nil))
	data, err := os.ReadFile(settings.SettingsPath())
	require.NoError(t, err)
	require.NotContains(t, string(data), "views:", "no views are stored as no key")
}

func TestSettingsServiceSetTaskViews(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := NewSettingsService(settings.NewStore(settings.SettingsPath()))
	ctx := t.Context()

	views := []settings.TaskView{{ID: "orch", Name: "Orchestrator", Query: "tag:orchestrator is:assigned auth"}}
	require.NoError(t, service.SetTaskViews(ctx, views))
	reopened := NewSettingsService(settings.NewStore(settings.SettingsPath()))
	got, err := reopened.TaskViews(ctx)
	require.NoError(t, err)
	require.Equal(t, views, got, "the query round-trips")

	err = service.SetTaskViews(ctx, []settings.TaskView{{ID: "all", Name: "Mine"}})
	require.Equal(t, KindInvalid, KindOf(err))

	require.NoError(t, service.SetTaskViews(ctx, nil))
	data, err := os.ReadFile(settings.SettingsPath())
	require.NoError(t, err)
	require.NotContains(t, string(data), "views:", "no views are stored as no key")
}

func TestSettingsServiceViewSurfacesKeepEachOther(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := NewSettingsService(settings.NewStore(settings.SettingsPath()))
	ctx := t.Context()

	code := []settings.SessionView{{ID: "c", Name: "Code", Filter: settings.SessionFilter{Match: "all"}}}
	tasks := []settings.TaskView{{ID: "t", Name: "Tasks", Query: "is:blocked"}}
	require.NoError(t, service.SetCodeViews(ctx, code))
	require.NoError(t, service.SetTaskViews(ctx, tasks))
	require.NoError(t, service.SetCodeViews(ctx, code))

	gotTasks, err := service.TaskViews(ctx)
	require.NoError(t, err)
	require.Equal(t, tasks, gotTasks, "saving the Code views keeps the task views")

	require.NoError(t, service.SetTaskViews(ctx, nil))
	gotCode, err := service.CodeViews(ctx)
	require.NoError(t, err)
	require.Equal(t, code, gotCode, "clearing the task views keeps the Code views")
}

func TestSettingsServiceTerminalScrollbarsPersistAndRespectEnvironment(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})
	for _, show := range []bool{true, false} {
		require.NoError(t, service.SetTerminalShowScrollbars(t.Context(), show))
		require.NoError(t, service.SetTheme(t.Context(), "midnight"))
		reopened := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})
		got, err := reopened.Appearance(t.Context())
		require.NoError(t, err)
		require.Equal(t, show, got.TerminalShowScrollbars)
	}
	t.Setenv("HIVE_DESKTOP_APPEARANCE_TERMINAL_SHOW_SCROLLBARS", "true")
	require.NoError(t, service.SetTheme(t.Context(), "dark"))
	got, err := service.Appearance(t.Context())
	require.NoError(t, err)
	require.True(t, got.TerminalShowScrollbars)
	stored, err := settings.LoadPersistedSettings()
	require.NoError(t, err)
	require.False(t, stored.Appearance.TerminalShowScrollbars)
}

func TestSettingsServicePersistsMonochromeAgentIcons(t *testing.T) {
	t.Setenv(settings.EnvConfigDir, filepath.Join(t.TempDir(), "config"))
	service := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})
	for _, monochrome := range []bool{true, false} {
		require.NoError(t, service.SetTerminalMonochromeAgentIcons(t.Context(), monochrome))
		reopened := newSettingsService(SettingsDeps{Store: settings.NewStore(settings.SettingsPath())})
		got, err := reopened.Appearance(t.Context())
		require.NoError(t, err)
		require.Equal(t, monochrome, got.TerminalMonochromeAgentIcons)
	}
}
