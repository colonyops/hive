package app

import (
	"context"
	"os/exec"
	"path/filepath"

	"github.com/colonyops/hive/internal/domain/server"
	"github.com/colonyops/hive/internal/platform/execenv"
)

// EditorChoice is one editor the Settings selector offers: a CLI command, the
// display title it is shown as, and whether the command resolves on the
// subprocess PATH right now.
type EditorChoice struct {
	Command string
	Title   string
	Found   bool
}

// knownEditors is the catalogue behind the Settings selector — each one a CLI
// launcher that takes a directory argument and returns immediately. The
// setting stores the command, not an enum, so a YAML-authored command outside
// this list still works; it just labels itself.
var knownEditors = []EditorChoice{
	{Command: "zed", Title: "Zed"},
	{Command: "code", Title: "VS Code"},
	{Command: "cursor", Title: "Cursor"},
	{Command: "subl", Title: "Sublime Text"},
}

// editorTitle maps a configured command onto its display title, falling back
// to the command itself for one outside the known catalogue.
func editorTitle(command string) string {
	for _, e := range knownEditors {
		if e.Command == command {
			return e.Title
		}
	}
	return command
}

// remoteEditorArgs are the arguments that make command open path on a
// server over SSH. Only VS Code, Cursor and Zed take a remote path. None of
// them passes -F to ssh, so a server with its own ssh config is refused.
func remoteEditorArgs(command, name string, host server.Host, path string) ([]string, error) {
	if err := checkRemoteEditor(command, name, host); err != nil {
		return nil, err
	}
	if filepath.Base(command) == "zed" {
		return []string{"ssh://" + host.Name + path}, nil
	}
	return []string{"--remote", "ssh-remote+" + host.Name, path}, nil
}

// checkRemoteEditor refuses an editor or a server that remoteEditorArgs
// cannot build a launch for.
func checkRemoteEditor(command, name string, host server.Host) error {
	if host.ConfigFile != "" {
		return Errorf(KindUnavailable, "server %q sets ssh_config, and no editor can open a path over SSH with its own ssh config", name)
	}
	switch filepath.Base(command) {
	case "code", "cursor", "zed":
		return nil
	}
	return Errorf(KindUnavailable, "%s cannot open a path on server %q over SSH; choose VS Code, Cursor or Zed in Settings › General", editorTitle(command), name)
}

// launchEditor runs the configured editor with args and returns without
// waiting for it. Callers pass paths they resolved themselves -- never one a
// request supplied -- because this execs an arbitrary configured program.
func launchEditor(ctx context.Context, env *execenv.Resolver, command string, args ...string) error {
	if command == "" {
		return Errorf(KindInvalid, "no editor is configured; choose one in Settings › General")
	}
	path, err := env.LookPath(ctx, command)
	if err != nil {
		return Errorf(KindInvalid, "editor %q was not found on PATH; choose another in Settings › General", command)
	}
	// WithoutCancel: the editor must outlive the request that launched it —
	// a request-scoped context would kill it the moment the response is sent.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), path, args...)
	cmd.Env = env.Environ(ctx)
	if err := cmd.Start(); err != nil {
		return Wrap(err, KindInternal, "launching %s", command)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// detectEditors reports the known catalogue with each command resolved
// through lookPath — the resolver's, so the answer matches what a launch
// would actually find (ADR subprocess-environment), not the desktop process's own PATH.
func detectEditors(ctx context.Context, lookPath func(context.Context, string) (string, error)) []EditorChoice {
	if lookPath == nil {
		lookPath = func(_ context.Context, name string) (string, error) { return exec.LookPath(name) }
	}
	choices := make([]EditorChoice, len(knownEditors))
	for i, e := range knownEditors {
		_, err := lookPath(ctx, e.Command)
		e.Found = err == nil
		choices[i] = e
	}
	return choices
}
