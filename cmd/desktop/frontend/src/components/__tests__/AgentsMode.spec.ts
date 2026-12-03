import { nextTick } from 'vue'
import { createMemoryHistory, type Router } from 'vue-router'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AgentsMode from '../AgentsMode.vue'
import TasksView from '../tasks/TasksView.vue'
import { useViewKeys } from '../../stores/useViewKeys'
import AgentsSidebar from '../AgentsSidebar.vue'
import ChatTabAdd from '../agents/ChatTabAdd.vue'
import { resetNewSessionForTests, useNewSession } from '../../composables/useNewSession'
import { focusedTab, newPanelLayout, openTab, panelsOf } from '../../lib/panelLayout'
import { useChatPanelLayouts } from '../../stores/usePanelLayouts'
import { createAppRouter } from '../../router'
import { useDriveActivity } from '../../stores/useDriveActivity'
import { useSessionTabHost } from '../../stores/useSessionTabHost'
import { viewTab } from '../terminal/panelViews'
import { tooltipFor } from '../../test-utils/tooltip'
import { useToasts } from '../../composables/useToasts'
import type { MissingSkillPackage } from '../../lib/agentWorkspacesClient'

// App.vue mounts AgentsMode once and hides it with v-show on a trip to the
// hub (ADR terminal-mode-is-hidden-not-unmounted): the component itself must never re-key or v-if anything
// internal to props.active, or a v-show'd parent would still pay for a
// rebuild on every round trip. This asserts that at the component level —
// App.spec.ts separately proves the parent uses v-show rather than v-if.

const xterm = vi.hoisted(() => {
  class FakeTerminal {
    static instances: FakeTerminal[] = []
    cols = 80
    rows = 24
    options: Record<string, unknown>
    write = vi.fn()
    open = vi.fn()
    loadAddon = vi.fn()
    dispose = vi.fn()
    resize = vi.fn()
    focus = vi.fn()
    scrollToBottom = vi.fn()
    blur = vi.fn()
    element?: HTMLElement
    renderHandler: (() => void) | null = null
    parser = {
      registerCsiHandler: vi.fn(() => ({ dispose: vi.fn() })),
      registerDcsHandler: vi.fn(() => ({ dispose: vi.fn() })),
      registerOscHandler: vi.fn(() => ({ dispose: vi.fn() })),
    }

    // Enough of xterm's buffer for watchTailPin: a mutable viewport position
    // and the two events that can move it.
    buffer = {
      active: { baseY: 0, viewportY: 0 },
      onBufferChange: (handler: () => void) => {
        this.bufferChangeHandler = handler
        return { dispose: vi.fn() }
      },
    }

    dataHandler: ((data: string) => void) | null = null
    scrollHandler: (() => void) | null = null
    bufferChangeHandler: (() => void) | null = null
    keyHandler: ((event: KeyboardEvent) => boolean) | null = null
    input = vi.fn((data: string) => this.dataHandler?.(data))

    constructor(options: Record<string, unknown> = {}) {
      this.options = { ...options }
      FakeTerminal.instances.push(this)
    }

    onRender(handler: () => void) {
      this.renderHandler = handler
      return { dispose: vi.fn() }
    }

    onData(handler: (data: string) => void) {
      this.dataHandler = handler
      return { dispose: vi.fn() }
    }

    onScroll(handler: () => void) {
      this.scrollHandler = handler
      return { dispose: vi.fn() }
    }

    attachCustomKeyEventHandler(handler: (event: KeyboardEvent) => boolean) {
      this.keyHandler = handler
    }

    press(event: Partial<KeyboardEvent>): boolean {
      return this.keyHandler?.({ type: 'keydown', preventDefault: () => {}, ...event } as KeyboardEvent) ?? true
    }
  }

  class FakeAddon {
    dispose = vi.fn()
    activate = vi.fn()
    fit = vi.fn()
    proposeDimensions = vi.fn(() => ({ cols: 132, rows: 43 }))
  }

  return { FakeTerminal, FakeAddon }
})

vi.mock('@xterm/xterm', () => ({ Terminal: xterm.FakeTerminal }))

// The renderer itself is covered against a real xterm in kittyGraphics.spec.ts;
// these fakes have none of the parser or render surface it registers on.
const kitty = vi.hoisted(() => {
  const installed: {
    filter: { rewrite: ReturnType<typeof vi.fn>; reset: ReturnType<typeof vi.fn> }
    clear: ReturnType<typeof vi.fn>
    dispose: ReturnType<typeof vi.fn>
  }[] = []
  const installKittyGraphics = vi.fn(() => {
    const graphics = {
      filter: { rewrite: vi.fn((data: Uint8Array) => data), reset: vi.fn() },
      clear: vi.fn(),
      dispose: vi.fn(),
    }
    installed.push(graphics)
    return graphics
  })
  return { installed, installKittyGraphics }
})
vi.mock('../../lib/kitty/kittyGraphics', () => ({ installKittyGraphics: kitty.installKittyGraphics }))
vi.mock('@xterm/addon-fit', () => ({ FitAddon: xterm.FakeAddon }))
vi.mock('@xterm/addon-web-links', () => ({ WebLinksAddon: xterm.FakeAddon }))

const mocks = vi.hoisted(() => ({
  Available: vi.fn(),
  Endpoint: vi.fn(),
  getAgentsEndpoint: vi.fn(),
  createAgentWorkspacesClient: vi.fn(),
  loadTerminalFaces: vi.fn(),
  SessionLaunchOptions: vi.fn(),
  FailedSessionDraft: vi.fn(),
  CreateSession: vi.fn(),
  ChooseDirectory: vi.fn(),
}))

vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/agentsservice', () => ({
  Available: mocks.Available,
  Endpoint: mocks.Endpoint,
}))
vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/sessionservice', () => ({
  SessionLaunchOptions: mocks.SessionLaunchOptions,
  FailedSessionDraft: mocks.FailedSessionDraft,
  CreateSession: mocks.CreateSession,
}))
vi.mock('../../lib/terminalFaces', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/terminalFaces')>()),
  loadTerminalFaces: mocks.loadTerminalFaces,
}))
vi.mock('../../lib/terminalRenderer', () => ({ claimAtlasRenderer: vi.fn() }))
vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/systemservice', () => ({
  ChooseDirectory: mocks.ChooseDirectory,
}))
vi.mock('../../lib/agentWorkspacesClient', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/agentWorkspacesClient')>()),
  getAgentsEndpoint: mocks.getAgentsEndpoint,
  createAgentWorkspacesClient: mocks.createAgentWorkspacesClient,
}))

vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/tasksservice', () => ({
  ListTasks: vi.fn().mockResolvedValue([]),
  TaskDetail: vi.fn(),
  SetTaskStatus: vi.fn(),
  DeleteTask: vi.fn(),
  PruneTasks: vi.fn(),
  TaskRepoKeys: vi.fn().mockResolvedValue([]),
}))
vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/driveservice', () => ({
  Spaces: vi.fn().mockResolvedValue([]),
  Tree: vi.fn().mockResolvedValue({ path: '', name: '', kind: 'dir', children: [] }),
  Document: vi.fn(),
}))
vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/windowservice', () => ({
  Focused: vi.fn().mockResolvedValue(true),
}))

// Captures every useWailsEvent registration so a test can fire drive:updated
// and session:layout by hand.
const wailsEvents = vi.hoisted(() => ({
  handlers: [] as Array<[string, (event: { data: unknown }) => void]>,
  fire(name: string, data: unknown) {
    for (const [registered, handler] of this.handlers) {
      if (registered === name) handler({ data })
    }
  },
}))
vi.mock('../../composables/useWailsEvent', () => ({
  useWailsEvent: (name: string, handler: (event: { data: unknown }) => void) => {
    wailsEvents.handlers.push([name, handler])
  },
}))

class FakeSocket {
  static OPEN = 1
  readyState = 1
  binaryType = 'blob'
  onmessage: ((event: { data: ArrayBuffer }) => void) | null = null
  onclose: (() => void) | null = null
  onerror: (() => void) | null = null
  sent: Uint8Array[] = []
  send(frame: Uint8Array): void {
    this.sent.push(frame)
  }
  close(): void {}
}

// Mirrors the window-event frame in cmd/desktop/internal/adapter/httpapi/terminal_stream.go.
function windowFrame(state: Record<string, unknown>): ArrayBuffer {
  const body = new TextEncoder().encode(JSON.stringify(state))
  const bytes = new Uint8Array(1 + body.length)
  bytes[0] = 0x01
  bytes.set(body, 1)
  return bytes.buffer
}

function outputFrame(windowId: string, paneId: string, data: string): ArrayBuffer {
  const encoder = new TextEncoder()
  const win = encoder.encode(windowId)
  const pane = encoder.encode(paneId)
  const body = encoder.encode(data)
  const bytes = new Uint8Array(3 + win.length + pane.length + body.length)
  bytes[1] = win.length
  bytes.set(win, 2)
  bytes[2 + win.length] = pane.length
  bytes.set(pane, 3 + win.length)
  bytes.set(body, 3 + win.length + pane.length)
  return bytes.buffer
}

function lifecycleFrame(payload: Record<string, unknown>): ArrayBuffer {
  const body = new TextEncoder().encode(JSON.stringify(payload))
  const bytes = new Uint8Array(1 + body.length)
  bytes[0] = 0x02
  bytes.set(body, 1)
  return bytes.buffer
}

function openedSocket(client: ReturnType<typeof fakeClient>): FakeSocket {
  return client.openStream.mock.results.at(-1)!.value as FakeSocket
}

function typeInPane(data: string): void {
  xterm.FakeTerminal.instances.at(-1)!.dataHandler?.(data)
}

function inputFrame(paneId: string, data: string): number[] {
  const id = Array.from(new TextEncoder().encode(paneId))
  return [0x10, id.length, ...id, ...Array.from(new TextEncoder().encode(data))]
}

class FakeResizeObserver {
  observe = vi.fn()
  disconnect = vi.fn()
  constructor(_callback: () => void) {}
}

const weeklySummary = {
  id: 'weekly-summary',
  name: 'Weekly summary',
  cron: '0 9 * * 5',
  prompt: 'Summarize the week.',
  disabled: false,
  onMissed: 'run' as const,
  nextRunAt: null,
  lastRun: null,
}

const workspaceRows = [
  {
    dir: 'web-app',
    name: 'Web App',
    command: 'claude',
    danger: false,
    mcps: [],
    skills: [],
    schedules: [weeklySummary],
    problem: '',
    notice: '',
  },
  {
    dir: 'api',
    name: 'API',
    command: 'claude',
    danger: false,
    mcps: [],
    skills: [],
    schedules: [],
    problem: '',
    notice: '',
  },
]

// A chat row as the cross-workspace listing reports it: terminalId set means
// the listing's tmux probe found the session alive.
const chatRow = {
  id: '7',
  workspace: 'web-app',
  name: 'New Chat',
  agent: 'claude',
  lastOpenedAt: 0,
  terminalId: 'agentws-7',
  windowId: '',
  paneId: '',
  cols: 0,
  rows: 0,
  resumeAttempted: false,
  notice: '',
  scheduleId: '',
}

function fakeClient(editor = { command: 'zed', title: 'Zed' }) {
  return {
    workspaces: vi.fn().mockResolvedValue({
      root: '/tmp/agents',
      rootProblem: '',
      available: true,
      error: '',
      workspaces: workspaceRows,
      agents: ['claude'],
      presets: [],
      editor,
    }),
    openWorkspace: vi.fn((dir: string) =>
      Promise.resolve({
        workspace: workspaceRows.find((ws) => ws.dir === dir) ?? workspaceRows[0],
        sessions: [],
        missingMcps: [],
        missingPackages: [] as MissingSkillPackage[],
      }),
    ),
    allSessions: vi.fn().mockResolvedValue([]),
    activity: vi.fn().mockResolvedValue([]),
    startSession: vi.fn().mockResolvedValue({
      id: '7',
      workspace: 'web-app',
      name: 'New Chat',
      agent: 'claude',
      lastOpenedAt: 0,
      terminalId: 't1',
      windowId: 'w1',
      paneId: '%1',
      cols: 80,
      rows: 24,
      resumeAttempted: false,
      notice: '',
    }),
    resumeSession: vi.fn().mockResolvedValue({ ...chatRow, windowId: 'w1', cols: 80, rows: 24, resumeAttempted: true }),
    closeSession: vi.fn().mockResolvedValue({ closed: true }),
    resizeSession: vi.fn().mockResolvedValue(undefined),
    openStream: vi.fn(() => new FakeSocket()),
    openWorkspaceInEditor: vi.fn().mockResolvedValue(undefined),
    revealWorkspace: vi.fn().mockResolvedValue(undefined),
    mcpCatalogue: vi.fn().mockResolvedValue([]),
    skillPackages: vi.fn().mockResolvedValue({ packages: [], skills: [], problem: '' }),
    revealSkillPackages: vi.fn().mockResolvedValue(undefined),
    revealSharedSkills: vi.fn().mockResolvedValue(undefined),
    scheduleRuns: vi.fn().mockResolvedValue([]),
    runSchedule: vi.fn(),
    previewSchedule: vi.fn().mockResolvedValue({ next: [], cronError: '', promptError: '' }),
  }
}

async function mountAgentsMode(path = '/workspaces') {
  const router = createAppRouter(createMemoryHistory())
  await router.push(path)
  await router.isReady()
  const wrapper = mount(AgentsMode, { global: { plugins: [router] }, props: { active: true } })
  await flushPromises()
  return { wrapper, router }
}

// Starting a chat is the sidebar's + followed by the dialog it opens; the
// dialog teleports, so the mode-level tests drive it through its component.
async function startChat(wrapper: VueWrapper, workspace = 'web-app', name = 'New Chat') {
  wrapper.findComponent(AgentsSidebar).vm.$emit('request-new-session')
  await flushPromises()
  await useNewSession().submit({ workspace, name })
  await flushPromises()
}

// The drive toggle lives in the title bar (#432), which these mode-level tests
// do not mount, so they drive ?doc directly — the route is the source of
// truth either way.
async function setDoc(router: Router, value: string | undefined) {
  await router.replace({ query: { ...router.currentRoute.value.query, doc: value } })
  await flushPromises()
}

// The status bar only exists over a launching or live pane, so every bar test
// starts a chat first.
async function mountWithOpenChat(client = fakeClient()) {
  mocks.createAgentWorkspacesClient.mockReturnValue(client)
  const { wrapper, router } = await mountAgentsMode('/workspaces/web-app')
  await startChat(wrapper)
  return { wrapper, router, client }
}

function setHidden(hidden: boolean): void {
  Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden })
  Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => (hidden ? 'hidden' : 'visible') })
  document.dispatchEvent(new Event('visibilitychange'))
}

describe('AgentsMode', () => {
  beforeEach(() => {
    xterm.FakeTerminal.instances = []
    kitty.installed.length = 0
    wailsEvents.handlers = []
    globalThis.ResizeObserver = FakeResizeObserver as unknown as typeof ResizeObserver
    mocks.Available.mockResolvedValue({ available: true, reason: '' })
    mocks.Endpoint.mockResolvedValue({ httpBaseURL: 'http://127.0.0.1:1', wsURL: 'ws://127.0.0.1:1/s', token: 'test' })
    mocks.getAgentsEndpoint.mockResolvedValue({
      httpBaseURL: 'http://127.0.0.1:1',
      wsURL: 'ws://127.0.0.1:1/s',
      token: 'test',
    })
    mocks.createAgentWorkspacesClient.mockReturnValue(fakeClient())
    mocks.loadTerminalFaces.mockResolvedValue(undefined)
    mocks.SessionLaunchOptions.mockResolvedValue({
      repositories: [],
      defaultRepository: '',
      workspaces: [{ dir: 'web-app', name: 'Web App', supportsPrompt: true }],
      agents: [],
      defaultAgent: '',
    })
    mocks.FailedSessionDraft.mockResolvedValue(null)
    resetNewSessionForTests()
  })

  // #307: a manifest written before packages enumerates skill slugs, and
  // "Missing skill packages: hive-flows" reads as a failed install of the
  // skills that were in fact installed — by the package sitting in the same
  // list. The banner has to name what the entry is and which package carries
  // it, and keep a genuine typo as its own separate report.
  it('separates an enabled name that is a skill from one that matches nothing', async () => {
    const client = fakeClient()
    client.openWorkspace = vi.fn((_dir: string) =>
      Promise.resolve({
        workspace: workspaceRows[0],
        sessions: [],
        missingMcps: [],
        missingPackages: [
          { name: 'hive-flows', skill: true, selectedBy: ['hive'] },
          { name: 'ghost', skill: false, selectedBy: [] },
        ] as MissingSkillPackage[],
      }),
    )
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    const { wrapper } = await mountAgentsMode('/workspaces/web-app')

    const skills = wrapper.find('[data-testid="agents-missing-skills"]')
    expect(skills.exists()).toBe(true)
    expect(skills.text()).toContain('hive-flows is a skill, not a package')
    expect(skills.text()).toContain('the hive package selects it')

    const packages = wrapper.find('[data-testid="agents-missing-packages"]')
    expect(packages.exists()).toBe(true)
    expect(packages.text()).toBe('Missing skill packages: ghost')
  })

  it('parks the activity poll while the window is hidden and polls again when it shows', async () => {
    const client = fakeClient()
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    try {
      await mountAgentsMode()
      await vi.advanceTimersByTimeAsync(2000)
      const polled = client.activity.mock.calls.length
      expect(polled).toBeGreaterThan(0)

      setHidden(true)
      await flushPromises()
      await vi.advanceTimersByTimeAsync(10_000)
      expect(client.activity).toHaveBeenCalledTimes(polled)

      setHidden(false)
      await flushPromises()
      expect(client.activity).toHaveBeenCalledTimes(polled + 1)
    } finally {
      vi.useRealTimers()
      setHidden(false)
    }
  })

  it('keeps the same root and sidebar elements across an active toggle', async () => {
    const { wrapper } = await mountAgentsMode()

    const rootBefore = wrapper.find('[data-testid="agents-mode"]').element
    const sidebarBefore = wrapper.find('[data-testid="agents-workspace-sidebar"]').element

    await wrapper.setProps({ active: false })
    await flushPromises()
    await wrapper.setProps({ active: true })
    await flushPromises()

    expect(wrapper.find('[data-testid="agents-mode"]').element).toBe(rootBefore)
    expect(wrapper.find('[data-testid="agents-workspace-sidebar"]').element).toBe(sidebarBefore)
  })

  it('drops the sidebar on the collapse prop and rebuilds it on the way back', async () => {
    const { wrapper } = await mountAgentsMode()
    expect(wrapper.find('[data-testid="agents-workspace-sidebar"]').exists()).toBe(true)

    await wrapper.setProps({ sidebarCollapsed: true })
    await flushPromises()
    expect(wrapper.find('[data-testid="agents-workspace-sidebar"]').exists()).toBe(false)

    await wrapper.setProps({ sidebarCollapsed: false })
    await flushPromises()
    expect(wrapper.find('[data-testid="agents-workspace-sidebar"]').exists()).toBe(true)
  })

  it('reports the unavailable reason and offers a retry when ptyterm is unavailable', async () => {
    mocks.Available.mockResolvedValue({
      available: false,
      reason: 'agent workspaces need macOS or Linux and a desktop build.',
    })
    const { wrapper } = await mountAgentsMode()

    expect(wrapper.find('[data-testid="agents-unavailable"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="agents-unavailable-reason"]').text()).toBe(
      'agent workspaces need macOS or Linux and a desktop build.',
    )
    expect(wrapper.find('[data-testid="agents-workspace-sidebar"]').exists()).toBe(false)
  })

  it("shows the open chat's workspace actions in the tab row", async () => {
    mocks.createAgentWorkspacesClient.mockReturnValue(fakeClient())
    const { wrapper } = await mountAgentsMode('/workspaces/web-app')
    expect(wrapper.find('[data-testid="agents-pane-statusbar"]').exists()).toBe(false)

    await startChat(wrapper)

    expect(wrapper.find('[data-testid="agents-pane-statusbar"]').exists()).toBe(true)
    expect(tooltipFor(wrapper, 'agents-pane-statusbar-open-editor')).toBe('Open in Zed')
  })

  it("routes the bar actions at the open chat's workspace directory", async () => {
    const { wrapper, client } = await mountWithOpenChat()

    await wrapper.get('[data-testid="agents-pane-statusbar-open-editor"]').trigger('click')
    await wrapper.get('[data-testid="agents-pane-statusbar-reveal"]').trigger('click')

    expect(client.openWorkspaceInEditor).toHaveBeenCalledWith('web-app')
    expect(client.revealWorkspace).toHaveBeenCalledWith('web-app')
  })

  // The open chat need not belong to the focused workspace: moving the focus
  // filter must not repoint the actions at the newly focused one.
  it("keeps the actions on the open chat's workspace when the focus filter moves", async () => {
    const { wrapper, router, client } = await mountWithOpenChat()

    await router.push({ name: 'agents', params: { workspace: 'api' } })
    await flushPromises()
    await wrapper.get('[data-testid="agents-pane-statusbar-reveal"]').trigger('click')

    expect(client.revealWorkspace).toHaveBeenCalledWith('web-app')
  })

  it('offers no editor action when no editor is configured', async () => {
    const { wrapper } = await mountWithOpenChat(fakeClient({ command: '', title: '' }))

    expect(wrapper.find('[data-testid="agents-pane-statusbar-open-editor"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="agents-pane-statusbar-reveal"]').exists()).toBe(true)
  })

  it('names the open chat in the route and clears it when the chat closes', async () => {
    const { wrapper, router, client } = await mountWithOpenChat()
    expect(router.currentRoute.value.query.chat).toBe('7')

    wrapper.findComponent(AgentsSidebar).vm.$emit('close-session', { ...chatRow })
    await flushPromises()

    expect(client.closeSession).toHaveBeenCalledWith('7')
    expect(router.currentRoute.value.query.chat).toBeUndefined()
  })

  it('adds an existing workspace from a chosen directory and opens it', async () => {
    const client = fakeClient()
    const added = { ...workspaceRows[0], dir: 'hive~0a1b2c3d', name: 'Shared', path: '/code/repo/hive', external: true }
    const addExternalWorkspace = vi.fn().mockResolvedValue(added)
    mocks.createAgentWorkspacesClient.mockReturnValue({ ...client, addExternalWorkspace })
    mocks.ChooseDirectory.mockResolvedValue('/code/repo/hive')
    const { wrapper, router } = await mountAgentsMode()

    wrapper.findComponent(AgentsSidebar).vm.$emit('add-external-workspace')
    await flushPromises()

    expect(addExternalWorkspace).toHaveBeenCalledWith('/code/repo/hive')
    expect(router.currentRoute.value.params.workspace).toBe('hive~0a1b2c3d')
  })

  it('reports a directory that could not be added and stays where it was', async () => {
    const client = fakeClient()
    const addExternalWorkspace = vi.fn().mockRejectedValue(new Error('/code/repo has no agent-workspace.yaml'))
    mocks.createAgentWorkspacesClient.mockReturnValue({ ...client, addExternalWorkspace })
    mocks.ChooseDirectory.mockResolvedValue('/code/repo')
    const { wrapper, router } = await mountAgentsMode()
    const before = router.currentRoute.value.fullPath

    wrapper.findComponent(AgentsSidebar).vm.$emit('add-external-workspace')
    await flushPromises()

    const toast = useToasts().toasts.value.at(-1)
    expect(toast?.message).toBe('The workspace could not be added')
    expect(toast?.body).toContain('has no agent-workspace.yaml')
    expect(toast?.severity).toBe('error')
    expect(router.currentRoute.value.fullPath).toBe(before)
  })

  it('adds nothing when the directory picker is cancelled', async () => {
    const client = fakeClient()
    const addExternalWorkspace = vi.fn()
    mocks.createAgentWorkspacesClient.mockReturnValue({ ...client, addExternalWorkspace })
    mocks.ChooseDirectory.mockResolvedValue('')
    const { wrapper } = await mountAgentsMode()

    wrapper.findComponent(AgentsSidebar).vm.$emit('add-external-workspace')
    await flushPromises()

    expect(addExternalWorkspace).not.toHaveBeenCalled()
  })

  it('carries the open chat across a focus switch', async () => {
    const { wrapper, router } = await mountWithOpenChat()

    wrapper.findComponent(AgentsSidebar).vm.$emit('select-workspace', 'api')
    await flushPromises()

    expect(router.currentRoute.value.params.workspace).toBe('api')
    expect(router.currentRoute.value.query.chat).toBe('7')
  })

  // The reload path: the hash preserved the route, the pane starts idle, and
  // the routed chat's tmux session is still running — so it reattaches.
  it('reattaches the routed chat when its tmux session is live', async () => {
    const client = fakeClient()
    client.allSessions.mockResolvedValue([chatRow])
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    const { wrapper } = await mountAgentsMode('/workspaces/web-app?chat=7')

    expect(client.resumeSession).toHaveBeenCalledWith({ id: '7' })
    await wrapper.get('[data-testid="agents-pane-statusbar-reveal"]').trigger('click')
    expect(client.revealWorkspace).toHaveBeenCalledWith('web-app')
  })

  it('reattaches and canonicalizes a routed chat that still uses its legacy numeric ID', async () => {
    const id = '0199bd92-cc5f-7c61-9185-7423813c9c12'
    const migrated = { ...chatRow, id, legacyId: '7' }
    const client = fakeClient()
    client.allSessions.mockResolvedValue([migrated])
    client.resumeSession.mockResolvedValue({ ...migrated, windowId: 'w7', cols: 80, rows: 24, resumeAttempted: true })
    mocks.createAgentWorkspacesClient.mockReturnValue(client)

    const { router } = await mountAgentsMode('/workspaces/web-app?chat=7')

    expect(client.resumeSession).toHaveBeenCalledWith({ id })
    expect(router.currentRoute.value.query.chat).toBe(id)
  })

  // ResumeSession relaunches a dead session, and a relaunch must stay a
  // deliberate click — the routed chat is dropped, never resumed blind.
  it('drops the routed chat instead of relaunching it when its session is dead', async () => {
    const client = fakeClient()
    client.allSessions.mockResolvedValue([{ ...chatRow, terminalId: '' }])
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    const { wrapper, router } = await mountAgentsMode('/workspaces/web-app?chat=7')

    expect(client.resumeSession).not.toHaveBeenCalled()
    expect(router.currentRoute.value.query.chat).toBeUndefined()
    expect(wrapper.find('[data-testid="agents-pane-empty"]').exists()).toBe(true)
  })

  it('spins the reload button instead of showing placeholder text until the workspaces load', async () => {
    const client = fakeClient()
    client.workspaces.mockReturnValue(new Promise(() => {}))
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    const { wrapper } = await mountAgentsMode()
    const sidebar = wrapper.get('[data-testid="agents-workspace-sidebar"]')

    expect(sidebar.get('[data-testid="agents-sidebar-reload"]').attributes('disabled')).toBeDefined()
    expect(sidebar.text()).not.toContain('Loading')
    expect(sidebar.find('[data-testid="agents-sidebar-workspaces-empty"]').exists()).toBe(false)
  })

  it('holds the opening pane and its workspace actions while a routed chat resolves', async () => {
    const client = fakeClient()
    client.allSessions.mockReturnValue(new Promise(() => {}))
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    const { wrapper } = await mountAgentsMode('/workspaces/web-app?chat=7')

    expect(wrapper.find('[data-testid="agents-pane-empty"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="agents-pane-opening"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="agents-pane-statusbar"]').exists()).toBe(true)
  })

  // A route naming another chat is a request to switch, whatever the pane is
  // holding: the live pane is torn down and the named chat attached.
  it('switches the live pane to another routed chat when that one is live', async () => {
    const client = fakeClient()
    const other = { ...chatRow, id: '9', name: 'Second', terminalId: 'agentws-9' }
    client.allSessions.mockResolvedValue([other])
    client.resumeSession.mockResolvedValue({ ...other, windowId: 'w9', cols: 80, rows: 24, resumeAttempted: true })
    const { router } = await mountWithOpenChat(client)

    await router.push({ name: 'agents', params: { workspace: 'web-app' }, query: { chat: '9', doc: '1' } })
    await flushPromises()

    expect(client.resumeSession).toHaveBeenCalledWith({ id: '9' })
    expect(router.currentRoute.value.query.chat).toBe('9')
  })

  it('clears a routed chat that ended while another mode was showing', async () => {
    const client = fakeClient()
    client.allSessions.mockResolvedValue([{ ...chatRow, terminalId: '' }])
    const { wrapper, router } = await mountWithOpenChat(client)
    const chatPath = router.currentRoute.value.fullPath
    expect(router.currentRoute.value.query.chat).toBe('7')

    await router.push({ name: 'feed' })
    await wrapper.setProps({ active: false })
    openedSocket(client).onmessage?.({ data: lifecycleFrame({ kind: 'exited', windowId: 'w1', message: '' }) })
    await flushPromises()

    await router.push(chatPath)
    await wrapper.setProps({ active: true })
    await flushPromises()

    expect(wrapper.find('[data-testid="agents-pane-opening"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="agents-pane-empty"]').exists()).toBe(true)
    expect(router.currentRoute.value.query.chat).toBeUndefined()
  })

  it('waits for a re-entry to paint before it reloads what the sidebar shows', async () => {
    const client = fakeClient()
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    const { wrapper } = await mountAgentsMode('/workspaces')
    await wrapper.setProps({ active: false })
    await flushPromises()
    client.allSessions.mockClear()
    client.activity.mockClear()
    client.workspaces.mockClear()

    await wrapper.setProps({ active: true })
    await Promise.resolve()
    await Promise.resolve()
    expect(client.allSessions).not.toHaveBeenCalled()
    expect(client.activity).not.toHaveBeenCalled()
    expect(client.workspaces).not.toHaveBeenCalled()

    await vi.waitFor(() => expect(client.allSessions).toHaveBeenCalled())
    expect(client.activity).toHaveBeenCalled()
    expect(client.workspaces).toHaveBeenCalled()
  })

  describe('swapping one chat for another', () => {
    const other = { ...chatRow, id: '9', name: 'Second', terminalId: 'agentws-9' }

    async function openSecondChat(client = fakeClient()) {
      client.allSessions.mockResolvedValue([other])
      client.resumeSession.mockResolvedValue({
        ...other,
        windowId: 'w9',
        paneId: '%9',
        cols: 80,
        rows: 24,
        resumeAttempted: true,
      })
      const { wrapper, router } = await mountWithOpenChat(client)
      const outgoing = xterm.FakeTerminal.instances.at(-1)!
      outgoing.element = document.createElement('div')
      return {
        wrapper,
        client,
        outgoing,
        swap: async () => {
          await router.push({ name: 'agents', params: { workspace: 'web-app' }, query: { chat: '9' } })
          await flushPromises()
        },
      }
    }

    afterEach(() => vi.useRealTimers())

    it('holds the outgoing chat until the incoming one has drawn', async () => {
      const { wrapper, client, outgoing, swap } = await openSecondChat()
      await swap()
      // The held terminal pins itself with inset: 0, which has to resolve against
      // this box and not the padded one around it, or the chat shifts.
      expect(wrapper.get('[data-testid="agents-session-pane"] > div').classes()).toContain('relative')
      expect(outgoing.dispose).not.toHaveBeenCalled()

      openedSocket(client).onmessage?.({ data: outputFrame('w9', '%9', 'hello') })
      expect(outgoing.dispose).not.toHaveBeenCalled()
      xterm.FakeTerminal.instances.at(-1)!.renderHandler?.()

      expect(outgoing.dispose).toHaveBeenCalled()
    })

    it('stops holding at the cap when the incoming chat draws nothing', async () => {
      const { outgoing, swap } = await openSecondChat()
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
      await swap()
      await vi.advanceTimersByTimeAsync(299)
      expect(outgoing.dispose).not.toHaveBeenCalled()

      await vi.advanceTimersByTimeAsync(1)
      expect(outgoing.dispose).toHaveBeenCalled()
    })

    it('shows no opening indicator over a held chat, and shows it once the hold ends', async () => {
      const client = fakeClient()
      const { wrapper, swap } = await openSecondChat(client)
      client.resumeSession.mockReturnValue(new Promise(() => {}))
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
      await swap()
      expect(wrapper.find('[data-testid="agents-pane-opening"]').exists()).toBe(false)

      await vi.advanceTimersByTimeAsync(300)
      expect(wrapper.find('[data-testid="agents-pane-opening"]').exists()).toBe(true)
    })

    it('sends nothing from the held chat to the incoming one', async () => {
      const { client, outgoing, swap } = await openSecondChat()
      await swap()
      const socket = openedSocket(client)

      outgoing.dataHandler?.('\x1b[<0;1;1M')
      expect(socket.sent).toHaveLength(0)

      xterm.FakeTerminal.instances.at(-1)!.dataHandler?.('a')
      expect(socket.sent).toHaveLength(1)
    })
  })

  // A route naming a chat that cannot be attached leaves the live one alone:
  // clearing ?chat here would drop ?doc too, and the live chat's Drive tab
  // would never open.
  it('keeps the live chat in the route when the routed chat is dead', async () => {
    const client = fakeClient()
    client.allSessions.mockResolvedValue([{ ...chatRow, id: '9', name: 'Second', terminalId: '' }])
    const { wrapper, router } = await mountWithOpenChat(client)

    await router.push({ name: 'agents', params: { workspace: 'web-app' }, query: { chat: '9', doc: '1' } })
    await flushPromises()

    expect(client.resumeSession).not.toHaveBeenCalled()
    expect(router.currentRoute.value.query.chat).toBe('7')
    expect(router.currentRoute.value.query.doc).toBeUndefined()
    expect(wrapper.find('[data-testid="panel-view-docs"]').exists()).toBe(true)
  })

  // Clicking the row already open in the pane must not tear it down and
  // re-resume it (#433).
  it('does nothing when the sidebar selects the session already open in the pane', async () => {
    const { wrapper, client } = await mountWithOpenChat()

    wrapper.findComponent(AgentsSidebar).vm.$emit('select-session', { ...chatRow })
    await flushPromises()

    expect(client.resumeSession).not.toHaveBeenCalled()
  })

  // A launch that lands while an editable field holds focus must not steal it
  // -- the sidebar's inline rename opens on a double click whose first click
  // is what started this very launch (#434 follow-up).
  it('does not steal focus from an editable field a launch resolves under', async () => {
    const client = fakeClient()
    const other = { ...chatRow, id: '9', name: 'Second', terminalId: 'agentws-9' }
    let resolveResume: ((session: typeof other) => void) | undefined
    client.resumeSession.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveResume = resolve
        }),
    )
    const { wrapper } = await mountWithOpenChat(client)

    const field = document.createElement('input')
    document.body.appendChild(field)
    field.focus()
    expect(document.activeElement).toBe(field)

    wrapper.findComponent(AgentsSidebar).vm.$emit('select-session', other)
    await flushPromises()
    resolveResume?.({ ...other, windowId: 'w9', cols: 80, rows: 24, resumeAttempted: true })
    await flushPromises()

    const created = xterm.FakeTerminal.instances.at(-1)!
    expect(created.focus).not.toHaveBeenCalled()
    field.remove()
  })

  it("focuses the picked chat's workspace", async () => {
    const client = fakeClient()
    const other = { ...chatRow, id: '9', workspace: 'docs', name: 'Second', terminalId: 'agentws-9' }
    client.resumeSession.mockResolvedValue({ ...other, windowId: 'w9', cols: 80, rows: 24, resumeAttempted: true })
    const { wrapper, router } = await mountWithOpenChat(client)

    wrapper.findComponent(AgentsSidebar).vm.$emit('select-session', other)
    await flushPromises()

    expect(router.currentRoute.value.params.workspace).toBe('docs')
    expect(router.currentRoute.value.query.chat).toBe('9')
  })

  it('focuses the newly attached pane when nothing editable holds focus', async () => {
    const client = fakeClient()
    const other = { ...chatRow, id: '9', name: 'Second', terminalId: 'agentws-9' }
    client.resumeSession.mockResolvedValue({ ...other, windowId: 'w9', cols: 80, rows: 24, resumeAttempted: true })
    const { wrapper } = await mountWithOpenChat(client)

    wrapper.findComponent(AgentsSidebar).vm.$emit('select-session', other)
    await flushPromises()

    const created = xterm.FakeTerminal.instances.at(-1)!
    expect(created.focus).toHaveBeenCalled()
  })

  it('hands the keyboard back to the open chat when Chats shows again', async () => {
    const { wrapper } = await mountWithOpenChat(fakeClient())
    const term = xterm.FakeTerminal.instances.at(-1)!
    await wrapper.setProps({ active: false })
    await flushPromises()
    // The control that switched modes, or the palette's input, holds it on the way back.
    const palette = document.createElement('input')
    document.body.append(palette)
    palette.focus()
    term.focus.mockClear()

    await wrapper.setProps({ active: true })
    await flushPromises()

    expect(term.focus).toHaveBeenCalled()
    palette.remove()
  })

  it('leaves the keyboard in a field of Chats when Chats shows again', async () => {
    const { wrapper } = await mountWithOpenChat(fakeClient())
    document.body.append(wrapper.element)
    const term = xterm.FakeTerminal.instances.at(-1)!
    await wrapper.setProps({ active: false })
    await flushPromises()
    const filter = document.createElement('input')
    wrapper.element.append(filter)
    filter.focus()
    term.focus.mockClear()

    await wrapper.setProps({ active: true })
    await flushPromises()

    expect(term.focus).not.toHaveBeenCalled()
    wrapper.element.remove()
  })

  // Parity with the Code view's pill (#469): a chat that keeps streaming while
  // the viewport is scrolled up has to offer the way back.
  it('offers a way back to the live tail while the chat pane is scrolled up', async () => {
    const { wrapper } = await mountWithOpenChat()
    expect(wrapper.find('[data-testid="agents-scroll-to-bottom"]').exists()).toBe(false)

    const created = xterm.FakeTerminal.instances.at(-1)!
    created.buffer.active.baseY = 200
    created.buffer.active.viewportY = 100
    created.scrollHandler?.()
    await flushPromises()

    await wrapper.get('[data-testid="agents-scroll-to-bottom"]').trigger('click')
    expect(created.scrollToBottom).toHaveBeenCalled()

    created.buffer.active.viewportY = 200
    created.scrollHandler?.()
    await flushPromises()
    expect(wrapper.find('[data-testid="agents-scroll-to-bottom"]').exists()).toBe(false)
  })

  it('leaves the pill alone for a nudge inside the tail slack', async () => {
    const { wrapper } = await mountWithOpenChat()

    const created = xterm.FakeTerminal.instances.at(-1)!
    created.buffer.active.baseY = 200
    created.buffer.active.viewportY = 196
    created.scrollHandler?.()
    await flushPromises()

    expect(wrapper.find('[data-testid="agents-scroll-to-bottom"]').exists()).toBe(false)
  })

  // The pane is torn down on the way out, so a chat reopened at the tail must
  // not inherit the last one's pill.
  it('clears the pill when the pane goes back to the zero state', async () => {
    const { wrapper, client } = await mountWithOpenChat()

    const created = xterm.FakeTerminal.instances.at(-1)!
    created.buffer.active.baseY = 200
    created.buffer.active.viewportY = 100
    created.scrollHandler?.()
    await flushPromises()
    expect(wrapper.find('[data-testid="agents-scroll-to-bottom"]').exists()).toBe(true)

    openedSocket(client).onclose?.()
    await flushPromises()

    expect(wrapper.find('[data-testid="agents-scroll-to-bottom"]').exists()).toBe(false)
  })

  it('runs pane output through the Kitty graphics filter', async () => {
    const { client } = await mountWithOpenChat()

    openedSocket(client).onmessage?.({ data: outputFrame('w1', '%1', 'hello') })

    const written = kitty.installed[0].filter.rewrite.mock.calls[0][0] as Uint8Array
    expect(new TextDecoder().decode(written)).toBe('hello')
    expect(xterm.FakeTerminal.instances.at(-1)!.write).toHaveBeenCalledWith(written)
  })

  // A degraded frame names no window, and the repaint behind it replaces the
  // stream the images were placed from.
  it('drops Kitty images on a degraded stream and keeps the chat open', async () => {
    const { wrapper, client } = await mountWithOpenChat()

    openedSocket(client).onmessage?.({ data: lifecycleFrame({ kind: 'degraded', windowId: '', message: 'overflow' }) })
    await flushPromises()

    expect(kitty.installed[0].filter.reset).toHaveBeenCalled()
    expect(kitty.installed[0].clear).toHaveBeenCalled()
    expect(kitty.installed[0].dispose).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="agents-pane-statusbar"]').exists()).toBe(true)
  })

  it('frames keystrokes for the pane the launch named', async () => {
    const { client } = await mountWithOpenChat()
    const socket = openedSocket(client)

    typeInPane('x')

    expect(socket.sent.map((frame) => Array.from(frame))).toEqual([[0x10, 2, 0x25, 0x31, 0x78]])
  })

  it('forwards Shift+Enter to the pane as a CSI u modified-enter', async () => {
    const { client } = await mountWithOpenChat()
    const socket = openedSocket(client)

    expect(xterm.FakeTerminal.instances.at(-1)!.press({ key: 'Enter', shiftKey: true })).toBe(false)

    expect(socket.sent.map((frame) => Array.from(frame))).toEqual([inputFrame('%1', '\x1b[13;2u')])
  })

  // Stream window events override a stale active pane from the launch response.
  it('re-points input at the active pane a window event names', async () => {
    const { client } = await mountWithOpenChat()
    const socket = openedSocket(client)

    socket.onmessage?.({
      data: windowFrame({ kind: 'active-changed', windowId: 'w1', activePane: '%5', width: 80, height: 24 }),
    })
    typeInPane('x')

    expect(Array.from(socket.sent.at(-1)!)).toEqual(inputFrame('%5', 'x'))
  })

  // Resume returns no pane ID, so input waits for the stream to name one.
  it('drops input on a resumed chat until a window event names its pane', async () => {
    const client = fakeClient()
    client.allSessions.mockResolvedValue([chatRow])
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    await mountAgentsMode('/workspaces/web-app?chat=7')
    const socket = openedSocket(client)

    typeInPane('x')
    expect(socket.sent).toEqual([])

    socket.onmessage?.({
      data: windowFrame({ kind: 'layout-changed', windowId: 'w1', activePane: '%3', width: 80, height: 24 }),
    })
    typeInPane('x')
    expect(socket.sent.map((frame) => Array.from(frame))).toEqual([inputFrame('%3', 'x')])
  })

  // A failed attach sets openSessionId optimistically but leaves paneStatus
  // 'idle', so the guard must key on the pair — openSessionId alone would
  // make a retry click on the same row a no-op too.
  it('still resumes the session on a retry click after a failed attach left it idle', async () => {
    const client = fakeClient()
    client.startSession.mockResolvedValue({
      id: '7',
      workspace: 'web-app',
      name: 'New Chat',
      agent: 'claude',
      lastOpenedAt: 0,
      terminalId: '',
      windowId: '',
      paneId: '',
      cols: 0,
      rows: 0,
      resumeAttempted: false,
      notice: 'boom',
    })
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    const { wrapper } = await mountAgentsMode('/workspaces/web-app')
    await startChat(wrapper)

    wrapper.findComponent(AgentsSidebar).vm.$emit('select-session', { ...chatRow })
    await flushPromises()

    expect(client.resumeSession).toHaveBeenCalledWith({ id: '7' })
  })

  // A schedule firing at 09:00 starts a chat nobody clicked for: the tree
  // learns about it from the wake-up, not from the next user action.
  it('reloads the chat list when a schedule reports a change', async () => {
    const { client } = await mountWithOpenChat()
    const before = client.allSessions.mock.calls.length

    wailsEvents.fire('schedules:updated', 'web-app')
    await flushPromises()

    expect(client.allSessions.mock.calls.length).toBeGreaterThan(before)
  })

  it('reports a failed open/reveal in the bar instead of dropping it', async () => {
    const { wrapper, client } = await mountWithOpenChat()
    client.revealWorkspace.mockRejectedValue(new Error('the directory is gone'))

    await wrapper.get('[data-testid="agents-pane-statusbar-reveal"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-testid="agents-pane-statusbar-error"]').text()).toBe('the directory is gone')
  })

  // A session that dies before the attach answers 200 with no terminalId and
  // the reason in its notice. The listing carries no notice, so this response
  // is the only place it exists — dropping it made a failed launch look like a
  // click that did nothing.
  it('reports the launch notice when a session exits before it can be attached', async () => {
    const client = fakeClient()
    client.startSession.mockResolvedValue({
      id: '7',
      workspace: 'web-app',
      name: 'New Chat',
      agent: 'claude',
      lastOpenedAt: 0,
      terminalId: '',
      windowId: '',
      paneId: '',
      cols: 0,
      rows: 0,
      resumeAttempted: true,
      notice: 'the session exited immediately; check that the agent CLI is installed and on PATH',
    })
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    const { wrapper } = await mountAgentsMode('/workspaces/web-app')

    await startChat(wrapper)

    expect(wrapper.get('[data-testid="agents-pane-error"]').text()).toBe(
      'the session exited immediately; check that the agent CLI is installed and on PATH',
    )
  })

  // The idle pane is a zero state, not a form: it explains itself and hands
  // the new-chat gesture to the same dialog the sidebar's + opens.
  it('offers the new session dialog on Chats from the idle pane', async () => {
    const { wrapper } = await mountAgentsMode('/workspaces/web-app')
    expect(wrapper.find('[data-testid="agents-pane-empty"]').exists()).toBe(true)
    const newSession = useNewSession()
    expect(newSession.open.value).toBe(false)

    await wrapper.get('[data-testid="agents-new-session-open"]').trigger('click')
    await flushPromises()

    expect(newSession.open.value).toBe(true)
    expect(newSession.initialTarget.value).toBe('workspace')
    expect(newSession.initial.value.workspace).toBe('web-app')
  })

  // The + is a dialog opener, not a launch: nothing starts until the dialog
  // submits, and what it submits starts in the pane, not as a background job.
  it('starts the chat the dialog names in the pane', async () => {
    const client = fakeClient()
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    const { wrapper } = await mountAgentsMode('/workspaces/web-app')

    wrapper.findComponent(AgentsSidebar).vm.$emit('request-new-session')
    await flushPromises()
    expect(client.startSession).not.toHaveBeenCalled()

    const newSession = useNewSession()
    await newSession.submit({ workspace: 'api', name: 'Ship it', prompt: 'Fix the build' })
    await flushPromises()

    expect(client.startSession).toHaveBeenCalledWith(
      expect.objectContaining({ workspace: 'api', name: 'Ship it', prompt: 'Fix the build' }),
    )
    expect(mocks.CreateSession).not.toHaveBeenCalled()
    expect(newSession.open.value).toBe(false)
  })

  // The terminal's element is placed by position, never moved: opening and
  // closing the Drive tab beside it must keep xterm's screen.
  it('opens the open chat’s Drive tab from outside the mode, and offers no Diff', async () => {
    const { wrapper } = await mountWithOpenChat()
    const host = useSessionTabHost()
    expect(host.views.value).toEqual(['docs', 'tasks'])

    host.open('diff')
    host.open('docs')
    await flushPromises()
    expect(wrapper.find('[data-testid="panel-view-docs"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="panel-view-diff"]').exists()).toBe(false)
  })

  it('opens the Tasks view in a chat, which then takes the bare keys', async () => {
    const { wrapper } = await mountWithOpenChat()

    wrapper.findComponent(ChatTabAdd).vm.$emit('view', 'tasks')
    await flushPromises()

    expect(wrapper.find('[data-testid="panel-view-tasks"]').exists()).toBe(true)
    expect(wrapper.findComponent(TasksView).props('embedded')).toBe(true)
    expect(useViewKeys().owned.value).toBe(true)
  })

  it('keeps the terminal pane element across a Drive tab opening and closing', async () => {
    const { wrapper, router } = await mountWithOpenChat()
    const paneBefore = wrapper.find('[data-testid="agents-session-pane"]').element

    await setDoc(router, '1')
    expect(router.currentRoute.value.query.doc).toBeUndefined()
    expect(wrapper.find('[data-testid="panel-view-docs"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="agents-session-pane"]').element).toBe(paneBefore)

    await wrapper.get('[data-testid="panel-tab-close-docs"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="panel-view-docs"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="agents-session-pane"]').element).toBe(paneBefore)
  })

  // ?doc names a view of the open chat, so with no chat open it opens
  // nothing, and closing the chat takes the query along.
  it('has no Drive tab without an open chat, and drops ?doc with the chat', async () => {
    const { wrapper: idle } = await mountAgentsMode('/workspaces/web-app?doc=1')
    expect(idle.find('[data-testid="panel-view-docs"]').exists()).toBe(false)

    const { wrapper, router } = await mountWithOpenChat()
    wrapper.findComponent(AgentsSidebar).vm.$emit('close-session', { ...chatRow })
    await flushPromises()
    await setDoc(router, '1')

    expect(wrapper.find('[data-testid="panel-view-docs"]').exists()).toBe(false)
    expect(router.currentRoute.value.query.chat).toBeUndefined()
  })

  // An agent's layout verbs arrive as session:layout. Only the open chat's ask is
  // honored -- an agent must never drag the user away from another chat. An
  // agent's tab arrives behind the terminal unless it asks to sit beside it.
  it('opens and closes the Drive tab on session:layout for the open chat only', async () => {
    const { wrapper } = await mountWithOpenChat()

    wailsEvents.fire('session:layout', { session: '99', verb: 'open', view: 'drive', path: '', placement: 'behind' })
    await flushPromises()
    expect(wrapper.find('[data-testid="panel-view-docs"]').exists()).toBe(false)

    wailsEvents.fire('session:layout', {
      session: '7',
      verb: 'open',
      view: 'drive',
      path: 'plans/x.md',
      placement: 'behind',
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="panel-view-docs"]').exists()).toBe(true)

    wailsEvents.fire('session:layout', { session: '7', verb: 'close', view: 'drive', path: '', placement: 'behind' })
    await flushPromises()
    expect(wrapper.find('[data-testid="panel-view-docs"]').exists()).toBe(false)
  })

  it('shows the Drive tab beside the terminal when the agent asks for it, and ignores a Diff tab', async () => {
    const { wrapper } = await mountWithOpenChat()

    wailsEvents.fire('session:layout', { session: '7', verb: 'open', view: 'diff', path: '', placement: 'beside' })
    await flushPromises()
    expect(wrapper.findAll('section[data-panel]')).toHaveLength(1)

    wailsEvents.fire('session:layout', { session: '7', verb: 'open', view: 'drive', path: '', placement: 'beside' })
    await flushPromises()
    expect(wrapper.findAll('section[data-panel]')).toHaveLength(2)
    expect(wrapper.find('[data-testid="panel-view-docs"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="agents-session-pane"]').attributes('style') ?? '').not.toContain('display: none')
  })

  it("moves the Drive tab beside the chat's terminal when the agent asks for it", async () => {
    const { wrapper } = await mountWithOpenChat()
    wailsEvents.fire('session:layout', { session: '7', verb: 'open', view: 'drive', path: '', placement: 'behind' })
    await flushPromises()
    expect(wrapper.findAll('section[data-panel]')).toHaveLength(1)

    wailsEvents.fire('session:layout', {
      session: '7',
      verb: 'move',
      view: 'drive',
      window: '',
      anchorView: 'terminal',
      anchorWindow: '',
      placement: 'beside',
    })
    await flushPromises()

    expect(wrapper.findAll('section[data-panel]')).toHaveLength(2)
    expect(wrapper.find('[data-testid="panel-view-docs"]').exists()).toBe(true)
  })

  it('opens the Drive tab on a ?doc link and shows the terminal again when it closes', async () => {
    const { wrapper, router } = await mountWithOpenChat()

    await setDoc(router, 'plans/x.md')
    expect(wrapper.get('[data-testid="panel-tab-docs"]').attributes('data-shown')).toBe('true')
    expect(wrapper.get('[data-testid="agents-session-pane"]').attributes('style')).toContain('display: none')

    await wrapper.get('[data-testid="panel-tab-close-docs"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="agents-session-pane"]').attributes('style') ?? '').not.toContain('display: none')
  })

  it("sees the open chat's write while the Drive tab is shown, and not behind the terminal tab", async () => {
    const { wrapper, router } = await mountWithOpenChat()
    await setDoc(router, '1')
    const write = () =>
      wailsEvents.fire('drive:updated', { space: 'workspaces/web-app', paths: ['x.md'], session: '7', hiveSession: '' })

    write()
    await flushPromises()
    expect(useDriveActivity().isUnseen('7')).toBe(false)

    await wrapper.get('[data-testid="panel-tab-window:w1"] [role="tab"]').trigger('click')
    await flushPromises()
    write()
    await flushPromises()
    expect(useDriveActivity().isUnseen('7')).toBe(true)
    expect(wrapper.find('[data-testid="panel-tab-attention-docs"]').exists()).toBe(true)

    await wrapper.get('[data-testid="panel-tab-docs"] [role="tab"]').trigger('click')
    await flushPromises()
    expect(useDriveActivity().isUnseen('7')).toBe(false)
  })

  it('names the window tab after the chat and stops the chat from its close button', async () => {
    const client = fakeClient()
    client.allSessions.mockResolvedValue([{ ...chatRow, name: 'Refactor auth' }])
    const { wrapper } = await mountWithOpenChat(client)

    expect(wrapper.get('[data-testid="panel-tab-window:w1"]').text()).toContain('Refactor auth')

    await wrapper.get('[data-testid="panel-tab-close-window:w1"]').trigger('click')
    await flushPromises()

    expect(client.closeSession).toHaveBeenCalledWith('7')
  })

  it("brings a sidebar tab row's tab to the front, and closes it from its row", async () => {
    const { wrapper } = await mountWithOpenChat()
    const layouts = useChatPanelLayouts()
    layouts.apply('7', (current) => openTab(current, viewTab('docs')))
    await nextTick()
    expect(focusedTab(layouts.layoutOf('7'))).toBe('docs')

    const sidebar = wrapper.findComponent(AgentsSidebar)
    sidebar.vm.$emit('select-tab', { ...chatRow }, 'window:w1')
    await flushPromises()
    expect(focusedTab(layouts.layoutOf('7'))).toBe('window:w1')

    const panel = panelsOf(layouts.layoutOf('7'))[0]
    sidebar.vm.$emit('close-tab', { ...chatRow }, panel.id, 'docs')
    await flushPromises()
    expect(panelsOf(layouts.layoutOf('7')).flatMap((p) => p.tabs.map((tab) => tab.id))).toEqual(['window:w1'])
  })

  it("keeps the chat's layout under the Chats key, and forgets it when the chat stops", async () => {
    const { wrapper, router } = await mountWithOpenChat()
    await setDoc(router, '1')
    await nextTick()

    expect(JSON.parse(localStorage.getItem('hive.chats.panel-layouts') ?? '{}')).toHaveProperty('7')
    expect(JSON.parse(localStorage.getItem('hive.code.panel-layouts') ?? '{}')).toEqual({})

    wrapper.findComponent(AgentsSidebar).vm.$emit('close-session', { ...chatRow })
    await flushPromises()
    await nextTick()

    expect(JSON.parse(localStorage.getItem('hive.chats.panel-layouts') ?? '{}')).not.toHaveProperty('7')
  })

  // A chat that ended outside this pane never passes through closeRow, so the
  // listing is what lets its layout go.
  it('lets go of the layout of a chat the listing no longer has, and keeps the rest', async () => {
    const stored = { '99': openTab(newPanelLayout(), viewTab('docs')), '7': openTab(newPanelLayout(), viewTab('docs')) }
    localStorage.setItem('hive.chats.panel-layouts', JSON.stringify(stored))
    const client = fakeClient()
    client.allSessions.mockResolvedValue([chatRow])

    await mountWithOpenChat(client)
    await nextTick()

    const layouts = JSON.parse(localStorage.getItem('hive.chats.panel-layouts') ?? '{}')
    expect(layouts).not.toHaveProperty('99')
    expect(layouts).toHaveProperty('7')
  })

  it('writes no layout while a launch is still answering and there is no chat to key it by', async () => {
    const client = fakeClient()
    let answer!: (session: Awaited<ReturnType<typeof client.startSession>>) => void
    const launched = client.startSession.getMockImplementation()!()
    client.startSession.mockImplementation(() => new Promise((resolve) => (answer = resolve)))
    mocks.createAgentWorkspacesClient.mockReturnValue(client)
    const { wrapper } = await mountAgentsMode('/workspaces/web-app')
    wrapper.findComponent(AgentsSidebar).vm.$emit('request-new-session')
    await flushPromises()
    void useNewSession().submit({ workspace: 'web-app', name: 'New Chat' })
    await flushPromises()
    expect(wrapper.find('[data-testid="agents-pane-opening"]').exists()).toBe(true)

    wrapper.findComponent(ChatTabAdd).vm.$emit('view', 'docs')
    await flushPromises()
    await nextTick()
    expect(Object.keys(JSON.parse(localStorage.getItem('hive.chats.panel-layouts') ?? '{}'))).not.toContain('')

    answer(await launched)
    await flushPromises()
    expect(wrapper.find('[data-testid="agents-pane-opening"]').exists()).toBe(false)
  })
})
