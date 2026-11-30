// Package githubtest serves a fake GitHub API for tests that drive the github
// connector, in its own package and through the ingest producer.
package githubtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	ghsource "github.com/colonyops/hive/internal/hive/pipeline/sources/github"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/github/ghclient"
	"github.com/colonyops/hive/internal/platform/credentials"
)

// Credential is the account every fixture source fetches as.
const Credential = ghsource.Provider + "/octocat"

// SearchAPI serves one search item for every aliased search in a GraphQL
// request, and counts requests and aliases, so tests can prove fetches are
// cached and batched.
type SearchAPI struct {
	Calls   atomic.Int32
	Aliases atomic.Int32
}

func (a *SearchAPI) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/graphql", func(w http.ResponseWriter, r *http.Request) {
		a.Calls.Add(1)
		var request struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		aliases := strings.Count(request.Query, ": search(")
		a.Aliases.Store(int32(aliases))
		w.Header().Set("Content-Type", "application/json")
		item := map[string]any{
			"__typename": "PullRequest",
			"number":     7,
			"title":      "fix the thing",
			"state":      "OPEN",
			"url":        "https://github.com/o/r/pull/7",
			"isDraft":    false,
			"author":     map[string]any{"login": "octocat"},
			"repository": map[string]any{"nameWithOwner": "o/r"},
			"labels":     map[string]any{"nodes": []any{}},
			"updatedAt":  "2026-07-18T10:00:00Z",
			"createdAt":  "2026-07-17T00:00:00Z",
		}
		data := make(map[string]any, aliases)
		for i := range aliases {
			data[fmt.Sprintf("s%d", i)] = map[string]any{"nodes": []any{item}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	})
	mux.HandleFunc("/notifications", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})
	return mux
}

// NewFetchers builds the per-account fetcher registry against api, with
// Credential already connected.
func NewFetchers(t *testing.T, api *SearchAPI) *ghsource.Fetchers {
	t.Helper()
	server := httptest.NewServer(api.handler())
	t.Cleanup(server.Close)

	creds := credentials.NewMemoryStore()
	ref, err := credentials.ParseRef(Credential)
	require.NoError(t, err)
	require.NoError(t, creds.Set(ref, "tok"))

	client := ghclient.NewClient(ghclient.WithAPIBase(server.URL))
	return ghsource.NewFetchers(client, creds, zerolog.Nop())
}
