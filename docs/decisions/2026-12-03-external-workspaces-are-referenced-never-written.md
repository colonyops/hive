# External workspaces are referenced, never written

- **Status:** accepted
- **Date:** 2026-12-03

## Context

A workspace was a directory directly under the agent-workspace root. A shared repo that wants to carry its own agent setup next to its code (#497) had no way to be used without a copy, and the copy drifts. Opening a workspace also regenerates `.mcp.json`, the skill tree, `AGENTS.gen.md` and `CLAUDE.md` into it. In a repo those become tracked files built from personal `mcps.yaml` and `skills.yml` ids that other people do not have.

## Decision

A user registers a directory outside the root by absolute path. `external-workspaces.yml` at the root lists the paths, and `agentws.Store` loads them with the rooted workspaces. The id is the directory name plus 8 hex characters of the path's SHA-256, so the same path keeps its session and schedule records and two repos with the same directory name stay apart.

Hive only references an external workspace. It reads `agent-workspace.yaml` (name, command, schedules) and launches chats in the directory. It never writes into it:

- open and every launch skip generation, and `mcps:`, `skills:` and `context:` have no effect;
- the editor, the HTTP API and the schedule MCP tools refuse to write the manifest;
- delete removes the registry entry and the records, never the directory (unlike ADR deleting-a-workspace-deletes-its-directory, which still holds for rooted workspaces).

Two choices are per machine, not per repository, and live in `external-workspaces.json` in the app's state directory, keyed by path:

- the manifest's schedules run only after the user allows them on this machine, because a commit to the repository changes what runs unattended;
- a local command replaces the manifest's `command`, so people who share the repository can each run their own agent.

Remove from Hive forgets both, so adding the path again starts over.

Registering requires an existing `agent-workspace.yaml`: Hive does not author a file into a directory it then leaves alone.

Symlinks under the root stay unsupported. A symlink would make the directory look rooted, and every write path would follow it into the repo.

## Consequences

- The repo's own agent configuration (its `.mcp.json`, `.claude/`, `AGENTS.md`) is what the agent sees. A shipped preset whose command passes `--mcp-config {{.MCPConfig}}` points at the repo's `.mcp.json`, which may not exist.
- An unreachable path, a missing manifest, or a broken registry file keeps the entry listed with its last-good content and the reason, because only the user can say the workspace is gone. Opening a broken external workspace reloads the store, since no watch sees an unmounted volume come back.
- Moving the repo changes the id, so its chat history stays under the old one, the same as renaming a rooted directory.
