package chats

import (
	"path/filepath"

	"github.com/colonyops/hive/pkg/tmpl"
)

// hiveFirst puts the directory of hive first in the PATH the chat's command
// runs with. It is part of the command line, not the session's environment,
// because the login shell the line runs in rebuilds PATH from the user's
// profile (and path_helper on macOS) before the command starts.
// (ADR a-scheduled-chat-ends-itself-with-hive-chat-end)
func hiveFirst(hive, line string) string {
	if hive == "" || line == "" {
		return line
	}
	return "export PATH=" + tmpl.ShellQuote(filepath.Dir(hive)) + `:"$PATH"; ` + line
}
