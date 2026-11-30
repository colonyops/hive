package chats

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHiveFirstPrefixesOnlyAPOSIXShell(t *testing.T) {
	t.Parallel()
	const line = "claude --resume x"
	assert.Equal(t, `export PATH='/opt/hive bin':"$PATH"; `+line, hiveFirst("/bin/zsh", "/opt/hive bin/hive", line))
	assert.Equal(t, `export PATH='/opt/hive':"$PATH"; `+line, hiveFirst("", "/opt/hive/hive", line))
	assert.Equal(t, line, hiveFirst("/opt/homebrew/bin/fish", "/opt/hive/hive", line), "fish does not take the export")
	assert.Equal(t, line, hiveFirst("/bin/zsh", "", line), "no hive, no prefix")
	assert.Empty(t, hiveFirst("/bin/zsh", "/opt/hive/hive", ""), "an empty line stays the login shell")
}
