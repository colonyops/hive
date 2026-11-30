# Hive Desktop reaches a server's chats through one desktop-only ChatCall RPC

- **Status:** proposed
- **Date:** 2026-11-30

## Context

Hive Desktop must show and change the chats on a server with every action it has for a local chat: rename, pin, the workspace form editor, schedules, MCP servers and skill packages. The catalog operations for chats and workspaces (`chat.*`, `workspace.list/create`, `schedule.*`) cover only part of that. The form editor writes a workspace's MCP grants, and the catalogue import adds a stdio command that any workspace can then grant. If those were catalog operations, they would also be MCP tools. An agent could then add a server and grant it to its own workspace, against [a-workspace-declares-its-own-authority](2026-08-03-a-workspace-declares-its-own-authority.md). The catalog cannot keep an operation off MCP.

## Decision

**The desktop reaches a server's chats through `DaemonService.ChatCall`, a desktop-only RPC.** It carries one `chats.Backend` method, as a name and the JSON of its request, to the chats the daemon hosts. `chats.Backend` is the set of chat and workspace methods a window calls on one host; `LocalBackend` is this machine and `daemonclient.Client.Chats` is a server. `internal/hive/chats/chatwire` holds the one method table that both ends read.

No MCP tool or CLI command maps to `ChatCall`, as none maps to `InvokeAction` ([with-experimental-daemon-on-the-hive-daemon-owns-the-pipeline-and-hive-desktop-is-its-client](2026-11-30-with-experimental-daemon-on-the-hive-daemon-owns-the-pipeline-and-hive-desktop-is-its-client.md)). A process that runs as the user can still dial the 0600 socket. That process can also edit the workspace files directly, so the socket adds no authority (D6 of the remote chats plan).

One RPC with a method name replaces a typed RPC per method. Every payload is a Go view type, so a typed proto per method would carry JSON bytes anyway.

Rename is the exception that every surface needs, so it is a catalog operation: `chat.update`.

## Consequences

- A new `Backend` method needs an entry in `chatwire`; a test fails without one.
- A server that runs an older hive answers `unimplemented`, and the desktop reports that hive on that server must be updated.
- An agent with no shell gets no path to the workspace editor or the MCP catalogue on any host.
