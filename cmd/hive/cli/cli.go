// Package cli is the hive command line program. It is a package, not a main
// package, because two programs run it: cmd/hive and the wrapper at the
// module root.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/rs/zerolog"

	"github.com/urfave/cli/v3"

	"github.com/colonyops/hive/cmd/hive/internal/app"
	"github.com/colonyops/hive/cmd/hive/internal/commands"
	"github.com/colonyops/hive/cmd/hive/internal/config"
	"github.com/colonyops/hive/cmd/hive/internal/plugins"
	"github.com/colonyops/hive/cmd/hive/internal/plugins/claude"
	"github.com/colonyops/hive/cmd/hive/internal/plugins/contextdir"
	"github.com/colonyops/hive/cmd/hive/internal/plugins/github"
	"github.com/colonyops/hive/cmd/hive/internal/plugins/lazygit"
	"github.com/colonyops/hive/cmd/hive/internal/plugins/neovim"
	plugintmux "github.com/colonyops/hive/cmd/hive/internal/plugins/tmux"
	"github.com/colonyops/hive/cmd/hive/internal/styles"
	"github.com/colonyops/hive/cmd/hive/internal/theme"
	hiveconfig "github.com/colonyops/hive/internal/config"
	"github.com/colonyops/hive/internal/hive"
	"github.com/colonyops/hive/internal/hive/doctor"
	"github.com/colonyops/hive/internal/hive/events"
	"github.com/colonyops/hive/internal/hive/servers"
	"github.com/colonyops/hive/internal/platform/credentials"
	tmuxexec "github.com/colonyops/hive/internal/platform/tmux/exec"
	"github.com/colonyops/hive/pkg/buildinfo"
	"github.com/colonyops/hive/pkg/executil"
	"github.com/colonyops/hive/pkg/logutils"
)

var (
	// Build information. Populated at build-time via -ldflags flag, which
	// cmd/hive/.goreleaser.yml points at this package. When installed via
	// `go install module@version`, buildinfo.Resolve reads these from
	// runtime/debug.BuildInfo instead.

	version = "dev"
	commit  = "HEAD"
	date    = "now"
)

func buildString(info buildinfo.Info) string {
	short := info.Commit
	if len(short) > 7 {
		short = short[:7]
	}

	return fmt.Sprintf("%s (%s) %s", info.Version, short, info.Date)
}

func hiveBuildInfo(info buildinfo.Info) app.BuildInfo {
	return app.BuildInfo{Version: info.Version, Commit: info.Commit, Date: info.Date}
}

// isShellCompletion reports whether the process was invoked for shell
// completion. It mirrors urfave/cli's own detection: --generate-shell-completion
// must be the last argument with no "--" preceding it. Also matches the
// "completion" subcommand used to generate static completion scripts.
func isShellCompletion(args []string) bool {
	if len(args) < 2 {
		return false
	}

	// Static script generation: `hive completion bash`
	if args[1] == "completion" {
		return true
	}

	// Dynamic completion: last arg is the flag, and no "--" precedes it
	last := args[len(args)-1]
	if last != "--generate-shell-completion" {
		return false
	}
	for _, arg := range args[1 : len(args)-1] {
		if arg == "--" {
			return false
		}
	}
	return true
}

// commandPath returns the subcommand words in args, such as ["daemon", "run"]
// for `hive --config x daemon run --wait-lock`. It skips the root command's
// flags and the values of the ones that take a value.
func commandPath(root *cli.Command, args []string) []string {
	takesValue := map[string]bool{}
	for _, flag := range root.Flags {
		if _, isBool := flag.(*cli.BoolFlag); isBool {
			continue
		}
		for _, name := range flag.Names() {
			takesValue[name] = true
		}
	}

	var path []string
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") {
			path = append(path, arg)
			continue
		}
		if len(path) > 0 {
			break
		}
		name := strings.TrimLeft(arg, "-")
		if !strings.Contains(name, "=") && takesValue[name] {
			i++
		}
	}
	return path
}

// skipsEngine reports whether a command runs without the hive runtime:
// daemon and servers reach a daemon or are one, so opening hive.db and the
// plugins in the client is wasted work.
func skipsEngine(path []string) bool {
	return len(path) > 0 && (path[0] == "daemon" || path[0] == "servers" || path[0] == "mcp")
}

// startRuntime opens hive.db and builds the engine. The engine writes command
// output to out.
func startRuntime(
	ctx context.Context,
	logger zerolog.Logger,
	cfg *config.Config,
	dataDir string,
	info buildinfo.Info,
	exec executil.Executor,
	tmuxClient *tmuxexec.Client,
	out io.Writer,
) (*hive.Runtime, error) {
	rt, err := hive.StartRuntime(ctx, &cfg.Config, hive.RuntimeOptions{
		ScriptsVersion: info.Version,
		Ports: hive.Ports{
			Executor:   exec,
			Mux:        tmuxClient,
			PaneSource: tmuxClient,
			DataDir:    dataDir,
			Styler:     styles.CLIOutputStyler{},
			Stdout:     out,
			Stderr:     os.Stderr,
			Logger:     logger,
			Credentials: credentials.NewKeychainStoreWithService(
				filepath.Join(dataDir, "drive", "credentials.json"),
				os.Getenv(credentials.EnvKeyringService),
			),
		},
	})
	if err != nil {
		return nil, err
	}
	events.RegisterDebugLogger(logger, rt.Bus())
	hive.NewNotificationRouter(rt.Bus()).Register()
	return rt, nil
}

// Main runs the hive CLI and exits the process.
func Main() {
	Run(buildinfo.Resolve(version, commit, date))
}

// Run runs the hive CLI and reports info as its build. Hive Desktop calls it
// when its executable is invoked as hive, so the CLI reports the desktop's
// stamped version instead of this package's own.
func Run(info buildinfo.Info) {
	ctx := context.Background()

	var (
		logCloser   func()
		logger      zerolog.Logger
		cliLog      zerolog.Logger
		hiveApp     = &app.App{}
		hiveRuntime *hive.Runtime
		pluginMgr   *plugins.Manager
	)

	flags := &commands.Flags{}

	app := &cli.Command{
		Name:      "hive",
		Usage:     "Manage multiple AI agent sessions",
		UsageText: "hive [global options] command [command options]",
		Description: `Hive creates isolated git environments for running multiple AI agents in parallel.

Instead of managing worktrees manually, hive handles cloning, recycling, and
spawning terminal sessions with your preferred AI tool.

Run 'hive' with no arguments to open the interactive session manager.
Run 'hive new' to create a new session from the current repository.`,
		Version:               buildString(info),
		EnableShellCompletion: true,

		ConfigureShellCompletionCommand: commands.ConfigureCompletionCommand,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:        "log-level",
				Usage:       "log level (debug, info, warn, error, fatal, panic)",
				Sources:     cli.EnvVars("HIVE_LOG_LEVEL"),
				Value:       "info",
				Destination: &flags.LogLevel,
			},
			&cli.StringFlag{
				Name:        "log-file",
				Usage:       "path to log file (defaults to <data-dir>/hive.log)",
				Sources:     cli.EnvVars("HIVE_LOG_FILE"),
				Destination: &flags.LogFile,
			},
			&cli.StringFlag{
				Name:        "config",
				Aliases:     []string{"c"},
				Usage:       "path to config file",
				Sources:     cli.EnvVars(hiveconfig.EnvConfig),
				Value:       hiveconfig.DefaultConfigPath(),
				Destination: &flags.ConfigPath,
			},
			&cli.StringFlag{
				Name:        "data-dir",
				Usage:       "path to data directory",
				Sources:     cli.EnvVars(hiveconfig.EnvDataDir),
				Value:       hiveconfig.DefaultDataDir(),
				Destination: &flags.DataDir,
			},
		},
		Before: func(ctx context.Context, c *cli.Command) (context.Context, error) {
			// Skip heavy initialization during shell completion. The
			// completion handler only needs the command tree (already
			// registered) to suggest subcommands and flags.
			if isShellCompletion(os.Args) {
				return ctx, nil
			}
			path := commandPath(c, os.Args)
			// init runs before any config exists, so it skips the config load too.
			if len(path) > 0 && path[0] == "init" {
				hiveApp.Build = hiveBuildInfo(info)
				return ctx, nil
			}

			// Always log to a file; use explicit path or default to <datadir>/hive.log
			level, err := zerolog.ParseLevel(flags.LogLevel)
			if err != nil {
				return ctx, fmt.Errorf("setup logger: %w", err)
			}
			logOpts := logutils.Options{Service: logutils.ServiceNameCLI, Level: level, File: flags.ResolvedLogFile()}
			if logOpts.File == "" {
				logOpts.JSON = []io.Writer{os.Stdout}
			}
			l, closer, err := logutils.NewRoot(logOpts)
			if err != nil {
				return ctx, fmt.Errorf("setup logger: %w", err)
			}
			logger = l
			cliLog = logutils.Component(logger, "cli")
			logCloser = closer

			cfg, err := config.Load(flags.ConfigPath, flags.DataDir)
			if err != nil {
				return ctx, fmt.Errorf("load config: %w", err)
			}

			// Apply configured theme (validation ensures name is valid)
			palette, _ := theme.Get(cfg.TUI.Theme)
			styles.SetTheme(palette)

			if skipsEngine(path) {
				hiveApp.Logger = logger
				hiveApp.Config = cfg
				hiveApp.ConfigPath = flags.ConfigPath
				hiveApp.Build = hiveBuildInfo(info)
				// No engine, so no local session API: these commands reach
				// only the daemon on this machine or on a server.
				hiveApp.Servers = servers.New(logger, nil, cfg.Servers, info.Version)
				// The protocol of hive mcp serve owns stdout.
				hiveApp.OpenEngine = func(ctx context.Context) (*hive.Runtime, error) {
					tmuxClient := tmuxexec.NewDefault(logger)
					return startRuntime(ctx, logger, cfg, flags.DataDir, info, &executil.RealExecutor{}, tmuxClient, os.Stderr)
				}
				return ctx, nil
			}

			exec := &executil.RealExecutor{}
			tmuxClient := tmuxexec.NewDefault(logger)
			hiveRuntime, err = startRuntime(ctx, logger, cfg, flags.DataDir, info, exec, tmuxClient, os.Stdout)
			if err != nil {
				return ctx, err
			}

			engine := hiveRuntime.Engine()
			kvStore := engine.KV()

			// Create all plugin instances, collect availability info for doctor,
			// then register with the manager.
			type configuredPlugin struct {
				plugin   plugins.Plugin
				disabled bool
			}

			isDisabled := func(flag *bool) bool {
				return flag != nil && !*flag
			}

			shellPool := plugins.NewWorkerPool(cfg.Plugins.ShellWorkers)
			commandSet := plugins.NewCommandSet(config.DefaultUserCommands(), cfg.UserCommands)

			allPlugins := []configuredPlugin{
				{plugin: github.New(logger, cfg.Plugins.GitHub, kvStore), disabled: isDisabled(cfg.Plugins.GitHub.Enabled)},
				{plugin: lazygit.New(cfg.Plugins.LazyGit), disabled: isDisabled(cfg.Plugins.LazyGit.Enabled)},
				{plugin: neovim.New(cfg.Plugins.Neovim), disabled: isDisabled(cfg.Plugins.Neovim.Enabled)},
				{plugin: contextdir.New(cfg.Plugins.ContextDir, cfg.ContextDir()), disabled: isDisabled(cfg.Plugins.ContextDir.Enabled)},
				{plugin: claude.New(cfg.Plugins.Claude), disabled: isDisabled(cfg.Plugins.Claude.Enabled)},
				{plugin: plugintmux.New(cfg.Plugins.Tmux), disabled: isDisabled(cfg.Plugins.Tmux.Enabled)},
			}

			pluginInfos := make([]doctor.PluginInfo, len(allPlugins))
			for i, candidate := range allPlugins {
				p := candidate.plugin
				pluginInfos[i] = doctor.PluginInfo{
					Name:      p.Name(),
					Available: p.Available(),
					Disabled:  candidate.disabled,
				}
			}

			pluginMgr = plugins.NewManager(logger, shellPool, commandSet)
			for _, candidate := range allPlugins {
				pluginMgr.Register(candidate.plugin)
			}

			// Initialize plugins (errors are logged but don't stop startup)
			if err := pluginMgr.InitAll(ctx); err != nil {
				cliLog.Warn().Err(err).Msg("plugin initialization error")
			}

			// Populate the pre-allocated App struct (commands already hold a pointer to it)
			*hiveApp = *app.NewApp(logger, engine, cfg, tmuxClient, pluginMgr, commandSet, pluginInfos, flags.ConfigPath)
			hiveApp.Build = hiveBuildInfo(info)
			hiveApp.Servers = servers.New(logger, hiveApp.SessionAPI(), cfg.Servers, info.Version)
			hiveApp.Sources = app.BuildSourceRegistry(logger, cfg, exec, kvStore)
			return ctx, nil
		},
		After: func(ctx context.Context, c *cli.Command) error {
			if pluginMgr != nil {
				pluginMgr.CloseAll()
			}
			if hiveApp.Servers != nil {
				hiveApp.Servers.Close()
			}

			var closeErr error
			if hiveRuntime != nil {
				if closeErr = hiveRuntime.Close(); closeErr != nil {
					cliLog.Error().Err(closeErr).Msg("failed to close hive runtime")
				}
			}

			// After the runtime has joined its goroutines, so none of them
			// writes to a closed log file.
			if logCloser != nil {
				logCloser()
			}
			return closeErr
		},
	}

	tuiCmd := commands.NewTuiCmd(flags, hiveApp)

	app = commands.NewNewCmd(flags, hiveApp).Register(app)
	app = commands.NewPruneCmd(flags, hiveApp).Register(app)
	app = commands.NewDoctorCmd(flags, hiveApp).Register(app)
	app = commands.NewBatchCmd(flags, hiveApp).Register(app)
	app = commands.NewDriveCmd(flags, hiveApp).Register(app)
	app = commands.NewMsgCmd(flags, hiveApp).Register(app)
	app = commands.NewDocCmd(flags, hiveApp).Register(app)
	app = commands.NewSessionCmd(flags, hiveApp).Register(app)
	app = commands.NewReviewCmd(flags, hiveApp).Register(app)
	app = commands.NewTodoCmd(flags, hiveApp).Register(app)
	app = commands.NewConfigCmd(flags, hiveApp).Register(app)
	app = commands.NewDetectCmd(flags, hiveApp).Register(app)
	app = commands.NewHoneycombCmd(flags, hiveApp).Register(app)
	app = commands.NewWorkspaceCmd(flags, hiveApp).Register(app)
	app = commands.NewInboxChatCmd(hiveApp).Register(app)
	app = commands.NewInitCmd(flags, hiveApp).Register(app)
	app = commands.NewDesktopCmd(flags, hiveApp).Register(app)
	app = commands.NewMCPCmd(flags, hiveApp).Register(app)
	app = commands.NewExperimentalCmd(flags, hiveApp).Register(app)
	app = commands.NewDaemonCmd(flags, hiveApp).Register(app)
	app = commands.NewServersCmd(flags, hiveApp).Register(app)

	// Register TUI flags on root command
	app.Flags = append(app.Flags, tuiCmd.Flags()...)
	app = commands.NewEngineCmd(flags, hiveApp).Register(app)

	// Set TUI as default action when no subcommand is provided
	app.Action = func(ctx context.Context, c *cli.Command) error {
		if c.Args().Len() > 0 {
			return fmt.Errorf("unknown command %q. Run 'hive --help' for usage", c.Args().First())
		}
		return tuiCmd.Run(ctx, c)
	}

	commands.ApplyErrorRules(app, os.Args)
	os.Exit(commands.ReportError(os.Stderr, app.Run(ctx, os.Args)))
}
