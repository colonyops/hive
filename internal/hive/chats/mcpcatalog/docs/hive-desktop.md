# Hive Desktop

The `hive-desktop` MCP server is this install itself. It is how a workspace's
agent observes and operates the running app — reading the inbox, feeds,
profiles and action catalog, forcing a source refresh, and dry-running a flow
— instead of reading `desktop-pipeline.db` or editing config files blind
(ADR mcp-replaces-the-agent-facing-http-api). It also serves the hive engine's
tasks, messages and todos, so a chat agent can claim a task (`task_next`),
publish to another agent's inbox (`message_create`) and ask the operator for
attention (`todo_create`).

It is the only shipped entry that is not a third-party program: there is
nothing to install and nothing to fetch, because the server is already running
inside the app the agent was launched from.

## Launch

Hive reaches it over Streamable HTTP on the loopback server that also hosts
the webhook listener:

```
http://127.0.0.1:<port>/mcp
```

The port is allocated at startup, so this entry carries **no URL in the
registry** — it is resolved when the catalogue is rendered and written into a
workspace's generated `.mcp.json` at that moment (`Descriptor.RuntimeURL`).
That is also why the catalogue reports a problem, rather than a URL, when the
loopback server is disabled: an entry that rendered an address nothing answers
would fail silently inside the agent's own `/mcp` output.

The server requires no token. It sits behind the loopback bind and runs no
command a caller writes: a source refresh runs only the command sources a flow
already declares, and session control stays on the HTTP adapter's
token-guarded terminal prefix (ADR terminal-transport, ADR
a-workspace-declares-its-own-authority).

## Stability

`stable`. Each tool is declared once in the operation catalog, with a
noun-first name (`inbox_list`, `schedule_put`), and the same operation is a
hive CLI command. An engine operation is a command of the CLI group that holds
its resource (`task_next` is `hive hc next`, `inbox_list` is `hive inbox list`,
`schedule_put` is `hive chat schedule put`); a desktop operation is a `hive dt`
command (`hive dt flow get`). The inbox, action and schedule commands still
need the running app, which runs the inbox and the chats.

## What it needs

`http.enabled` in `settings.yaml`, which is on by default. Nothing else — no
Node, no network access, and no per-workspace configuration.

When the `hive` command reports the same version as the app, a workspace's
entry runs `hive --data-dir <dir> mcp serve` with this server's toolsets over
stdio instead of the HTTP address, so it holds no port.
