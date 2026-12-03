import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import McpSettingsView from '../McpSettingsView.vue'

const mocks = vi.hoisted(() => ({
  Available: vi.fn(),
  getAgentsEndpoint: vi.fn(),
  mcpCatalogue: vi.fn(),
  AddDriveMCP: vi.fn(),
  SetText: vi.fn(),
}))
vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/agentsservice', () => ({
  Available: mocks.Available,
  AddDriveMCP: mocks.AddDriveMCP,
}))
vi.mock('../../lib/agentWorkspacesClient', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/agentWorkspacesClient')>()),
  getAgentsEndpoint: mocks.getAgentsEndpoint,
  createAgentWorkspacesClient: () => ({ mcpCatalogue: mocks.mcpCatalogue }),
}))
vi.mock('@wailsio/runtime', () => ({
  Clipboard: { SetText: mocks.SetText },
  Events: { On: () => () => {} },
}))
function entry(id: string, overrides: Record<string, unknown> = {}) {
  return {
    id,
    title: { 'hive-drive': 'Hive Drive' }[id] ?? 'Hive Desktop',
    description: `${id} description`,
    shipped: true,
    stability: 'stable',
    shadows: '',
    transport: 'http',
    command: `http://127.0.0.1:4821/mcp${{ 'hive-drive': '/drive' }[id] ?? ''}`,
    exec: null,
    problem: '',
    ...overrides,
  }
}

async function mountView() {
  const wrapper = mount(McpSettingsView)
  await flushPromises()
  return wrapper
}

describe('McpSettingsView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.Available.mockResolvedValue({ available: true, reason: '' })
    mocks.getAgentsEndpoint.mockResolvedValue({ httpBaseURL: 'http://127.0.0.1:1', wsURL: 'ws://x', token: 't' })
    mocks.SetText.mockResolvedValue(undefined)
    mocks.AddDriveMCP.mockResolvedValue(undefined)
    mocks.mcpCatalogue.mockResolvedValue([
      entry('hive-desktop'),
      entry('hive-drive'),
      entry('playwright', { transport: 'stdio', command: 'npx -y @playwright/mcp' }),
      // A user entry that shadows a shipped id launches the user's command,
      // not this app's server.
      entry('hive-drive', { shipped: false, command: 'http://elsewhere.test/mcp' }),
    ])
  })

  it('lists the servers this app hosts with their addresses, the drive first', async () => {
    const wrapper = await mountView()

    expect(wrapper.get('[data-testid="settings-mcp-hive-drive-url"]').text()).toBe('http://127.0.0.1:4821/mcp/drive')
    expect(wrapper.get('[data-testid="settings-mcp-hive-desktop-url"]').text()).toBe('http://127.0.0.1:4821/mcp')
    expect(wrapper.find('[data-testid="settings-mcp-playwright"]').exists()).toBe(false)
    const titles = wrapper.findAll('section').map((section) => section.attributes('data-testid'))
    expect(titles.filter((id) => id?.startsWith('settings-mcp-hive-'))).toEqual([
      'settings-mcp-hive-drive',
      'settings-mcp-hive-desktop',
    ])
  })

  it('copies the address and the setup for the chosen agent', async () => {
    const wrapper = await mountView()

    await wrapper.get('[data-testid="settings-mcp-hive-drive-url-copy"]').trigger('click')
    await flushPromises()
    expect(mocks.SetText).toHaveBeenLastCalledWith('http://127.0.0.1:4821/mcp/drive')

    expect(wrapper.get('[data-testid="settings-mcp-hive-drive-setup"]').text()).toBe(
      'claude mcp add --scope user --transport http hive-drive http://127.0.0.1:4821/mcp/drive',
    )

    await wrapper.get('[data-testid="settings-mcp-agent-codex"]').trigger('click')
    expect(wrapper.get('[data-testid="settings-mcp-hive-drive-setup"]').text()).toContain('[mcp_servers.hive-drive]')

    await wrapper.get('[data-testid="settings-mcp-hive-drive-setup-copy"]').trigger('click')
    await flushPromises()
    expect(mocks.SetText).toHaveBeenLastCalledWith('[mcp_servers.hive-drive]\nurl = "http://127.0.0.1:4821/mcp/drive"')
  })

  // With a hive CLI at this app's version, Add writes hive mcp serve, and the snippet has to match it.
  it('shows the hive mcp serve command when the catalogue resolved the drive to stdio', async () => {
    const exec = ['/opt/bin/hive', '--data-dir', '/data/hive', 'mcp', 'serve', '--toolset', 'drive,layout']
    mocks.mcpCatalogue.mockResolvedValue([
      entry('hive-desktop'),
      entry('hive-drive', { transport: 'stdio', command: exec.join(' '), exec }),
    ])
    const wrapper = await mountView()

    expect(wrapper.get('[data-testid="settings-mcp-hive-drive"]').text()).toContain('Command')
    expect(wrapper.get('[data-testid="settings-mcp-hive-drive-setup"]').text()).toBe(
      'claude mcp add --scope user hive-drive -- /opt/bin/hive --data-dir /data/hive mcp serve --toolset drive,layout',
    )
    expect(wrapper.get('[data-testid="settings-mcp-hive-desktop-setup"]').text()).toBe(
      'claude mcp add --scope user --transport http hive-desktop http://127.0.0.1:4821/mcp',
    )
  })

  it('adds Hive Drive to the selected CLI user configuration', async () => {
    const wrapper = await mountView()

    await wrapper.get('[data-testid="settings-mcp-hive-drive-add"]').trigger('click')
    await flushPromises()
    expect(mocks.AddDriveMCP).toHaveBeenCalledWith('claude')
    expect(wrapper.get('[role="status"]').text()).toContain('Added to Claude Code')

    await wrapper.get('[data-testid="settings-mcp-agent-codex"]').trigger('click')
    await wrapper.get('[data-testid="settings-mcp-hive-drive-add"]').trigger('click')
    await flushPromises()
    expect(mocks.AddDriveMCP).toHaveBeenLastCalledWith('codex')
    expect(wrapper.get('[role="status"]').text()).toContain('Added to Codex')
  })

  it('says why a server has no address instead of offering setup for it', async () => {
    mocks.mcpCatalogue.mockResolvedValue([
      entry('hive-desktop', { command: '', problem: 'The local HTTP server is disabled.' }),
    ])
    const wrapper = await mountView()

    expect(wrapper.get('[data-testid="settings-mcp-hive-desktop-problem"]').text()).toContain(
      'The local HTTP server is disabled.',
    )
    expect(wrapper.find('[data-testid="settings-mcp-hive-desktop-setup"]').exists()).toBe(false)
  })

  it('says why when the catalogue cannot be read in this build', async () => {
    mocks.Available.mockResolvedValue({ available: false, reason: 'tmux is not installed.' })
    const wrapper = await mountView()

    expect(wrapper.get('[data-testid="settings-mcp-unavailable"]').text()).toContain('tmux is not installed.')
  })
})
