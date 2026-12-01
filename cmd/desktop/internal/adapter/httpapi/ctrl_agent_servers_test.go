package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chatsvc "github.com/colonyops/hive/internal/hive/chats"
)

// The routing to a server is tested in app (chat_routes_test.go) and end to
// end in the remote e2e lane. These pin the wire.

func TestAgentViewsNameTheirServer(t *testing.T) {
	t.Parallel()
	remote, err := json.Marshal(toAgentSessionView(chatsvc.SessionView{Server: "box", ID: "box:c1"}))
	require.NoError(t, err)
	assert.Contains(t, string(remote), `"server":"box"`)

	local, err := json.Marshal(toAgentWorkspaceView(chatsvc.WorkspaceView{Dir: "demo"}))
	require.NoError(t, err)
	assert.NotContains(t, string(local), `"server"`, "this machine's rows carry no server")

	schedule, err := json.Marshal(toAgentScheduleView(chatsvc.ScheduleView{Server: "box", Workspace: "box:demo"}))
	require.NoError(t, err)
	assert.Contains(t, string(schedule), `"server":"box"`)
}

func TestAgentServersListsAsAnEmptyArrayWithNoServers(t *testing.T) {
	t.Parallel()
	h := newAgentHarness(t)

	resp := h.post(t, AgentWorkspacesPathPrefix+"servers", testToken, struct{}{})
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var body agentServerChatsResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.NotNil(t, body.Servers, "servers must be [] on the wire, never null")
	assert.Empty(t, body.Servers)
}

func TestAgentHostRoutesTakeAServer(t *testing.T) {
	t.Parallel()
	h := newAgentHarness(t)

	resp := h.post(t, AgentWorkspacesPathPrefix+"workspaces/presets", testToken, agentHostRequest{})
	var local agentHostPresetsResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&local))
	_ = resp.Body.Close()
	assert.NotEmpty(t, local.Presets, "this machine's presets")

	resp = h.post(t, AgentWorkspacesPathPrefix+"workspaces/presets", testToken, agentHostRequest{Server: "nowhere"})
	var unknown agentHostPresetsResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&unknown))
	_ = resp.Body.Close()
	assert.Empty(t, unknown.Presets)
	assert.Contains(t, unknown.RootProblem, `server "nowhere"`)

	resp = h.post(t, AgentWorkspacesPathPrefix+"mcps/import", testToken, agentMCPImportRequest{Server: "nowhere", JSON: `{"x": {"command": "true"}}`})
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode, "an import names its server")

	resp = h.post(t, AgentWorkspacesPathPrefix+"workspaces/open", testToken, agentWorkspaceDirRequest{Dir: "nowhere:demo"})
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode, "a qualified dir reaches the server it names")
}
