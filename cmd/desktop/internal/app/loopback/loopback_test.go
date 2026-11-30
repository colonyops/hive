package loopback_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/cmd/desktop/internal/app/loopback"
)

func teapot(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }

func TestServerServesItsMounts(t *testing.T) {
	srv := loopback.New("127.0.0.1", 0, zerolog.Nop())
	srv.Mount("/api/", http.HandlerFunc(teapot))
	srv.Mount("/mcp", http.HandlerFunc(teapot))
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(func() { _ = srv.Stop(t.Context()) })

	require.True(t, srv.Running())
	require.NotZero(t, srv.Port())
	for _, path := range []string{"/api/x", "/mcp"} {
		resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(srv.Port()) + path)
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, http.StatusTeapot, resp.StatusCode, path)
	}
}

func TestServerDoesNotServeWebhooks(t *testing.T) {
	srv := loopback.New("127.0.0.1", 0, zerolog.Nop())
	srv.Mount("/api/", http.HandlerFunc(teapot))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/hooks/ci", nil))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestMountAfterStartIsDropped(t *testing.T) {
	srv := loopback.New("127.0.0.1", 0, zerolog.Nop())
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(func() { _ = srv.Stop(t.Context()) })
	srv.Mount("/late/", http.HandlerFunc(teapot))

	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/late/x", nil))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestBindFailureIsKept(t *testing.T) {
	first := loopback.New("127.0.0.1", 0, zerolog.Nop())
	require.NoError(t, first.Start(t.Context()))
	t.Cleanup(func() { _ = first.Stop(t.Context()) })

	second := loopback.New("127.0.0.1", first.Port(), zerolog.Nop())
	require.Error(t, second.Start(t.Context()))
	assert.False(t, second.Running())
	require.Error(t, second.StartError())
	require.NoError(t, second.Stop(t.Context()), "Stop without a bind is a no-op")
}
