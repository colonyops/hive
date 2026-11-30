import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AgentServerChats } from '../../lib/agentWorkspacesClient'
import { useAgentServers } from '../useAgentServers'

const mocks = vi.hoisted(() => ({
  Available: vi.fn(),
  getAgentsEndpoint: vi.fn(),
  servers: vi.fn(),
}))

vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/agentsservice', () => ({
  Available: mocks.Available,
}))
vi.mock('../../lib/agentWorkspacesClient', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/agentWorkspacesClient')>()),
  getAgentsEndpoint: mocks.getAgentsEndpoint,
  createAgentWorkspacesClient: () => ({ servers: mocks.servers }),
}))

function box(state: string, chats = [{ id: 'box:c1' }]): AgentServerChats {
  return {
    server: 'box',
    ssh: 'me@box',
    state,
    error: state === 'connected' ? '' : 'ssh: connect to host box: Connection refused',
    workspaces:
      state === 'connected' ? [{ dir: 'box:demo', server: 'box' } as AgentServerChats['workspaces'][number]] : [],
    chats: state === 'connected' ? (chats as AgentServerChats['chats']) : [],
  }
}

describe('useAgentServers', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.Available.mockResolvedValue({ available: true, reason: '' })
    mocks.getAgentsEndpoint.mockResolvedValue({ httpBaseURL: 'http://127.0.0.1:1', wsURL: 'ws://x', token: 't' })
  })

  it('lists every server with its workspaces and chats', async () => {
    mocks.servers.mockResolvedValue([box('connected'), { ...box('offline'), server: 'gone', ssh: 'gone' }])
    const servers = useAgentServers()

    await servers.reload()

    expect(servers.servers.value.map((s) => [s.name, s.state])).toEqual([
      ['box', 'connected'],
      ['gone', 'offline'],
    ])
    expect(servers.workspaces.value.map((w) => w.dir)).toEqual(['box:demo'])
    expect(servers.chats.value.map((c) => c.id)).toEqual(['box:c1'])
  })

  it("keeps an offline server's last rows, marked offline", async () => {
    mocks.servers.mockResolvedValue([box('connected')])
    const servers = useAgentServers()
    await servers.reload()

    mocks.servers.mockResolvedValue([box('offline')])
    await servers.reload()

    expect(servers.servers.value[0].state).toBe('offline')
    expect(servers.workspaces.value.map((w) => [w.dir, w.offline])).toEqual([['box:demo', true]])
    expect(servers.chats.value.map((c) => [c.id, c.offline])).toEqual([['box:c1', true]])

    mocks.servers.mockResolvedValue([box('connected', [])])
    await servers.reload()
    expect(servers.chats.value).toEqual([])
    expect(servers.workspaces.value[0].offline).toBeUndefined()
  })
})
