---
kind: changed
---

**The MCP servers, the terminal streams and `/api/status` move to their own loopback port, `http.api_port` (`HIVE_DESKTOP_API_PORT`).** The webhook listener keeps `http.port` and serves `/hooks/` only, so webhook URLs do not change. The first start after the upgrade picks a new API port once; `hive mcp serve` finds the port through `endpoint.json`. A client you added by hand with `claude mcp add` needs the new port, which `status_get` reports in its `api` block.
