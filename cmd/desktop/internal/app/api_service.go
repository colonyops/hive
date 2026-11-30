package app

import (
	"context"

	"github.com/colonyops/hive/cmd/desktop/internal/app/loopback"
)

// APIService reports the loopback server that carries the agent API, the MCP
// servers and the terminal streams. The server is nil when http.enabled is
// off, or in mock modes without an explicit api port claim; the configured
// port then still describes the endpoint a live run would serve.
type APIService struct {
	server *loopback.Server
	host   string
	port   int
}

// Endpoint reports the server's live state and the port it serves on.
func (s *APIService) Endpoint(context.Context) (running bool, port int) {
	if s.server != nil && s.server.Running() {
		return true, s.server.Port()
	}
	return false, s.port
}

// Host reports the bound host when running, else the startup host.
func (s *APIService) Host() string {
	if s.server != nil && s.server.Running() {
		return s.server.Host()
	}
	return s.host
}
