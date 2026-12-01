package app

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/colonyops/hive/cmd/desktop/internal/app/ingest"
	"github.com/colonyops/hive/cmd/desktop/internal/app/settings"
	ghsource "github.com/colonyops/hive/cmd/desktop/internal/app/sources/github"
)

// SettingsService owns settings.yaml: reading the resolved values, validating
// a change, persisting it, and applying what can be applied to the running
// subsystems without a restart.
//
// Every setter is load-modify-save so unrelated fields survive; writing a
// fresh single-field Settings would clobber them.
type SettingsService struct {
	store    *settings.Store
	producer *ingest.Producer
	fetchers *ghsource.Fetchers
	// lookPath resolves an editor command against the subprocess PATH
	// (execenv.Resolver.LookPath); nil falls back to this process's own PATH.
	lookPath   func(context.Context, string) (string, error)
	onKeepSent func(context.Context) error
}

// Producer and Fetchers may be nil when no live source subsystem is available.
type SettingsDeps struct {
	Store    *settings.Store
	Producer *ingest.Producer
	Fetchers *ghsource.Fetchers
	LookPath func(context.Context, string) (string, error)
}

func newSettingsService(d SettingsDeps) *SettingsService {
	return &SettingsService{store: d.Store, producer: d.Producer, fetchers: d.Fetchers, lookPath: d.LookPath}
}

// NewSettingsService builds the settings-only service an adapter can use
// before App exists. It does not wire live source updates.
func NewSettingsService(store *settings.Store) *SettingsService {
	return newSettingsService(SettingsDeps{Store: store})
}

// Keybindings returns the persisted shortcut overrides keyed by command id.
// A nil map is normalized to an empty one so callers never null-check it.
func (s *SettingsService) Keybindings(context.Context) (map[string][]string, error) {
	cfg, err := s.store.Effective()
	if err != nil {
		return nil, Wrap(err, KindInternal, "reading settings")
	}
	if cfg.Keybindings == nil {
		return map[string][]string{}, nil
	}
	return cfg.Keybindings, nil
}

// SetKeybindings persists shortcut overrides. An empty map clears the section
// entirely, which is how "reset everything to defaults" is expressed.
func (s *SettingsService) SetKeybindings(_ context.Context, overrides map[string][]string) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		if len(overrides) == 0 {
			current.Keybindings = nil
		} else {
			current.Keybindings = overrides
		}
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

// AppearanceSettings is the persisted presentation configuration. The string
// values are opaque here: the frontend owns each valid set and heals unknown
// values, so "" means "nothing persisted" rather than an error.
type AppearanceSettings struct {
	Theme                           string
	FontFamily                      string
	MonoFontFamily                  string
	InterfaceScale                  int
	DocumentScale                   int
	CodeScale                       int
	TerminalScale                   int
	TerminalFontFamily              string
	TerminalFontWeight              int
	TerminalFontWeightBold          int
	TerminalLineHeight              float64
	TerminalLetterSpacing           int
	TerminalShowScrollbars          bool
	TerminalMonochromeAgentIcons    bool
	TerminalShowWindows             bool
	TerminalShowStatusBar           bool
	TerminalPoolSize                int
	TerminalShowSessionAge          bool
	TerminalSessionAgeThresholdDays int
	CanvasLineSpacing               string
	CanvasPageWidth                 string
}

// ReviewLabels are the preset comments the Drive comment composer offers, the
// shipped ones when settings.yaml names none.
func (s *SettingsService) ReviewLabels(context.Context) ([]settings.ReviewLabel, error) {
	cfg, err := s.store.Effective()
	if err != nil {
		return nil, Wrap(err, KindInternal, "reading settings")
	}
	return cfg.Review.EffectiveLabels(), nil
}

// SetReviewLabels persists the composer's labels in order. A list equal to
// the shipped one, or an empty one, clears the key so settings.yaml keeps no
// copy of the defaults.
func (s *SettingsService) SetReviewLabels(_ context.Context, labels []settings.ReviewLabel) error {
	trimmed := make([]settings.ReviewLabel, 0, len(labels))
	for _, label := range labels {
		trimmed = append(trimmed, settings.ReviewLabel{Title: strings.TrimSpace(label.Title), Icon: strings.TrimSpace(label.Icon)})
	}
	if slices.Equal(trimmed, settings.DefaultReviewLabels) {
		trimmed = nil
	}
	if err := (settings.ReviewSettings{Labels: trimmed}).Validate(); err != nil {
		return Wrap(err, KindInvalid, "saving the review labels")
	}
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Review.Labels = trimmed
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

// ReviewKeepSent is how long the review archive keeps sent reviews.
func (s *SettingsService) ReviewKeepSent(context.Context) (settings.KeepSent, error) {
	cfg, err := s.store.Effective()
	if err != nil {
		return "", Wrap(err, KindInternal, "reading settings")
	}
	return cfg.Review.EffectiveKeepSent(), nil
}

// SetReviewKeepSent saves the preset and prunes the archive to it at once, so
// Off empties it before the call returns.
func (s *SettingsService) SetReviewKeepSent(ctx context.Context, keep settings.KeepSent) error {
	if !keep.Valid() {
		return Errorf(KindInvalid, "keep sent reviews must be one of off, 30d, 90d, 365d, forever")
	}
	stored := keep
	if keep == settings.DefaultKeepSent {
		stored = ""
	}
	if _, err := s.store.Update(func(current *settings.Settings) error {
		current.Review.KeepSent = stored
		return nil
	}); err != nil {
		return Wrap(err, KindInternal, "saving settings")
	}
	if s.onKeepSent != nil {
		if err := s.onKeepSent(ctx); err != nil {
			return Wrap(err, KindInternal, "pruning the review archive")
		}
	}
	return nil
}

// OnReviewKeepSentChange runs after the keep-sent preset is saved. The App
// sets it once the review recorder exists, which is after this service.
func (s *SettingsService) OnReviewKeepSentChange(fn func(context.Context) error) {
	s.onKeepSent = fn
}

// CodeViews are the Code tab's saved views, in the order the switcher lists them.
func (s *SettingsService) CodeViews(context.Context) ([]settings.SessionView, error) {
	cfg, err := s.store.Effective()
	if err != nil {
		return nil, Wrap(err, KindInternal, "reading settings")
	}
	return cfg.Views.Code, nil
}

// SetCodeViews replaces the Code tab's saved views. An empty list clears the key.
func (s *SettingsService) SetCodeViews(_ context.Context, views []settings.SessionView) error {
	if len(views) == 0 {
		views = nil
	}
	return s.setViews("saving the code views", func(v *settings.ViewsSettings) { v.Code = views })
}

// TaskViews are the Tasks view's saved views, in the order the switcher lists them.
func (s *SettingsService) TaskViews(context.Context) ([]settings.TaskView, error) {
	cfg, err := s.store.Effective()
	if err != nil {
		return nil, Wrap(err, KindInternal, "reading settings")
	}
	return cfg.Views.Tasks, nil
}

// SetTaskViews replaces the Tasks view's saved views. An empty list clears the key.
func (s *SettingsService) SetTaskViews(_ context.Context, views []settings.TaskView) error {
	if len(views) == 0 {
		views = nil
	}
	return s.setViews("saving the task views", func(v *settings.ViewsSettings) { v.Tasks = views })
}

// setViews changes one surface's list and keeps the others: each surface's
// switcher sends only its own views.
func (s *SettingsService) setViews(action string, change func(*settings.ViewsSettings)) error {
	var invalid error
	_, err := s.store.Update(func(current *settings.Settings) error {
		next := current.Views
		change(&next)
		if invalid = next.Validate(); invalid != nil {
			return invalid
		}
		current.Views = next
		return nil
	})
	if invalid != nil {
		return Wrap(invalid, KindInvalid, "%s", action)
	}
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) Appearance(context.Context) (AppearanceSettings, error) {
	cfg, err := s.store.Effective()
	if err != nil {
		return AppearanceSettings{}, Wrap(err, KindInternal, "reading settings")
	}
	return AppearanceSettings{
		Theme:                           cfg.Appearance.Theme,
		FontFamily:                      cfg.Appearance.FontFamily,
		MonoFontFamily:                  cfg.Appearance.MonoFontFamily,
		InterfaceScale:                  settings.ClampScale(cfg.Appearance.InterfaceScale, settings.MinInterfaceScale, settings.MaxInterfaceScale),
		DocumentScale:                   settings.ClampScale(cfg.Appearance.DocumentScale, settings.MinDocumentScale, settings.MaxDocumentScale),
		CodeScale:                       settings.ClampScale(cfg.Appearance.CodeScale, settings.MinCodeScale, settings.MaxCodeScale),
		TerminalScale:                   settings.ClampScale(cfg.Appearance.TerminalScale, settings.MinTerminalScale, settings.MaxTerminalScale),
		TerminalFontFamily:              cfg.Appearance.TerminalFontFamily,
		TerminalFontWeight:              cfg.Appearance.TerminalFontWeight,
		TerminalFontWeightBold:          cfg.Appearance.TerminalFontWeightBold,
		TerminalLineHeight:              cfg.Appearance.TerminalLineHeight,
		TerminalLetterSpacing:           cfg.Appearance.TerminalLetterSpacing,
		TerminalShowScrollbars:          cfg.Appearance.TerminalShowScrollbars,
		TerminalMonochromeAgentIcons:    cfg.Appearance.TerminalMonochromeAgentIcons,
		TerminalShowWindows:             cfg.Appearance.TerminalShowWindows,
		TerminalShowStatusBar:           cfg.Appearance.TerminalShowStatusBar,
		TerminalPoolSize:                cfg.Appearance.TerminalPoolSize,
		TerminalShowSessionAge:          cfg.Appearance.TerminalShowSessionAge,
		TerminalSessionAgeThresholdDays: cfg.Appearance.TerminalSessionAgeThresholdDays,
		CanvasLineSpacing:               cfg.Appearance.CanvasLineSpacing,
		CanvasPageWidth:                 cfg.Appearance.CanvasPageWidth,
	}, nil
}

func (s *SettingsService) SetTheme(_ context.Context, theme string) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.Theme = theme
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetFontFamily(_ context.Context, family string) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.FontFamily = family
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetMonoFontFamily(_ context.Context, family string) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.MonoFontFamily = family
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetInterfaceScale(_ context.Context, percent int) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.InterfaceScale = settings.ClampScale(percent, settings.MinInterfaceScale, settings.MaxInterfaceScale)
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetDocumentScale(_ context.Context, percent int) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.DocumentScale = settings.ClampScale(percent, settings.MinDocumentScale, settings.MaxDocumentScale)
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetCodeScale(_ context.Context, percent int) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.CodeScale = settings.ClampScale(percent, settings.MinCodeScale, settings.MaxCodeScale)
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetTerminalScale(_ context.Context, percent int) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.TerminalScale = settings.ClampScale(percent, settings.MinTerminalScale, settings.MaxTerminalScale)
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetTerminalFontFamily(_ context.Context, family string) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.TerminalFontFamily = family
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

// SetTerminalFontWeights writes both weights at once: they are picked together
// in one control, and a normal weight above the bold one is the kind of state
// two independent setters would let a caller land in.
func (s *SettingsService) SetTerminalFontWeights(_ context.Context, weight, weightBold int) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.TerminalFontWeight = weight
		current.Appearance.TerminalFontWeightBold = weightBold
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetTerminalLineHeight(_ context.Context, lineHeight float64) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.TerminalLineHeight = lineHeight
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetTerminalLetterSpacing(_ context.Context, spacing int) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.TerminalLetterSpacing = spacing
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetTerminalShowScrollbars(_ context.Context, show bool) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.TerminalShowScrollbars = show
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetTerminalMonochromeAgentIcons(_ context.Context, monochrome bool) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.TerminalMonochromeAgentIcons = monochrome
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetTerminalShowWindows(_ context.Context, show bool) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.TerminalShowWindows = show
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetTerminalShowStatusBar(_ context.Context, show bool) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.TerminalShowStatusBar = show
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

// AppletDisabled reports whether the user turned an applet off.
func (s *SettingsService) AppletDisabled(id string) (bool, error) {
	cfg, err := s.store.Effective()
	if err != nil {
		return false, err
	}
	return slices.Contains(cfg.Applets.Disabled, id), nil
}

// SetAppletDisabled turns an applet off or back on.
func (s *SettingsService) SetAppletDisabled(id string, disabled bool) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		others := slices.DeleteFunc(slices.Clone(current.Applets.Disabled), func(other string) bool { return other == id })
		if disabled {
			others = append(others, id)
		}
		current.Applets.Disabled = others
		return nil
	})
	return err
}

// ForgetApplet removes every choice made about an id: whether it was off, and its chords, including those of commands the new applet does not declare.
func (s *SettingsService) ForgetApplet(id string) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Applets.Forget(id)
		maps.DeleteFunc(current.Keybindings, func(command string, _ []string) bool {
			return command == "applet."+id || strings.HasPrefix(command, "applet."+id+".")
		})
		return nil
	})
	return err
}

func (s *SettingsService) SetTerminalPoolSize(_ context.Context, size int) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.TerminalPoolSize = size
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetTerminalSessionAge(_ context.Context, enabled bool, thresholdDays int) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.TerminalShowSessionAge = enabled
		current.Appearance.TerminalSessionAgeThresholdDays = thresholdDays
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetCanvasLineSpacing(_ context.Context, spacing string) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.CanvasLineSpacing = spacing
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

func (s *SettingsService) SetCanvasPageWidth(_ context.Context, width string) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Appearance.CanvasPageWidth = width
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

// NotificationSettings is the resolved notification configuration.
type NotificationSettings struct {
	Enabled bool
	// Delivery is where an eligible notification surfaces: "auto" (an OS
	// banner only while the app is unfocused), "system", or "app".
	Delivery string
	Sound    bool
}

func (s *SettingsService) Notifications(context.Context) (NotificationSettings, error) {
	cfg, err := s.store.Effective()
	if err != nil {
		return NotificationSettings{}, Wrap(err, KindInternal, "reading settings")
	}
	return NotificationSettings{
		Enabled:  cfg.Notifications.Enabled,
		Delivery: cfg.Notifications.Delivery,
		Sound:    cfg.Notifications.Sound,
	}, nil
}

func (s *SettingsService) SetNotifications(_ context.Context, in NotificationSettings) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Notifications.Enabled = in.Enabled
		current.Notifications.Delivery = settings.ResolveNotificationDelivery(in.Delivery)
		current.Notifications.Sound = in.Sound
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

// OnboardingCompleted reports whether first run has been walked to its end.
func (s *SettingsService) OnboardingCompleted(context.Context) (bool, error) {
	cfg, err := s.store.Effective()
	if err != nil {
		return false, Wrap(err, KindInternal, "reading settings")
	}
	return cfg.Onboarding.Completed, nil
}

// SetOnboardingCompleted retires first run. There is no way back through the
// API on purpose: a person who wants to walk it again deletes the key.
func (s *SettingsService) SetOnboardingCompleted(context.Context) error {
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Onboarding.Completed = true
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

// GithubSettings is the GitHub integration's polling configuration. It is
// carried as a Duration: the seconds encoding is a wire concern.
type GithubSettings struct {
	PollInterval    time.Duration
	MinPollInterval time.Duration
}

// SetUpdatesEnabled persists the user's value and returns the effective value
// after any process environment override is reapplied.
func (s *SettingsService) SetUpdatesEnabled(enabled bool) (bool, error) {
	effective, err := s.store.Update(func(current *settings.Settings) error {
		current.Updates.Enabled = enabled
		return nil
	})
	if err != nil {
		return false, Wrap(err, KindInternal, "saving settings")
	}
	return effective.Updates.Enabled, nil
}

func (s *SettingsService) Github(context.Context) (GithubSettings, error) {
	cfg, err := s.store.Effective()
	if err != nil {
		return GithubSettings{}, Wrap(err, KindInternal, "reading settings")
	}
	return GithubSettings{PollInterval: cfg.Polling.Interval, MinPollInterval: settings.MinPollInterval}, nil
}

// SetGithub validates against the floor, persists, and applies to the running
// producer and fetch layer. A caller below the floor is rejected rather than
// clamped: an API caller asking to poll every second should be told no, where
// a settings.yaml written by hand is clamped at load.
func (s *SettingsService) SetGithub(_ context.Context, in GithubSettings) error {
	if in.PollInterval < settings.MinPollInterval {
		return Errorf(KindInvalid, "poll interval must be at least %d seconds", int(settings.MinPollInterval/time.Second))
	}

	effective, err := s.store.Update(func(current *settings.Settings) error {
		current.Polling.Interval = in.PollInterval
		return nil
	})
	if err != nil {
		return Wrap(err, KindInternal, "saving settings")
	}
	interval := effective.Polling.Interval
	if s.producer != nil {
		s.producer.SetInterval(interval)
	}
	if s.fetchers != nil {
		s.fetchers.SetSearchTTL(interval)
	}
	return nil
}

// Editor returns the configured editor command, or "" when none is set.
func (s *SettingsService) Editor(context.Context) (string, error) {
	cfg, err := s.store.Effective()
	if err != nil {
		return "", Wrap(err, KindInternal, "reading settings")
	}
	return cfg.Editor.Command, nil
}

// DaemonHivePath is daemon.hive_path, empty when unset or unreadable.
func (s *SettingsService) DaemonHivePath(context.Context) string {
	cfg, err := s.store.Effective()
	if err != nil {
		return ""
	}
	return cfg.Daemon.HivePath
}

// SessionEndDelay is zero when settings cannot be read; the caller takes the
// shipped value.
func (s *SettingsService) SessionEndDelay(context.Context) time.Duration {
	cfg, err := s.store.Effective()
	if err != nil {
		return 0
	}
	return cfg.AgentWorkspaces.SessionEndDelay
}

// EditorTitle is the display title a configured command is labelled with, and
// "" for no command at all.
func (s *SettingsService) EditorTitle(command string) string {
	if command == "" {
		return ""
	}
	return editorTitle(command)
}

// SetEditor persists the editor command. Empty clears the setting; anything
// else must be a single word — a command name or path, never a command line —
// the same rule agent commands follow (ADR a-workspace-declares-its-own-authority).
func (s *SettingsService) SetEditor(_ context.Context, command string) error {
	command = strings.TrimSpace(command)
	if len(strings.Fields(command)) > 1 {
		return Errorf(KindInvalid, "the editor command must be a single word, without flags")
	}
	_, err := s.store.Update(func(current *settings.Settings) error {
		current.Editor.Command = command
		return nil
	})
	return Wrap(err, KindInternal, "saving settings")
}

// EditorChoices reports the known editor catalogue with each command resolved
// against the subprocess PATH, for the Settings selector.
func (s *SettingsService) EditorChoices(ctx context.Context) []EditorChoice {
	return detectEditors(ctx, s.lookPath)
}
