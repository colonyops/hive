package pipeline

import (
	"context"
	"path/filepath"
	"time"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/hive/pipeline/activity"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
	"github.com/colonyops/hive/internal/hive/pipeline/settings"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/gitea"
	ghsource "github.com/colonyops/hive/internal/hive/pipeline/sources/github"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/github/ghclient"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/grafana"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/posthog"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/rss"
	"github.com/colonyops/hive/internal/platform/credentials"
)

// NewCredentialStore picks the credential backing. Mock modes never touch the
// OS keychain: reading one can prompt, and the e2e harness has no way to
// answer. keyringService isolates development credentials from the installed
// app (credentials.EnvKeyringService).
func NewCredentialStore(mock, indexPath, keyringService string) credentials.Store {
	if mock != "" {
		return credentials.NewMemoryStore()
	}
	return credentials.NewKeychainStoreWithService(indexPath, keyringService)
}

type ConnectorsOptions struct {
	Creds    credentials.Store
	StateDir string
	// Mock is the mock mode, or "" for a real run.
	Mock string
	// GitHubAPIBase is the development override of the GitHub API base; ""
	// in shipped builds (ADR devserver-github-proxy).
	GitHubAPIBase string
	// PollInterval bounds how long a GitHub search result stays cached.
	PollInterval time.Duration
	Recorder     activity.Recorder
	// Bus hears ConnectionUpdated after a provider's caches are dropped.
	Bus *events.Bus
	// Changed runs after a provider's credentials change, for a host that
	// must tell another process. ctx is NewConnectors' ctx. Nil does nothing.
	Changed func(ctx context.Context, provider string)
	Logger  zerolog.Logger
}

// Connectors are the connectors' fetch layers and the connect flows that
// write the credentials they read. The pipeline owner and the desktop's
// Settings panes share one set, so a connect drops the caches the producer
// fetches through.
type Connectors struct {
	Creds credentials.Store
	// GitHubClient is the one client template behind both the fetch layer
	// and the connect flow, so a development instance pointed at the
	// devserver never splits its traffic between the proxy and GitHub.
	GitHubClient *ghclient.Client
	// GitHub is nil in mock modes, which leaves the GitHub connector out.
	GitHub           *ghsource.Fetchers
	GitHubConnection ghsource.Connection
	Grafana          *grafana.Fetchers
	GrafanaAuth      *grafana.Authenticator
	PostHog          *posthog.Fetchers
	PostHogAuth      *posthog.Authenticator
	Gitea            *gitea.Fetchers
	GiteaAuth        *gitea.Authenticator
	GiteaInstances   *gitea.InstanceStore
	RSS              *rss.Fetchers
}

// NewConnectors builds every connector. ctx bounds the ConnectionUpdated
// publishes, which have no caller context of their own.
func NewConnectors(ctx context.Context, o ConnectorsOptions) *Connectors {
	c := &Connectors{Creds: o.Creds}
	opts := []ghclient.Option{ghclient.WithLogger(o.Logger)}
	if o.GitHubAPIBase != "" {
		opts = append(opts, ghclient.WithAPIBase(o.GitHubAPIBase))
	}
	c.GitHubClient = ghclient.NewClient(opts...)
	if o.Mock == "" {
		c.GitHub = ghsource.NewFetchers(c.GitHubClient, o.Creds, o.Logger)
		c.GitHub.SetSearchTTL(o.PollInterval)
		c.GitHub.SetRecorder(o.Recorder)
	}
	announce := func(provider string) {
		if o.Bus != nil {
			o.Bus.Publish(ctx, events.ConnectionUpdated{Provider: provider})
		}
		if o.Changed != nil {
			o.Changed(ctx, provider)
		}
	}

	c.GitHubConnection = gitHubConnection(o.Mock, c.GitHubClient, o.Creds, func() {
		// Every transition drops this provider's caches before anything is
		// notified: a different account must never be served items fetched
		// with the previous token.
		if c.GitHub != nil {
			c.GitHub.InvalidateAll()
		}
		announce(ghsource.Provider)
	})

	// Grafana, PostHog and Gitea bind a host to the account at connect time,
	// so their registries and binding stores are always wired. A connect drops
	// every cooldown, so a new account is not held back by its predecessor's
	// rate limit.
	stacks := grafana.NewStackStore(filepath.Join(o.StateDir, "grafana-stacks.json"))
	c.Grafana = grafana.NewFetchers(stacks, o.Creds, o.Logger)
	c.GrafanaAuth = grafana.NewAuthenticator(o.Creds, stacks, o.Logger, func(credentials.Ref) {
		c.Grafana.InvalidateAll()
		announce(grafana.Provider)
	})

	projects := posthog.NewProjectStore(filepath.Join(o.StateDir, "posthog-projects.json"))
	c.PostHog = posthog.NewFetchers(projects, o.Creds, o.Logger)
	c.PostHogAuth = posthog.NewAuthenticator(o.Creds, projects, o.Logger, func(credentials.Ref) {
		c.PostHog.InvalidateAll()
		announce(posthog.Provider)
	})

	c.GiteaInstances = gitea.NewInstanceStore(filepath.Join(o.StateDir, "gitea-instances.json"))
	c.Gitea = gitea.NewFetchers(c.GiteaInstances, o.Creds, o.Logger)
	c.GiteaAuth = gitea.NewAuthenticator(o.Creds, c.GiteaInstances, o.Logger, func(credentials.Ref) {
		c.Gitea.InvalidateAll()
		announce(gitea.Provider)
	})

	// Feeds need no account, so there is no connection callback.
	c.RSS = rss.NewFetchers(o.Logger)
	return c
}

// Fetchers are the fetch layers the Runner's source factories read.
func (c *Connectors) Fetchers() Fetchers {
	return Fetchers{GitHub: c.GitHub, Grafana: c.Grafana, PostHog: c.PostHog, Gitea: c.Gitea, RSS: c.RSS}
}

// InvalidateAll drops every connector's caches and cooldowns, for a
// credential that changed in another process: a keychain write raises no
// file event.
func (c *Connectors) InvalidateAll() {
	if c.GitHub != nil {
		c.GitHub.InvalidateAll()
	}
	c.Grafana.InvalidateAll()
	c.PostHog.InvalidateAll()
	c.Gitea.InvalidateAll()
	c.RSS.InvalidateAll()
}

func gitHubConnection(mock string, client *ghclient.Client, creds credentials.Store, onChange func()) ghsource.Connection {
	switch mock {
	case "feed", "pipeline", "action-smoke":
		return ghsource.NewMockConnection(true, creds, onChange)
	case settings.MockOnboarding:
		return ghsource.NewMockConnection(false, creds, onChange)
	default:
		return ghsource.NewLiveConnection(client, creds, onChange)
	}
}
