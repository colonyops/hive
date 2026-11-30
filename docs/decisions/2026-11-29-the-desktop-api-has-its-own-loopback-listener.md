# The desktop API has its own loopback listener

- **Status:** accepted
- **Date:** 2026-11-29

## Context

One loopback server carried webhook deliveries and every desktop surface: httpapi, the MCP servers, the terminal and PTY streams, pprof and metrics (ADR agent-http-api). The hive daemon is to own the webhook listener so the inbox ingests with the desktop closed (plan `2026-11-29-inbox-engine-daemon-and-remote-chats`, D5). The desktop surfaces cannot move into the daemon with it, so the two must stop sharing a port.

## Decision

1. **Two loopback servers.** The webhook listener keeps `http.port` (`HIVE_DESKTOP_HTTP_PORT`) and serves `/hooks/` only. A second server, `cmd/desktop/internal/app/loopback`, serves every other surface on `http.api_port` (`HIVE_DESKTOP_API_PORT`). Both use `http.host` and `http.enabled`. The two ports must differ.

2. **Adapters mount on the API server.** `App.MountAPI` mounts onto it, and `App.API.Endpoint` reports it. `App.MCPBaseURL`, `endpoint.json`, the agent workspace MCP configs and the webview's terminal transport all read that endpoint. Nothing reads the webhook endpoint except the webhook surfaces.

3. **Port `0` allocates once.** When `http.api_port` is `0` and no env var sets it, the app persists the port the OS chose, as it does for the webhook port, so HTTP MCP configs in agent workspaces stay valid across restarts.

4. **Mock modes start the API server only when `HIVE_DESKTOP_API_PORT` is set**, the same rule as the webhook listener and `HIVE_DESKTOP_HTTP_PORT`.

5. **`Close` stops the terminals, then the API server, then the webhook listener.** A terminal WebSocket hijacks its connection, and `http.Server.Shutdown` does not drain it (ADR terminal-transport).

This supersedes points 1 and 5 of ADR agent-http-api. Its points 2 to 4 stand for both servers.

## Consequences

- An existing install gets a new API port once, on the first start after upgrade. Webhook URLs keep their port.
- `hive mcp serve` and `hive dt` are not affected, because they read `endpoint.json`.
- `status_get` and `GET /api/status` report the API server in an `api` block beside `webhook`.
- devtools writes `HIVE_DESKTOP_API_PORT` to `launch.env`. Scripts that start a mock-mode server set it too.
