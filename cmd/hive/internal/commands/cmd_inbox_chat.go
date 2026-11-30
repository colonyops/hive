package commands

import (
	"context"
	"fmt"
	"os"

	"github.com/urfave/cli/v3"

	"github.com/colonyops/hive/cmd/hive/internal/app"
	"github.com/colonyops/hive/cmd/hive/internal/serverattach"
	"github.com/colonyops/hive/internal/domain/multiplexer"
	"github.com/colonyops/hive/internal/hive/chatapi"
	"github.com/colonyops/hive/internal/ops/chats"
)

// InboxChatCmd adds the hive inbox and hive chat groups. Their commands are
// the catalog's inbox and chat operations, which EngineCmd merges in, and
// hive chat attach, which takes over the terminal.
type InboxChatCmd struct {
	app    *app.App
	server string
}

func NewInboxChatCmd(a *app.App) *InboxChatCmd { return &InboxChatCmd{app: a} }

func (cmd *InboxChatCmd) Register(root *cli.Command) *cli.Command {
	root.Commands = append(root.Commands,
		&cli.Command{
			Name:  "inbox",
			Usage: "Read and triage the Hive Desktop inbox",
			Description: `The inbox operations of the catalog: feeds, items, their events and
sessions, source refresh, the action catalog and action runs. They run where
the inbox pipeline runs: the hive daemon when config.yaml has
experimental.daemon on, else Hive Desktop, which must then be open.`,
		},
		&cli.Command{
			Name:  "chat",
			Usage: "Start and manage agent workspace chats",
			Description: `The chat, agent workspace and schedule operations of the catalog. They run
where the chats run: the hive daemon when config.yaml has experimental.daemon
on, else Hive Desktop, which must then be open.

--server runs them on a server under servers: in config.yaml, whose own
config.yaml must have experimental.daemon on. A chat there is <server>:<id>.

A scheduled chat runs "hive chat end" when its task is done. It reads the
chat's end token from HIVE_AGENT_SESSION_TOKEN.`,
			Commands: []*cli.Command{cmd.attachCmd()},
		},
	)
	return root
}

func (cmd *InboxChatCmd) attachCmd() *cli.Command {
	return &cli.Command{
		Name:      "attach",
		Usage:     "Open a chat's terminal",
		UsageText: "hive chat attach <[server:]id>",
		Description: `Starts the chat when no terminal runs it, as chat start does, and attaches
this terminal to it.

For a chat on a server, the terminal runs over ssh. Inside tmux it opens in a
new window, so you keep the current one.`,
		Flags:  []cli.Flag{serverFlag(&cmd.server)},
		Before: targetServer(cmd.app, &cmd.server),
		Action: cmd.runAttach,
	}
}

func (cmd *InboxChatCmd) runAttach(ctx context.Context, c *cli.Command) error {
	id := c.Args().First()
	if id == "" {
		return invalidf("chat ID required")
	}
	out, err := callEngineOn(ctx, cmd.app, chats.ChatStart.Name, cmd.server, map[string]any{"id": id}, c.Root().ErrWriter)
	if err != nil {
		return err
	}
	chat, ok := out.(chatapi.Chat)
	if !ok {
		return fmt.Errorf("chat start answered %T", out)
	}
	if chat.Notice != "" {
		_, _ = fmt.Fprintln(c.Root().ErrWriter, chat.Notice)
	}
	if chat.Server == "" {
		streams := multiplexer.AttachStreams{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
		return cmd.app.Sessions().AttachOrSwitch(ctx, multiplexer.Target{Session: chat.Slug}, streams)
	}
	srv, ok := cmd.app.Servers.Server(chat.Server)
	if !ok {
		return fmt.Errorf("no server named %q under servers: in config.yaml", chat.Server)
	}
	host := srv.Config().Host()
	if os.Getenv("TMUX") != "" {
		return serverattach.OpenWindow(ctx, host, chat.Slug, chat.Server+"/"+chat.Name)
	}
	return serverattach.Run(ctx, host, chat.Slug)
}
