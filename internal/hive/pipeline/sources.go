package pipeline

import (
	"github.com/colonyops/hive/internal/hive/pipeline/sources/connector"
	execsource "github.com/colonyops/hive/internal/hive/pipeline/sources/exec"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/gitea"
	ghsource "github.com/colonyops/hive/internal/hive/pipeline/sources/github"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/grafana"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/posthog"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/rss"
	"github.com/colonyops/hive/internal/hive/pipeline/sources/webhook"
)

// Fetchers are the connectors' fetch layers. The host builds them, because
// its connect flows and settings write through the same ones.
type Fetchers struct {
	// GitHub is nil in mock modes, which leaves the GitHub connector out.
	GitHub  *ghsource.Fetchers
	Grafana *grafana.Fetchers
	PostHog *posthog.Fetchers
	Gitea   *gitea.Fetchers
	RSS     *rss.Fetchers
}

// sourceFactories is the instance half of the connector registry. It is a
// function of its dependencies rather than a method so the bijection test can
// hold it against the descriptors without standing up a Runner.
//
// TestFactoriesCoverEveryDescriptor fails if a registered connector has no
// factory: a connector declared and not wired is a source node the editor
// offers and nothing ever polls.
func sourceFactories(f Fetchers, env execsource.Environment) map[string]connector.Factory {
	factories := map[string]connector.Factory{
		webhook.Descriptor.Type:    webhook.NewFactory(),
		execsource.Descriptor.Type: execsource.NewFactory(env),
	}
	// Mock modes have no GitHub fetchers, so resolving a GitHub node logs and
	// skips rather than dereferencing nil.
	if f.GitHub != nil {
		factories[ghsource.Descriptor.Type] = ghsource.NewFactory(f.GitHub)
	}
	// Always wired in a real build; the nil guards are only for the bijection test.
	if f.Grafana != nil {
		factories[grafana.MetricsDescriptor.Type] = grafana.NewMetricsFactory(f.Grafana)
		factories[grafana.AlertsDescriptor.Type] = grafana.NewAlertsFactory(f.Grafana)
		factories[grafana.IRMAlertsDescriptor.Type] = grafana.NewIRMAlertsFactory(f.Grafana)
	}
	if f.PostHog != nil {
		factories[posthog.ErrorsDescriptor.Type] = posthog.NewErrorsFactory(f.PostHog)
		factories[posthog.AlertsDescriptor.Type] = posthog.NewAlertsFactory(f.PostHog)
	}
	if f.Gitea != nil {
		factories[gitea.Descriptor.Type] = gitea.NewFactory(f.Gitea)
	}
	if f.RSS != nil {
		factories[rss.Descriptor.Type] = rss.NewFactory(f.RSS)
	}
	return factories
}
