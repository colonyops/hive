package chats

import (
	"path/filepath"

	"github.com/colonyops/hive/pkg/tmpl"
)

const hiveDataDirEnv = "HIVE_DATA_DIR"

// posixShells take the export hiveFirst writes. fish, nushell and the csh
// family do not, so their chats keep the login PATH.
var posixShells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "mksh": true, "ash": true}

// hiveFirst puts the directory of hive first in the PATH the chat's command
// runs with. It is part of the command line, not the session's environment,
// because the login shell the line runs in rebuilds PATH from the user's
// profile (and path_helper on macOS) before the command starts
// (ADR a-scheduled-chat-ends-itself-with-hive-chat-end). shell is $SHELL,
// which the terminal runs the line in; empty falls back to a POSIX shell.
func hiveFirst(shell, hive, line string) string {
	if hive == "" || line == "" {
		return line
	}
	if shell != "" && !posixShells[filepath.Base(shell)] {
		return line
	}
	return "export PATH=" + tmpl.ShellQuote(filepath.Dir(hive)) + `:"$PATH"; ` + line
}
