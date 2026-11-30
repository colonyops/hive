//go:build remote

package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/catalog"
)

// Chat is the JSON a chat operation answers with.
type Chat struct {
	ID        string `json:"id"`
	Workspace string `json:"workspace"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	Running   bool   `json:"running"`
	Server    string `json:"server"`
}

type mcpJSON struct {
	MCPServers map[string]struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	} `json:"mcpServers"`
}

// createChat creates a workspace on s from the claude-ask preset (the
// fixture's claude is fake-claude) and starts a chat in it, from the client.
// Cleanup deletes both.
func createChat(t *testing.T, c *Client, s Server, dir string) Chat {
	t.Helper()
	c.Hive("chat", "workspace", "create", "--server", s.Name, "--name", dir, "--preset", "claude-ask", dir).Ok(t)
	manifest := `"$(find "$HOME/.config/hive" -path '*/` + dir + `/agent-workspace.yaml' | head -1)"`
	t.Cleanup(func() { s.Shell(t, `rm -rf "$(dirname `+manifest+`)"`) })
	// A preset writes no mcps. Grant every hive entry, as a user editing the
	// manifest over ssh would.
	s.Shell(t, `printf 'mcps:\n  - hive-desktop\n  - hive-drive\n  - hive-chats\n  - hive-sessions\n' >> `+manifest).Ok(t)
	// The daemon reads the edit on its workspace watch, so a chat created
	// before that has no entries. Try until one has them.
	var chat Chat
	require.Eventually(t, func() bool {
		chat = DecodeJSON[Chat](t, c.Hive("chat", "create", "--server", s.Name, "--workspace", dir, "--name", "remote chat").Ok(t))
		if _, ok := workspaceMCP(t, s, dir).MCPServers["hive-desktop"]; ok {
			return true
		}
		c.Hive("chat", "delete", s.Name+":"+chat.ID).Ok(t)
		return false
	}, 20*time.Second, 500*time.Millisecond, "the workspace never picked up its mcps")
	t.Cleanup(func() { c.Hive("chat", "delete", s.Name+":"+chat.ID) })
	require.Equal(t, s.Name, chat.Server)
	require.True(t, chat.Running)
	return chat
}

func workspaceMCP(t *testing.T, s Server, dir string) mcpJSON {
	t.Helper()
	r := s.Shell(t, `cat "$(find "$HOME/.config/hive" -path '*/`+dir+`/.mcp.json' | head -1)"`).Ok(t)
	var cfg mcpJSON
	require.NoError(t, json.Unmarshal([]byte(r.Stdout), &cfg), r.Stdout)
	return cfg
}

func TestChats_StartListAndEndAChatOnAServer(t *testing.T) {
	c := NewClient(t)
	chat := createChat(t, c, serverA, "p8-lifecycle")

	listed := DecodeJSON[struct {
		Chats []Chat `json:"chats"`
	}](t, c.Hive("chat", "list", "--server", serverA.Name).Ok(t))
	var found *Chat
	for i := range listed.Chats {
		if listed.Chats[i].ID == chat.ID {
			found = &listed.Chats[i]
		}
	}
	require.NotNil(t, found, "chat list on server-a shows the chat")
	assert.Equal(t, serverA.Name, found.Server)

	started := DecodeJSON[Chat](t, c.Hive("chat", "start", serverA.Name+":"+chat.ID).Ok(t))
	assert.Equal(t, chat.Slug, started.Slug, "a <server>:<id> reaches the same chat")

	m := serverTerminals(t, serverA)
	windows, err := m.Attach(t.Context(), chat.Slug, 100, 30)
	require.NoError(t, err)
	require.NotEmpty(t, windows)

	// The chat's own environment ends it, as an agent's `hive chat end` does.
	// The pane's shell runs the launch line, so the agent is its child and
	// has the PATH the line exported.
	environ := `pane=$(tmux list-panes -s -t ` + shellQuote(chat.Slug) + ` -F '#{pane_pid}' | head -1); ` +
		`tr '\0' '\n' < /proc/$(pgrep -P "$pane" | head -1)/environ`
	env := serverA.Shell(t, environ).Ok(t).Stdout
	token := envValue(env, "HIVE_AGENT_SESSION_TOKEN")
	require.NotEmpty(t, token)
	assert.True(t, strings.HasPrefix(envValue(env, "PATH"), "/usr/local/bin:"), "the daemon's hive comes first on the chat's PATH: %s", envValue(env, "PATH"))
	serverA.Shell(t, "HIVE_AGENT_SESSION_TOKEN="+shellQuote(token)+" hive chat end").Ok(t)
	require.Eventually(t, func() bool {
		out := c.Hive("chat", "list", "--server", serverA.Name)
		return out.Err == nil && !strings.Contains(out.Stdout, chat.ID)
	}, 90*time.Second, time.Second, "the ended chat is deleted")
}

func envValue(environ, name string) string {
	for line := range strings.SplitSeq(environ, "\n") {
		if value, ok := strings.CutPrefix(line, name+"="); ok {
			return value
		}
	}
	return ""
}

// A server chat files Drive documents through the daemon that runs it. No
// desktop runs on a server, and none is needed.
func TestChats_AServerChatWritesDriveDocuments(t *testing.T) {
	c := NewClient(t)
	chat := createChat(t, c, serverA, "p8-drive")

	serverA.Hive(t, "drive", "put", "--caller", chat.ID, "p8-note.md", "--body", "from a server chat").Ok(t)
	got := serverA.Hive(t, "drive", "get", "--caller", chat.ID, "p8-note.md").Ok(t)
	assert.Contains(t, got.Stdout, "from a server chat")
}

// A server chat gets the engine operations only, and none of them reaches a
// desktop: its .mcp.json names the server's own hive mcp serve with
// --engine-only, which lists no desktop tool and refuses one by name.
func TestChats_AServerChatCannotCallADesktopTool(t *testing.T) {
	c := NewClient(t)
	createChat(t, c, serverA, "p8-scope")

	cfg := workspaceMCP(t, serverA, "p8-scope")
	hive, ok := cfg.MCPServers["hive-desktop"]
	require.True(t, ok, "the workspace grants hive-desktop: %+v", cfg)
	assert.Equal(t, "/usr/local/bin/hive", hive.Command, "the server's own hive")
	assert.Equal(t, "--engine-only", hive.Args[len(hive.Args)-1])

	engineTools, desktopTools := map[string]bool{}, map[string]bool{}
	for _, op := range catalog.All() {
		info := op.Info()
		if info.Owner == ops.OwnerEngine {
			engineTools[info.ToolName] = true
		} else {
			desktopTools[info.ToolName] = true
		}
	}

	for name, entry := range cfg.MCPServers {
		if !strings.HasPrefix(name, "hive-") {
			continue
		}
		session := serveOverSSH(t, serverA, entry.Args)
		listed, err := session.ListTools(t.Context(), nil)
		require.NoError(t, err, name)
		for _, tool := range listed.Tools {
			assert.True(t, engineTools[tool.Name], "%s lists %s, which is not an engine tool", name, tool.Name)
		}
		for tool := range desktopTools {
			res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: map[string]any{}})
			if err == nil {
				assert.True(t, res.IsError, "%s answered %s", name, tool)
			}
		}
	}
}

// serveOverSSH runs the server's hive mcp serve with args, as the chat's
// agent does, and connects to it over the ssh session's stdio.
func serveOverSSH(t *testing.T, s Server, args []string) *mcp.ClientSession {
	t.Helper()
	remote := []string{"hive"}
	for _, arg := range args {
		remote = append(remote, shellQuote(arg))
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "ssh", "-F", sshConfig, "-T", "-o", "BatchMode=yes", s.Name, "--", strings.Join(remote, " "))
	session, err := mcp.NewClient(&mcp.Implementation{Name: "remote-test", Version: "test"}, nil).
		Connect(t.Context(), &mcp.CommandTransport{Command: cmd}, nil)
	require.NoError(t, err, fmt.Sprintf("hive %s", strings.Join(args, " ")))
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestChats_AnOfflineServerDoesNotFailAnother(t *testing.T) {
	c := NewClient(t)
	createChat(t, c, serverA, "p8-offline")
	serverB.Stop(t)

	c.Hive("chat", "list", "--server", serverA.Name).Ok(t)
	r := c.Hive("chat", "list", "--server", serverB.Name).Fails(t)
	assert.Contains(t, ErrorMessage(t, r), serverB.Name)
}
