package httpapi

import (
	"net/http"

	"github.com/hay-kot/httpkit/server"

	"github.com/colonyops/hive/internal/hive/pipeline/sources/webhook"
)

type statusResponse struct {
	Webhook webhookStatus `json:"webhook"`
	API     apiStatus     `json:"api"`
}

type webhookStatus struct {
	Running    bool   `json:"running"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	PathPrefix string `json:"pathPrefix"`
}

type apiStatus struct {
	Running    bool   `json:"running"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	PathPrefix string `json:"pathPrefix"`
}

func (ctrl *Controller) Status(w http.ResponseWriter, r *http.Request) error {
	webhookRunning, webhookPort := ctrl.core.Webhooks.Endpoint(r.Context())
	apiRunning, apiPort := ctrl.core.API.Endpoint(r.Context())
	return server.JSON(w, http.StatusOK, statusResponse{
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
	})
}
