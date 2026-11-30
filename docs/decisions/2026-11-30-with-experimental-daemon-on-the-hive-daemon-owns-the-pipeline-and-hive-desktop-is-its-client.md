# With experimental.daemon on, the hive daemon owns the pipeline and Hive Desktop is its client

- **Status:** proposed
- **Date:** 2026-11-30

## Context

The inbox stopped when Hive Desktop quit: only the desktop ran the producer, the flow engine, the output worker and the chat scheduler ([#710](https://github.com/colonyops/hive/issues/710)). One process per data directory owns the pipeline through `pipeline.lock` ([the-pipeline-has-one-owner-per-data-directory](2026-11-29-the-pipeline-has-one-owner-per-data-directory.md)), and the hive daemon already outlives the desktop ([a-hive-daemon-owns-session-writes-and-agent-status-behind-an-experimental-flag](2026-10-27-a-hive-daemon-owns-session-writes-and-agent-status-behind-an-experimental-flag.md)). A non-owner desktop could read the inbox but got no change signals, no notifications, and refused source refreshes and action runs.

## Decision

**With `experimental.daemon` on, the daemon takes the pipeline lock and runs the pipeline, the webhook listener and the chat scheduler. The desktop says Hello before it claims the lock and, when the lock holder is that daemon, runs as its client.**

- The daemon tries the lock before its first Hello answers, on each claims tick, after a config reload, and on a Hello while it hosts nothing, so a desktop that restarts finds the daemon holding the lock it let go of. With the flag off it hosts nothing and closes what it hosts, because a desktop with the flag off never becomes its client.
- A client reads and writes rows in the shared `desktop-pipeline.db` itself. It sends to the daemon only what a reader refuses: a source refresh (the `source.refresh` op) and an action run (`DaemonService.InvokeAction`).
- `DaemonService.InvokeAction` is a Connect RPC for the desktop only. No MCP op or CLI command reaches it, so an agent or a script cannot run inbox actions through the daemon (decision on hc-sydc5n7q).
- `DaemonService.Watch` streams the pipeline bus events. The client publishes them on its own bus and refetches after a reconnect or a gap. The daemon has no window, so it sends a rendered notification as `NotificationRequested` and the client applies its own policy and focus.
- **Deviation from the daemon ADR:** that ADR has no TCP listener. A daemon that owns the pipeline binds the webhook listener on `127.0.0.1` at the saved `http.port`, only when `http.enabled` is set, and serves webhook routes only. Sessions and engine operations stay on the unix socket.
- A client is the daemon's client only while the lock holder's pid is the daemon's pid. It still waits for the lock, so when the daemon stops, the desktop takes over and runs the pipeline itself.

## Consequences

- With the flag on, the inbox ingests, flows run and scheduled chats start while the desktop is closed. A notification raised while no client watches lands in Activity only.
- The daemon binary links the pipeline and the connectors, about 24% larger.
- A desktop that takes the lock over from a stopped daemon starts its webhook listener then; as a client it left the port to the daemon.
- Chats a client starts run from the desktop, with its MCP catalogue. The live-chat cap counts per process.
- `hive daemon install` keeps the inbox going across a reboot; Settings offers it while the daemon runs unsupervised.
