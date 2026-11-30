// Package loopback serves the desktop's own HTTP surfaces on a loopback port:
// the agent API, the MCP servers, the terminal streams, pprof and metrics.
// Webhook deliveries have a listener of their own (ADR
// the-desktop-api-has-its-own-loopback-listener).
package loopback

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// Server is one loopback HTTP server. Handlers mount before Start.
type Server struct {
	host   string
	port   int
	logger zerolog.Logger

	mux      *http.ServeMux
	server   *http.Server
	listener net.Listener
	startErr error

	stopOnce sync.Once
}

// New expects host to have passed loopback-only validation.
func New(host string, port int, logger zerolog.Logger) *Server {
	return &Server{host: host, port: port, logger: logger, mux: http.NewServeMux()}
}

// Mount serves h at prefix. A mount after Start is dropped with a warning,
// because the server's handler is fixed when it starts.
func (s *Server) Mount(prefix string, h http.Handler) {
	if s.server != nil {
		s.logger.Warn().Str("prefix", prefix).Msg("loopback mount after Start; handler will not be served")
		return
	}
	s.mux.Handle(prefix, h)
}

// Handler returns the mounted routes, for tests that drive them without a port.
func (s *Server) Handler() http.Handler { return s.mux }

// Start binds and serves in a goroutine. A bind failure is returned and kept
// for StartError; the caller logs it and continues, because a busy port must
// not take the app down.
func (s *Server) Start(ctx context.Context) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", net.JoinHostPort(s.host, strconv.Itoa(s.port)))
	if err != nil {
		s.startErr = fmt.Errorf("loopback API server: %w", err)
		return s.startErr
	}
	s.listener = ln
	s.server = &http.Server{Handler: s.mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := s.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logger.Error().Err(err).Msg("loopback API server stopped unexpectedly")
		}
	}()
	s.logger.Info().Str("host", s.Host()).Int("port", s.Port()).Msg("loopback API server started")
	return nil
}

// Stop shuts the server down gracefully until ctx ends. It is a no-op when
// Start never bound, and on a second call.
func (s *Server) Stop(ctx context.Context) error {
	var err error
	s.stopOnce.Do(func() {
		if s.server == nil {
			return
		}
		err = s.server.Shutdown(ctx)
	})
	return err
}

// Running reports whether Start bound the port.
func (s *Server) Running() bool { return s.listener != nil }

// StartError returns why Start failed to bind, or nil.
func (s *Server) StartError() error { return s.startErr }

// Port returns the bound port once running, else the configured one.
func (s *Server) Port() int {
	if s.listener != nil {
		if addr, ok := s.listener.Addr().(*net.TCPAddr); ok {
			return addr.Port
		}
	}
	return s.port
}

// Host returns the bound address once running, else the configured host.
func (s *Server) Host() string {
	if s.listener != nil {
		if addr, ok := s.listener.Addr().(*net.TCPAddr); ok {
			return addr.IP.String()
		}
	}
	return s.host
}
