# A chat the hive daemon starts gets the engine-owned tools only

- **Status:** proposed
- **Date:** 2026-11-30

## Context

With `experimental.daemon` on, the hive daemon runs the chats ([with-experimental-daemon-on-the-hive-daemon-owns-the-pipeline-and-hive-desktop-is-its-client](2026-11-30-with-experimental-daemon-on-the-hive-daemon-owns-the-pipeline-and-hive-desktop-is-its-client.md)), on a laptop and on a server alike. It writes each chat's `.mcp.json` with `hive mcp serve` entries. Some catalog operations exist only in a desktop window: layout, flows, diagnostics and `applet_list` (`ops.OwnerDesktop`). The daemon cannot tell a laptop from a server, and a server has no desktop.

## Decision

**A tool's scope is its catalog `Owner`, not the host.** The daemon writes each hive entry with the toolsets that hold an `OwnerEngine` operation, and adds `--engine-only`. With that flag, `hive mcp serve` drops the `OwnerDesktop` operations and runs every other one on its own engine, session control included. No desktop tool reaches such a chat. The inbox and chat operations still go to the process that owns the pipeline, which on a laptop can be Hive Desktop. A chat that Hive Desktop starts keeps the desktop's catalogue and every tool in it.

The workspace manifest grants each entry, so a daemon-started chat gets session control only when its workspace lists `hive-sessions`. `--engine-only` needs no token for session control, unlike the desktop's `/mcp/sessions`: that token keeps browser pages off the loopback HTTP server, and a process that runs as the user can already run `hive session create` and `delete` in-process (D6 of the remote chats plan).

This corrects D7 of the plan for remote chats: a server chat also gets `inbox`, `actions` and `session-control`, which its own daemon serves, and the workspace view needs no Problem rows for them.

A chat's Drive call goes to the process that runs the chats: the daemon when its Hello lists the chats capability, else the desktop. The daemon's engine reads the chat records of the pipeline it hosts.

## Consequences

- An agent in a server chat cannot change the desktop app. It sees no desktop tool, a call to one by name is an unknown tool, and a server has no desktop to forward to.
- A laptop chat that the daemon starts (from the CLI, or scheduled with the flag on) loses the layout and flow tools it reached before through the forward to the desktop.
- Possible follow-up: the daemon adds the desktop toolsets while a desktop is attached to it as a client. That would also let a desktop attached to a server's daemon give that server's agents desktop tools.
