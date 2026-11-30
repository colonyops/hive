package applets

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/chats/prompts"
)

func TestAppletsPromptSchemaParses(t *testing.T) {
	svc, err := prompts.New(prompts.Env{AppletsDir: "/home/u/.config/hive/desktop/applets"})
	require.NoError(t, err)
	prompt, err := svc.Render("applets", prompts.Input{})
	require.NoError(t, err)

	_, after, found := strings.Cut(prompt.Text, "```yaml\n")
	require.True(t, found, "no ```yaml block in the applets prompt")
	schema, _, found := strings.Cut(after, "```")
	require.True(t, found, "unterminated ```yaml block in the applets prompt")

	_, err = Parse("containers", []byte(schema), "")
	require.NoError(t, err)
}
