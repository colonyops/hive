package mcpsrv

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/colonyops/hive/internal/ops/flows"

	"github.com/colonyops/hive/internal/ops/actions"
	"github.com/colonyops/hive/internal/ops/diagnostics"
	"github.com/colonyops/hive/internal/ops/mcpops"
)

// register mounts every tool this adapter serves. The tool table is the
// catalog in internal/ops: each Spec carries the metadata, and each handler
// here is a thin call into *app.App (ADR mcp-replaces-the-agent-facing-http-api).
func (ctrl *Controller) register(srv *mcp.Server) {
	mcpops.Mount(srv, diagnostics.StatusGet, ctrl.GetStatus, ctrl.toolError)
	mcpops.Mount(srv, diagnostics.DiagnosticsGet, ctrl.ReadDiagnostics, ctrl.toolError)

	mcpops.Mount(srv, actions.AppletList, ctrl.ListApplets, ctrl.toolError)

	mcpops.Mount(srv, flows.ProfileList, ctrl.ListProfiles, ctrl.toolError)
	mcpops.Mount(srv, flows.ProfileCreate, ctrl.CreateProfile, ctrl.toolError)
	mcpops.Mount(srv, flows.ProfileDelete, ctrl.DeleteProfile, ctrl.toolError)
	mcpops.MountResult(srv, flows.ProfileImageGet, ctrl.GetProfileImage, ctrl.toolError)
	mcpops.Mount(srv, flows.ProfileImagePut, ctrl.SetProfileImage, ctrl.toolError)
	mcpops.Mount(srv, flows.ProfileImageDelete, ctrl.ClearProfileImage, ctrl.toolError)
	mcpops.Mount(srv, flows.FlowGet, ctrl.GetFlow, ctrl.toolError)
	mcpops.Mount(srv, flows.FlowPreview, ctrl.ExecuteFlow, ctrl.toolError)
	mcpops.MountResult(srv, flows.NodeImageGet, ctrl.GetNodeImage, ctrl.toolError)
	mcpops.Mount(srv, flows.NodeImagePut, ctrl.SetNodeImage, ctrl.toolError)
	mcpops.Mount(srv, flows.NodeImageDelete, ctrl.ClearNodeImage, ctrl.toolError)

	ctrl.registerEngine(srv, PathPrefix)
}
