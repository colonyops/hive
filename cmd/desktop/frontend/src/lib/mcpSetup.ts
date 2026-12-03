/** The agents the MCP settings page writes setup for. `json` is the entry most other agents read. */
export type McpSetupAgent = 'claude' | 'codex' | 'json'

export const mcpSetupAgents: Array<{ value: McpSetupAgent; label: string }> = [
  { value: 'claude', label: 'Claude Code' },
  { value: 'codex', label: 'Codex' },
  { value: 'json', label: 'Other' },
]

export interface McpSetup {
  /** Where the text goes. */
  hint: string
  /** What to run or paste. */
  text: string
}

/** How an agent reaches a server: the `hive mcp serve` argv, or the HTTP address. */
export type McpServerLaunch = { transport: 'stdio'; exec: readonly string[] } | { transport: 'http'; url: string }

/** The launch a catalogue entry resolved to. An entry without an argv is on HTTP. */
export function mcpServerLaunch(entry: { transport: string; command: string; exec: string[] | null }): McpServerLaunch {
  return entry.transport === 'stdio' && entry.exec?.length
    ? { transport: 'stdio', exec: entry.exec }
    : { transport: 'http', url: entry.command }
}

function shellWord(word: string): string {
  return /^[\w@%+=:,./-]+$/.test(word) ? word : `'${word.replaceAll("'", `'\\''`)}'`
}

/**
 * What to run or paste so one agent reaches the server. The Claude Code
 * command is the one Add runs (driveMCPCommand), and the Codex and JSON forms
 * are the entries Hive writes into a workspace (agentws/wiring.go), so an agent
 * set up by hand reads what a wired one does.
 */
export function mcpSetup(agent: McpSetupAgent, id: string, launch: McpServerLaunch): McpSetup {
  if (launch.transport === 'stdio') {
    const [command, ...args] = launch.exec
    switch (agent) {
      case 'claude':
        return {
          hint: 'Run this once. It adds the server for every project.',
          text: `claude mcp add --scope user ${id} -- ${launch.exec.map(shellWord).join(' ')}`,
        }
      case 'codex':
        return {
          hint: 'Add this to ~/.codex/config.toml.',
          text: `[mcp_servers.${id}]\ncommand = ${JSON.stringify(command)}\nargs = [${args.map((arg) => JSON.stringify(arg)).join(', ')}]`,
        }
      case 'json':
        return {
          hint: "Add this entry to the agent's MCP configuration file.",
          text: JSON.stringify({ mcpServers: { [id]: { command, args } } }, null, 2),
        }
    }
  }
  const { url } = launch
  switch (agent) {
    case 'claude':
      return {
        hint: 'Run this once. It adds the server for every project.',
        text: `claude mcp add --scope user --transport http ${id} ${url}`,
      }
    case 'codex':
      return {
        hint: 'Add this to ~/.codex/config.toml.',
        text: `[mcp_servers.${id}]\nurl = "${url}"`,
      }
    case 'json':
      return {
        hint: "Add this entry to the agent's MCP configuration file.",
        text: JSON.stringify({ mcpServers: { [id]: { type: 'http', url } } }, null, 2),
      }
  }
}
