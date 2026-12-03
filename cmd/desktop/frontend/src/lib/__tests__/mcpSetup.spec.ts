import { describe, expect, it } from 'vitest'
import { mcpServerLaunch, mcpSetup, mcpSetupAgents, type McpServerLaunch } from '../mcpSetup'

const url = 'http://127.0.0.1:4821/mcp/drive'
const http: McpServerLaunch = { transport: 'http', url }
const exec = [
  '/opt/bin/hive',
  '--data-dir',
  '/Users/me/Library/Application Support/hive',
  'mcp',
  'serve',
  '--toolset',
  'drive,layout',
]
const stdio: McpServerLaunch = { transport: 'stdio', exec }

describe('mcpSetup', () => {
  describe('over HTTP', () => {
    it('writes the Claude Code command that adds the server for every project', () => {
      expect(mcpSetup('claude', 'hive-drive', http).text).toBe(
        'claude mcp add --scope user --transport http hive-drive http://127.0.0.1:4821/mcp/drive',
      )
    })

    // The same table Hive writes into a workspace's .codex/config.toml.
    it('writes the Codex config table', () => {
      expect(mcpSetup('codex', 'hive-drive', http).text).toBe(
        '[mcp_servers.hive-drive]\nurl = "http://127.0.0.1:4821/mcp/drive"',
      )
    })

    // The same entry Hive writes into a workspace's .mcp.json.
    it('writes the mcpServers entry other agents read', () => {
      expect(JSON.parse(mcpSetup('json', 'hive-drive', http).text)).toEqual({
        mcpServers: { 'hive-drive': { type: 'http', url } },
      })
    })
  })

  describe('through hive mcp serve', () => {
    // What Add runs (driveMCPCommand), quoted for a shell.
    it('writes the Claude Code command Add runs, quoting a word with a space', () => {
      expect(mcpSetup('claude', 'hive-drive', stdio).text).toBe(
        "claude mcp add --scope user hive-drive -- /opt/bin/hive --data-dir '/Users/me/Library/Application Support/hive' mcp serve --toolset drive,layout",
      )
    })

    it('writes the Codex command and args', () => {
      expect(mcpSetup('codex', 'hive-drive', stdio).text).toBe(
        '[mcp_servers.hive-drive]\ncommand = "/opt/bin/hive"\nargs = ["--data-dir", "/Users/me/Library/Application Support/hive", "mcp", "serve", "--toolset", "drive,layout"]',
      )
    })

    // Claude infers stdio from command, so the workspace entry carries no type.
    it('writes the stdio mcpServers entry', () => {
      expect(JSON.parse(mcpSetup('json', 'hive-drive', stdio).text)).toEqual({
        mcpServers: { 'hive-drive': { command: '/opt/bin/hive', args: exec.slice(1) } },
      })
    })
  })

  it('reads the launch off a catalogue entry', () => {
    expect(mcpServerLaunch({ transport: 'stdio', command: exec.join(' '), exec })).toEqual(stdio)
    expect(mcpServerLaunch({ transport: 'http', command: url, exec: null })).toEqual(http)
  })

  it('says where each form goes', () => {
    for (const launch of [http, stdio]) {
      for (const { value } of mcpSetupAgents) expect(mcpSetup(value, 'hive-drive', launch).hint).not.toBe('')
    }
  })
})
