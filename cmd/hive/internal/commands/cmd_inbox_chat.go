package commands

import (
	"github.com/urfave/cli/v3"
)

// InboxChatCmd adds the hive inbox and hive chat groups. Their commands are
// the catalog's inbox and chat operations, which EngineCmd merges in.
type InboxChatCmd struct{}

func NewInboxChatCmd() *InboxChatCmd { return &InboxChatCmd{} }

func (cmd *InboxChatCmd) Register(app *cli.Command) *cli.Command {
	app.Commands = append(app.Commands,
		&cli.Command{
			Name:  "inbox",
			Usage: "Read and triage the Hive Desktop inbox",
			Description: `The inbox operations of the catalog: feeds, items, their events and
sessions, source refresh, the action catalog and action runs. They run where
the inbox pipeline runs, which is Hive Desktop, so the desktop must be open.`,
		},
		&cli.Command{
			Name:  "chat",
			Usage: "Start and manage agent workspace chats",
			Description: `The chat, agent workspace and schedule operations of the catalog. They run
where the chats run, which is Hive Desktop, so the desktop must be open.

A scheduled chat runs "hive chat end" when its task is done. It reads the
chat's end token from HIVE_AGENT_SESSION_TOKEN.`,
		},
	)
	return app
}
