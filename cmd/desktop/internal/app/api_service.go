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

// UnavailableReason is user-facing prose for why the server is not serving:
// a bind failure names the port setting, anything else the enable toggle.
func (s *APIService) UnavailableReason() string {
	if s.server != nil {
		if err := s.server.StartError(); err != nil {
			return "The local API server could not start (" + err.Error() + "). Check http.api_port in settings.yaml."
		}
	}
	return "The local API server is not running. Check http.enabled in settings.yaml."
}
