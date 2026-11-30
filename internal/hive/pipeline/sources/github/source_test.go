package github_test

import (
	"encoding/json"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/hive/pipeline/sources/connector"
	ghsource "github.com/colonyops/hive/internal/hive/pipeline/sources/github"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/github/feed"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/github/ghclient"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/github/githubtest"
	"github.com/colonyops/hive/internal/hive/pipeline/store/models"
	"github.com/colonyops/hive/internal/platform/credentials"
)

// newSource constructs the connector the way the resolver does — through its
// own factory — so these tests exercise the seam the producer uses rather
// than an internal struct.
func newSource(t *testing.T, fetchers *ghsource.Fetchers, kind, query string) connector.PullSource {
	t.Helper()
	instance, err := ghsource.NewFactory(fetchers).New(
		connector.Node{FlowID: "triage", NodeID: "in-prs"},
		&ghsource.Config{Credential: githubtest.Credential, Kind: kind, Query: query},
	)
	require.NoError(t, err)
	return instance.Pull
}

// newUnconnectedFetchers has no credential stored, so every fetch fails with
// ErrNotAuthenticated before reaching the network.
func newUnconnectedFetchers() *ghsource.Fetchers {
	return ghsource.NewFetchers(ghclient.NewClient(), credentials.NewMemoryStore(), zerolog.Nop())
}

func TestGithubSource_Produce_EmitsWireItems(t *testing.T) {
	t.Parallel()

	api := &githubtest.SearchAPI{}
	fetchers := githubtest.NewFetchers(t, api)

	src := newSource(t, fetchers, "search", "is:open is:pr author:@me")

	var emitted []models.Msg
	err := src.Produce(t.Context(), func(msg models.Msg) error {
		emitted = append(emitted, msg)
		return nil
	})
	require.NoError(t, err)
	require.Len(t, emitted, 1)

	msg := emitted[0]
	assert.Equal(t, "source:triage/in-prs", msg.Topic)
	assert.Equal(t, "o/r#7", msg.Key)

	var item feed.Item
	require.NoError(t, json.Unmarshal(msg.Payload, &item))
	assert.Equal(t, "o/r#7", item.ID)
	assert.Equal(t, "fix the thing", item.Title)
}

// TestGithubSource_Produce_ReusesCoalescedFetch is the point of the seam:
// githubSource must not implement its own fetching. It should route through
// LiveProvider.SourceItems (cache + singleflight + conditional requests),
// so repeated Produce calls within the cache TTL cost no extra API request.
func TestGithubSource_Produce_ReusesCoalescedFetch(t *testing.T) {
	t.Parallel()

	api := &githubtest.SearchAPI{}
	fetchers := githubtest.NewFetchers(t, api)
	src := newSource(t, fetchers, "search", "is:open is:pr author:@me")

	for range 3 {
		err := src.Produce(t.Context(), func(models.Msg) error { return nil })
		require.NoError(t, err)
	}

	assert.Equal(t, int32(1), api.Calls.Load(), "three Produce calls within the cache TTL should cost one API request")
}

func TestGithubSource_Produce_PropagatesFetchError(t *testing.T) {
	t.Parallel()

	// No connected account: LiveProvider.SourceItems fails with
	// ErrNotAuthenticated before ever hitting the network.
	src := newSource(t, newUnconnectedFetchers(), "search", "is:open")

	called := false
	err := src.Produce(t.Context(), func(models.Msg) error {
		called = true
		return nil
	})
	require.Error(t, err)
	assert.False(t, called, "no items should be emitted when the fetch fails")
}
