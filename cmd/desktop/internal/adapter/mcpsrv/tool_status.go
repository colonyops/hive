package mcpsrv

import (
	"context"

	"github.com/colonyops/hive/internal/hive/pipeline/sources/webhook"
	"github.com/colonyops/hive/internal/ops"
)

type webhookStatus struct {
	Running    bool   `json:"running"    jsonschema:"Whether the loopback webhook listener is accepting deliveries."`
	Host       string `json:"host"       jsonschema:"Host the listener is bound to."`
	Port       int    `json:"port"       jsonschema:"Port the listener is bound to; 0 when it is not running."`
	PathPrefix string `json:"pathPrefix" jsonschema:"Path prefix webhook deliveries are posted under."`
}

type pipelineStatus struct {
	Owner    bool `json:"owner"    jsonschema:"Whether this process polls sources, runs flows and dispatches actions. False means another process on the same data directory owns them and ingest is paused here."`
	OwnerPID int  `json:"ownerPid" jsonschema:"Process id of the pipeline owner; 0 when it is unknown."`
}

type apiStatus struct {
	Running    bool   `json:"running"    jsonschema:"Whether the loopback API server that carries MCP, the HTTP API and the terminal streams is serving."`
	Host       string `json:"host"       jsonschema:"Host the API server is bound to."`
	Port       int    `json:"port"       jsonschema:"Port the API server is bound to, or the configured port when it is not running."`
	PathPrefix string `json:"pathPrefix" jsonschema:"Path the desktop MCP server answers at on this server."`
}

type statusResult struct {
	Version  string         `json:"version"  jsonschema:"The running build's version."`
	Webhook  webhookStatus  `json:"webhook"`
	API      apiStatus      `json:"api"`
	Pipeline pipelineStatus `json:"pipeline"`
}

func (ctrl *Controller) GetStatus(ctx context.Context, _ ops.NoInput) (statusResult, error) {
	webhookRunning, webhookPort := ctrl.core.Webhooks.Endpoint(ctx)
	apiRunning, apiPort := ctrl.core.API.Endpoint(ctx)
	return statusResult{
		Version: ctrl.opts.Version,
		Webhook: webhookStatus{
			Running:    webhookRunning,
			Host:       ctrl.core.Webhooks.Host(),
			Port:       webhookPort,
			PathPrefix: webhook.PathPrefix,
		},
		API: apiStatus{
			Running:    apiRunning,
			Host:       ctrl.core.API.Host(),
			Port:       apiPort,
			PathPrefix: PathPrefix,
		},
		Pipeline: pipelineStatus{
			Owner:    ctrl.core.OwnsPipeline(),
			OwnerPID: ctrl.core.PipelineOwnerPID(),
		},
	}, nil
}
