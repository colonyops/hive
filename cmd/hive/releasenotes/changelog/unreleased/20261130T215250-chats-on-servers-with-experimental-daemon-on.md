---
kind: added
---

**Chats on servers.** With experimental.daemon on in a server's config.yaml, `hive chat ... --server <name>` creates and manages agent workspace chats on that server, and `hive chat attach <[server:]id>` opens one over ssh. A chat there is `<server>:<id>`. A chat that the hive daemon starts gets the engine tools only, through `hive mcp serve --engine-only`: no layout, flow, diagnostics or applet tools, which need a Hive Desktop window. A chat's Drive documents now work wherever the daemon runs its chats.
