// Package settings resolves the desktop app's typed settings and on-disk
// locations. Desktop-owned overrides use the HIVE_DESKTOP_ prefix; XDG and
// shared Hive inputs remain external boundaries.
package settings

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/config"
	"github.com/colonyops/hive/pkg/pathutil"
)

const (
	EnvDataDir     = "HIVE_DESKTOP_DATA_DIR"
	EnvHiveDataDir = config.EnvDesktopDataDir
	EnvConfigDir   = "HIVE_DESKTOP_CONFIG_DIR"
	EnvFlowsDir    = "HIVE_DESKTOP_FLOWS_DIR"
	EnvActionsPath = "HIVE_DESKTOP_ACTIONS_PATH"
	EnvMockMode    = "HIVE_DESKTOP_DEVELOPMENT_MOCKS_MODE"
	EnvE2EHarness  = "HIVE_DESKTOP_E2E_HARNESS"

	EnvHTTPEnabled = "HIVE_DESKTOP_HTTP_ENABLED"
	EnvHTTPPort    = "HIVE_DESKTOP_HTTP_PORT"

	// EnvAgentWorkspacesDir is the environment name behind
	// agent_workspaces.dir. Named here, duplicating the settings.go struct
	// tag, because a struct tag cannot reference a const and startup reports
	// provenance by name.
	EnvAgentWorkspacesDir = "HIVE_DESKTOP_AGENT_WORKSPACES_DIR"

	EnvPerfEnabled        = "HIVE_DESKTOP_DEVELOPMENT_PERF_ENABLED"
	EnvDisableAutomations = "HIVE_DESKTOP_DEVELOPMENT_DISABLE_AUTOMATIONS"

	// EnvDaemonHivePath is the environment name behind daemon.hive_path,
	// duplicated for the same reason as EnvAgentWorkspacesDir.
	EnvDaemonHivePath = "HIVE_DESKTOP_DAEMON_HIVE_PATH"
)

// Paths is the immutable startup snapshot of every desktop-owned location.
// Runtime code receives this value instead of resolving process environment
// repeatedly.
type Paths struct {
	DataDir string
	// HiveDataDir holds hive.db, shared with the external hive CLI. It is
	// HIVE_DESKTOP_HIVE_DATA_DIR, then HIVE_DATA_DIR, then DataDir. Dev sets the
	// first to the installed hive data dir so sessions created in dev land in
	// the real database while desktop state stays isolated.
	HiveDataDir string
	StateDir    string
	ConfigDir   string
	FlowsDir    string
	ActionsPath string
	AppletsDir  string
	// AgentWorkspacesDir is the agent-workspace root: agent_workspaces.dir,
	// resolved and `~`-expanded, or <ConfigDir>/workspaces when unset.
	AgentWorkspacesDir   string
	SettingsPath         string
	CredentialsIndexPath string
	LogFile              string
	// ReportsDir holds the diagnostic bundles "Report a problem" writes. It is
	// resolved here so the reporter and the system service's path allowlist
	// cannot disagree about where they live.
	ReportsDir          string
	DataDirOverridden   bool
	ConfigDirOverridden bool
}

// ResolveOptions carries the settings-derived inputs to path resolution. They
// are arguments rather than a post-hoc copy because Paths is a snapshot:
// every field is resolved once, by one function.
type ResolveOptions struct {
	// MockMode only affects the isolated onboarding flow path.
	MockMode string
	// AgentWorkspacesDir is settings' agent_workspaces.dir. Empty resolves to
	// <ConfigDir>/workspaces; a leading `~` is expanded here.
	AgentWorkspacesDir string
	// Env reads the HIVE_DESKTOP_* overrides. Nil is the process environment.
	Env func(string) string
	// Getenv reads the hive data dir variables. main passes the login shell's
	// environment, where a user exports HIVE_DATA_DIR for the CLI. nil reads
	// only HIVE_DESKTOP_HIVE_DATA_DIR from this process, so a test that
	// isolates DataDir never reaches a HIVE_DATA_DIR in the developer's shell.
	Getenv func(string) string
}

// ResolvePaths applies explicit environment overrides over bootstrap and
// settings values, then XDG defaults.
func ResolvePaths(b Bootstrap, opts ResolveOptions) Paths {
	env := opts.Env
	if env == nil {
		env = os.Getenv
	}

	dataDir := env(EnvDataDir)
	dataOverride := dataDir != ""
	if !dataOverride {
		dataDir = b.DataDir
		if dataDir == "" {
			dataDir = filepath.Join(pathutil.XDGDataHome(), "hive")
		}
	}

	configDir := env(EnvConfigDir)
	configOverride := configDir != ""
	if !configOverride {
		configDir = b.ConfigDir
		if configDir == "" {
			configDir = filepath.Join(pathutil.XDGConfigHome(), "hive", "desktop")
		}
	}

	getenv := opts.Getenv
	if getenv == nil {
		getenv = desktopOnlyGetenv(env)
	}
	// DataDir, not config.DefaultDataDir, is the fallback: an isolated desktop
	// data dir keeps its hive.db beside it.
	hiveDataDir := config.ResolveDataDir(getenv, dataDir)

	stateDir := filepath.Join(dataDir, "desktop")
	flowsDir := env(EnvFlowsDir)
	if flowsDir == "" {
		if opts.MockMode == MockOnboarding {
			flowsDir = onboardingFlowsDir()
		}
		if flowsDir == "" {
			flowsDir = filepath.Join(configDir, "flows")
		}
	}
	actionsPath := env(EnvActionsPath)
	if actionsPath == "" {
		actionsPath = filepath.Join(configDir, "actions.yml")
	}

	agentWorkspacesDir := env(EnvAgentWorkspacesDir)
	if agentWorkspacesDir == "" {
		agentWorkspacesDir = opts.AgentWorkspacesDir
	}
	if agentWorkspacesDir == "" {
		agentWorkspacesDir = filepath.Join(configDir, "workspaces")
	} else {
		agentWorkspacesDir = pathutil.ExpandHome(agentWorkspacesDir)
	}

	return Paths{
		DataDir:              dataDir,
		HiveDataDir:          hiveDataDir,
		StateDir:             stateDir,
		ConfigDir:            configDir,
		FlowsDir:             flowsDir,
		ActionsPath:          actionsPath,
		AppletsDir:           filepath.Join(configDir, "applets"),
		AgentWorkspacesDir:   agentWorkspacesDir,
		SettingsPath:         filepath.Join(configDir, settingsFileName),
		CredentialsIndexPath: filepath.Join(stateDir, "credentials.json"),
		LogFile:              config.LogFilePath(hiveDataDir),
		ReportsDir:           filepath.Join(dataDir, "reports"),
		DataDirOverridden:    dataOverride || b.DataDir != "",
		ConfigDirOverridden:  configOverride || b.ConfigDir != "",
	}
}

// LogHiveDataDir records which hive.db this run opens. probeErr is why the
// login shell could not be read, if it could not. A failed probe hides a
// HIVE_DATA_DIR that the user exports from a shell startup file, so the app
// falls back to its own data dir and can open a different hive.db than the
// run before did.
func LogHiveDataDir(logger zerolog.Logger, paths Paths, probeErr error) {
	inProcess := os.Getenv(EnvHiveDataDir) != "" || os.Getenv(config.EnvDataDir) != ""
	if probeErr != nil && !inProcess {
		logger.Warn().Err(probeErr).Str("hive_data_dir", paths.HiveDataDir).
			Msg("login shell environment unavailable, so HIVE_DATA_DIR was not read; hive.db is in the desktop data dir for this run")
		return
	}
	logger.Info().Str("hive_data_dir", paths.HiveDataDir).Msg("resolved the hive data dir")
}

func desktopOnlyGetenv(env func(string) string) func(string) string {
	return func(name string) string {
		if name != EnvHiveDataDir {
			return ""
		}
		return env(name)
	}
}

func envMockMode() string {
	mode := os.Getenv(EnvMockMode)
	if mode == "" || mode == MockLive {
		return ""
	}
	return mode
}

func defaultPaths() Paths {
	b, _ := LoadBootstrap()
	return ResolvePaths(b, ResolveOptions{MockMode: envMockMode()})
}

// Package-level helpers are retained for isolated tests and e2e harnesses.
// Production runtime code uses the Paths snapshot injected from main.
func DataDir() string      { return defaultPaths().DataDir }
func StateDir() string     { return defaultPaths().StateDir }
func ConfigDir() string    { return defaultPaths().ConfigDir }
func FlowsDir() string     { return defaultPaths().FlowsDir }
func ActionsPath() string  { return defaultPaths().ActionsPath }
func SettingsPath() string { return defaultPaths().SettingsPath }
func ReportsDir() string   { return defaultPaths().ReportsDir }
func MockMode() string     { return envMockMode() }

var onboardingFlowsDir = sync.OnceValue(func() string {
	dir, err := os.MkdirTemp("", "hive-desktop-onboarding-")
	if err != nil {
		return ""
	}
	return dir
})

// E2EHarnessMarkerValid reports whether HIVE_DESKTOP_E2E_HARNESS carries the 256-bit
// hex marker cmd/desktop/e2e/scripts/run-docker.sh mints. It keeps mock mode alone
// from enabling what only the e2e harness may use.
func E2EHarnessMarkerValid() bool {
	marker := strings.TrimSpace(os.Getenv(EnvE2EHarness))
	if len(marker) != 64 {
		return false
	}
	_, err := hex.DecodeString(marker)
	return err == nil
}
