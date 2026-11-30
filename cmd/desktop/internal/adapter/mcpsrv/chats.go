package mcpsrv

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog"

	"github.com/colonyops/hive/cmd/desktop/internal/app"
	"github.com/colonyops/hive/pkg/logutils"
)

// ChatsPathPrefix must agree with the chats toolset's MCPPath and with
// mcpcatalog's hive-chats RuntimePath.
const ChatsPathPrefix = "/mcp/chats"

// chatsServerName is also the id a workspace names in its mcps: list.
const chatsServerName = "hive-chats"

// ChatsController serves the chat operations. Unlike the other two servers it
// requires a bearer token, because chat_create runs a workspace's command. A
// web page can send a request to the loopback port; only the user's own
// processes can read the token from the endpoint file.
type ChatsController struct {
	core  *app.App
	log   zerolog.Logger
	opts  Options
	token string
}

// MintChatsToken returns a fresh per-run token for the chats server.
func MintChatsToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("mint chats token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// NewChats panics on an empty token: a guarded server with no token would
// let every request through.
func NewChats(core *app.App, log zerolog.Logger, opts Options, token string) *ChatsController {
	if token == "" {
		panic("mcpsrv: the chats server needs a token")
	}
	return &ChatsController{core: core, log: logutils.Component(log, "mcp.chats"), opts: opts, token: token}
}

func (ctrl *ChatsController) Server() *mcp.Server {
	version := ctrl.opts.Version
	if version == "" {
		version = "dev"
	}
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    chatsServerName,
		Title:   "Hive Chats",
		Version: version,
		Description: "Start agent workspace chats with an opening prompt, list, stop, restart, delete and end them, and pin or unpin them in the Code sidebar. " +
			"Starting a chat runs the workspace's command with its permission settings.",
	}, nil)
	mountEngine(srv, ctrl.core, ctrl.log, ChatsPathPrefix, ctrl.toolError)
	return srv
}

// Handler is stateless and plain JSON like the other servers, with the SDK's
// DNS-rebinding protection left on in front of the token check.
func (ctrl *ChatsController) Handler() http.Handler {
	srv := ctrl.Server()
	inner := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	return guard(chatsServerName, ctrl.token, inner)
}

// guard refuses a request that does not present token as its bearer token.
func guard(serverName, token string, inner http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		presented, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(presented)), []byte(token)) != 1 {
			http.Error(w, "unauthenticated: "+serverName+" needs the bearer token from the desktop endpoint file; use hive mcp serve or hive dt", http.StatusUnauthorized)
			return
		}
		inner.ServeHTTP(w, r)
	})
}

func (ctrl *ChatsController) toolError(err error) error { return toolError(ctrl.log, err) }
