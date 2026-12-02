import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import bridgeSource from '../../../../../internal/app/applets/bridge.js?raw'
import { useKeybindings } from '../../../composables/useKeybindings'
import { resetStores } from '../../../stores/defineStore'
import { useApplets } from '../../../stores/useApplets'
import AppletFrame from '../AppletFrame.vue'
import { useAppletBridge, type AppletBridgeOptions, type AppletRender } from '../useAppletBridge'

// Runs the real bridge.js against the real AppletFrame, so a method name that drifts
// between the two fails here and not at runtime in a page.

const service = vi.hoisted(() => ({
  BridgeToken: vi.fn(),
  Context: vi.fn(),
  Exec: vi.fn(),
  KillSpawns: vi.fn(),
  PinChat: vi.fn(),
  ReadFile: vi.fn(),
  SaveStorage: vi.fn(),
  Spawn: vi.fn(),
  SpawnKill: vi.fn(),
  SpawnRead: vi.fn(),
  SpawnWrite: vi.fn(),
  StartChat: vi.fn(),
  WriteFile: vi.fn(),
}))

vi.mock(
  '../../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/appletsservice',
  () => service,
)

const runtime = vi.hoisted(() => ({ OpenURL: vi.fn(), SetText: vi.fn() }))

vi.mock('@wailsio/runtime', async (importOriginal) => {
  const original = await importOriginal<typeof import('@wailsio/runtime')>()
  return {
    ...original,
    Browser: { ...original.Browser, OpenURL: runtime.OpenURL },
    Clipboard: { ...original.Clipboard, SetText: runtime.SetText },
    Events: { ...original.Events, On: vi.fn(() => () => {}) },
  }
})

const render = vi.hoisted(() => vi.fn())

const mermaid = vi.hoisted(() => ({ initialize: vi.fn(), render: vi.fn() }))
vi.mock('mermaid', () => ({ default: mermaid }))

vi.mock('../../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/promptsservice', () => ({
  Render: render,
}))

const applet = { id: 'applet-builder', title: 'Pong', entry: 'index.html', revision: 1 }

interface Hive {
  exec(command: string, options?: object): Promise<unknown>
  spawn(command: string, options: object): Promise<{ write(data: string): Promise<void>; kill(): Promise<void> }>
  markdown(source: string): Promise<string>
  highlight(code: string, lang?: string): Promise<string>
  openURL(url: string): Promise<void>
  readFile(path: string): Promise<string>
  writeFile(path: string, content: string): Promise<void>
  context(): Promise<unknown>
  toast(message: string): Promise<void>
  authoringPrompt(brief: object): Promise<string>
  startChat(options: object): Promise<unknown>
  pinChat(id: string): Promise<unknown>
  unpinChat(id: string): Promise<unknown>
  close(): Promise<void>
  on(event: string, listener: (data: unknown) => void): () => void
  setCommands(rows: object[]): Promise<void>
  follow(href: string): Promise<void>
}

interface PageWindow {
  hive: Hive
  localStorage: Storage
  __hiveToken?: string
  __hiveStorage?: Record<string, string>
}

type Listener = (event: {
  source?: unknown
  data?: unknown
  key?: string
  defaultPrevented?: boolean
  target?: Element
  preventDefault?: () => void
}) => void

// Delivers as a real port does: cloned, so what cannot cross throws, and held until the far
// end listens.
class FakePort {
  other!: FakePort
  held: unknown[] = []
  private listener: ((event: { data: unknown }) => void) | null = null
  set onmessage(next: ((event: { data: unknown }) => void) | null) {
    this.listener = next
    for (const data of this.held.splice(0)) queueMicrotask(() => this.listener?.({ data }))
  }
  postMessage(message: unknown) {
    const data = structuredClone(message)
    const to = this.other
    if (to.listener) queueMicrotask(() => to.listener?.({ data }))
    else to.held.push(data)
  }
  close() {}
}

class FakeChannel {
  port1 = new FakePort()
  port2 = new FakePort()
  constructor() {
    this.port1.other = this.port2
    this.port2.other = this.port1
  }
}

function loadPage(storage: Record<string, string> = {}, top?: unknown) {
  const wrapper = mount(AppletFrame, {
    props: { applet: applet as never, sessionSlug: 'sess' },
    attachTo: document.body,
  })
  return runBridge(wrapper, storage, top)
}

// A host that passes the bridge options AppletFrame does not yet, with the surface free.
function loadHostedPage(extra: Partial<AppletBridgeOptions>, surface: AppletBridgeOptions['surface'] = () => 'popup') {
  const closed = vi.fn()
  const wrapper = mount(
    defineComponent({
      setup() {
        const frame = ref<HTMLIFrameElement | null>(null)
        useAppletBridge({
          applet: () => applet as never,
          frame,
          surface,
          sessionSlug: () => 'sess',
          onScreen: () => true,
          close: closed,
          resize: () => {},
          ...extra,
        })
        return () => h('iframe', { ref: frame })
      },
    }),
    { attachTo: document.body },
  )
  return { ...runBridge(wrapper), closed }
}

function runBridge(wrapper: ReturnType<typeof mount>, storage: Record<string, string> = {}, top?: unknown) {
  const frameWindow = (wrapper.get('iframe').element as HTMLIFrameElement).contentWindow as Window
  const listeners: Record<string, Listener[]> = {}
  const page: PageWindow = {
    __hiveToken: 'secret',
    __hiveStorage: storage,
  } as unknown as PageWindow
  const parent = {
    postMessage(data: unknown, _target: string, ports: FakePort[] = []) {
      const event = new MessageEvent('message', { data, source: frameWindow })
      Object.defineProperty(event, 'ports', { value: ports })
      window.dispatchEvent(event)
    },
  }
  const addEventListener = (type: string, listener: Listener) => {
    ;(listeners[type] ??= []).push(listener)
  }
  const pageDocument = document.implementation.createHTMLDocument('applet')
  // eslint-disable-next-line no-new-func, @typescript-eslint/no-implied-eval -- running the script a page receives is the point
  new Function('window', 'parent', 'top', 'addEventListener', 'MessageChannel', 'document', bridgeSource)(
    page,
    parent,
    top ?? parent,
    addEventListener,
    FakeChannel,
    pageDocument,
  )
  return { wrapper, page, listeners, pageRoot: pageDocument.documentElement }
}

describe('bridge.js', () => {
  afterEach(() => vi.restoreAllMocks())

  beforeEach(() => {
    // The page script runs below; fetching its iframe URL would reach a real socket.
    vi.spyOn(HTMLIFrameElement.prototype, 'src', 'set').mockImplementation(() => {})
    resetStores()
    for (const mock of Object.values(service)) mock.mockReset()
    service.BridgeToken.mockResolvedValue('secret')
    runtime.OpenURL.mockReset().mockResolvedValue(undefined)
    runtime.SetText.mockReset().mockResolvedValue(undefined)
    mermaid.render.mockReset().mockResolvedValue({ svg: '<svg class="diagram"></svg>' })
  })

  it('sends nothing to a parent that is not the top window, and rejects every call', async () => {
    const seen: unknown[] = []
    const onWindow = (event: MessageEvent) => seen.push(event.data)
    window.addEventListener('message', onWindow)
    const { wrapper, page } = loadPage({}, { someone: 'above the framing page' })
    await flushPromises()
    await expect(page.hive.exec('true')).rejects.toThrow('only in a page Hive opened')
    page.localStorage.setItem('a', '1')
    expect(page.localStorage.getItem('a')).toBe('1')
    window.removeEventListener('message', onWindow)
    expect(seen).toEqual([])
    expect(service.Exec).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('gives the page the interface text size, and the new one when it changes', async () => {
    const root = document.documentElement
    root.style.setProperty('--interface-scale', '1.1')
    root.style.fontSize = '17.6px'
    const { wrapper, pageRoot } = loadPage()
    await flushPromises()
    expect(pageRoot.style.getPropertyValue('--hv-interface-scale')).toBe('1.1')
    expect(pageRoot.style.getPropertyValue('--hv-font-size')).toBe('17.6px')

    root.style.setProperty('--interface-scale', '1.25')
    root.style.fontSize = '20px'
    await flushPromises()
    expect(pageRoot.style.getPropertyValue('--hv-interface-scale')).toBe('1.25')
    expect(pageRoot.style.getPropertyValue('--hv-font-size')).toBe('20px')

    wrapper.unmount()
    root.removeAttribute('style')
  })

  it('renders styled Markdown through the host and sends its styles only once', async () => {
    const { wrapper, page, pageRoot } = loadPage()
    const source = '# Notes\n\n**Bold** and ~~old~~\n\n- [x] Done\n\n| A | B |\n|---|---|\n| 1 | 2 |\n\n> [!TIP]\n> Tip'
    const html = await page.hive.markdown(source)
    const body = pageRoot.ownerDocument.createElement('main')
    body.innerHTML = html
    expect(body.querySelector('.hive-markdown h1')?.textContent).toBe('Notes')
    expect(body.querySelector('strong')?.textContent).toBe('Bold')
    expect(body.querySelector('s')?.textContent).toBe('old')
    expect(body.querySelector('input')?.checked).toBe(true)
    expect(body.querySelector('table')).not.toBeNull()
    expect(body.querySelector('.markdown-alert-tip')).not.toBeNull()
    const replies = vi.spyOn(FakePort.prototype, 'postMessage')
    await page.hive.markdown('Another render')
    expect(JSON.stringify(replies.mock.calls)).not.toContain('.markdown-body h1')
    const styles = pageRoot.querySelectorAll('#hive-markdown-style')
    expect(styles).toHaveLength(1)
    expect(styles[0]?.textContent).toContain('--color-text: var(--hv-text)')
    expect(styles[0]?.textContent).toContain('--color-kind-issue: var(--hv-kind-issue)')
    expect(styles[0]?.textContent).toContain('.markdown-body h1')
    wrapper.unmount()
  })

  it('highlights fenced code in the app theme, and code on its own', async () => {
    const { wrapper, page } = loadPage()
    const body = document.createElement('main')
    body.innerHTML = await page.hive.markdown('```go\nfunc main() {}\n```\n\n```nonsense\nplain\n```')
    const [go, plain] = body.querySelectorAll('.markdown-code')
    expect(go?.querySelector('pre.shiki span[style*="--shiki-app"]')).not.toBeNull()
    expect(go?.querySelector('pre')?.textContent).toBe('func main() {}')
    expect(go?.querySelector('.markdown-code-copy')).not.toBeNull()
    expect(plain?.querySelector('pre.shiki')).toBeNull()
    expect(plain?.querySelector('pre code')?.textContent).toBe('plain\n')

    body.innerHTML = await page.hive.highlight('const answer = 42', 'ts')
    expect(body.querySelector('.hive-markdown .markdown-code pre.shiki')?.textContent).toBe('const answer = 42')
    body.innerHTML = await page.hive.highlight('<b>not markup</b>')
    expect(body.querySelector('b')).toBeNull()
    expect(body.querySelector('pre code')?.textContent).toBe('<b>not markup</b>\n')
    wrapper.unmount()
  })

  it('draws Mermaid fences as diagrams, and shows the source with the error when one fails', async () => {
    const { wrapper, page } = loadPage()
    const body = document.createElement('main')
    body.innerHTML = await page.hive.markdown('Before\n\n```mermaid\nflowchart LR\nA --> B\n```\n\nAfter')
    expect(mermaid.render).toHaveBeenCalledWith(expect.any(String), 'flowchart LR\nA --> B\n')
    expect(body.querySelector('.hive-markdown-diagram svg')).not.toBeNull()
    expect(body.textContent).toMatch(/Before[\s\S]*After/)

    mermaid.render.mockRejectedValueOnce(new Error('Parse error on line 1'))
    body.innerHTML = await page.hive.markdown('```mermaid\nnot a diagram\n```')
    expect(body.querySelector('svg.diagram')).toBeNull()
    expect(body.querySelector('pre code')?.textContent).toBe('not a diagram\n')
    expect(body.querySelector('.hive-markdown-diagram-error')?.textContent).toBe(
      'Could not render Mermaid diagram: Parse error on line 1',
    )
    wrapper.unmount()
  })

  it('escapes untrusted HTML and rejects unsafe Markdown URLs', async () => {
    const { wrapper, page } = loadPage()
    const html = await page.hive.markdown('<img src=x onerror="alert(1)">\n\n[bad](javascript:alert(1))')
    const body = document.createElement('main')
    body.innerHTML = html
    expect(body.querySelector('img, script, [onerror], a')).toBeNull()
    expect(body.textContent).toContain('<img src=x onerror="alert(1)">')
    expect(await page.hive.markdown('')).toBe('<div class="markdown-body hive-markdown"></div>')
    wrapper.unmount()
  })

  it('copies Markdown code and opens safe links without navigating the frame', async () => {
    const { OpenURL: open, SetText: copy } = runtime
    const { wrapper, page, pageRoot, listeners } = loadPage()
    pageRoot.ownerDocument.body.innerHTML = await page.hive.markdown(
      '```go\nx := 1\n```\n\n[docs](https://example.com)\n\n[up](#notes)',
    )
    const click = (target: Element) => {
      const preventDefault = vi.fn()
      for (const listener of listeners.click ?? []) listener({ target, preventDefault })
      return preventDefault
    }
    const button = pageRoot.querySelector('.markdown-code-copy')!
    expect(click(button.querySelector('svg')!)).toHaveBeenCalled()
    await flushPromises()
    expect(copy).toHaveBeenCalledWith('x := 1')
    expect(button.classList.contains('is-copied')).toBe(true)
    const [docs, up] = pageRoot.querySelectorAll('a')
    expect(click(docs)).toHaveBeenCalled()
    await flushPromises()
    expect(open).toHaveBeenCalledWith('https://example.com')
    expect(click(up)).not.toHaveBeenCalled()
    docs.setAttribute('href', 'javascript:alert(1)')
    expect(click(docs)).toHaveBeenCalled()
    await flushPromises()
    expect(open).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('leaves a click the page handled itself alone', async () => {
    const { wrapper, page, pageRoot, listeners } = loadPage()
    pageRoot.ownerDocument.body.innerHTML = await page.hive.markdown('[docs](https://example.com)')
    for (const listener of listeners.click ?? []) {
      listener({ target: pageRoot.querySelector('a')!, defaultPrevented: true, preventDefault: vi.fn() })
    }
    await flushPromises()
    expect(runtime.OpenURL).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('opens http, https and mailto URLs in the browser and refuses the rest', async () => {
    const { wrapper, page } = loadPage()
    await page.hive.openURL('mailto:team@example.com')
    expect(runtime.OpenURL).toHaveBeenCalledWith('mailto:team@example.com')
    await expect(page.hive.openURL('file:///etc/passwd')).rejects.toThrow('only https, http and mailto')
    expect(runtime.OpenURL).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('tells the page when the theme changes, after it applies the new tokens', async () => {
    const { wrapper, page, pageRoot } = loadPage()
    await flushPromises()
    const seen: string[] = []
    page.hive.on('theme', () => seen.push(pageRoot.style.getPropertyValue('--hv-font-size')))
    document.documentElement.style.fontSize = '21px'
    await flushPromises()
    expect(seen).toEqual(['21px'])
    wrapper.unmount()
    document.documentElement.removeAttribute('style')
  })

  it('follows links from rendered Markdown inside a Drive fence through its document', async () => {
    const follow = vi.fn()
    const { wrapper, page, pageRoot, listeners } = loadHostedPage({ onFollow: follow }, () => 'markdown')
    pageRoot.ownerDocument.body.innerHTML = await page.hive.markdown('[doc](../notes.md)')
    for (const listener of listeners.click ?? []) {
      listener({ target: pageRoot.querySelector('a')!, preventDefault: vi.fn() })
    }
    await flushPromises()
    expect(follow).toHaveBeenCalledWith('../notes.md')
    wrapper.unmount()
  })

  it('sends no theme when a root style change leaves it the same', async () => {
    const { wrapper, pageRoot } = loadPage()
    await flushPromises()
    const applied = vi.spyOn(pageRoot.style, 'setProperty')

    document.documentElement.style.setProperty('--code-scale', '1.2')
    await flushPromises()
    expect(applied).not.toHaveBeenCalled()

    wrapper.unmount()
    document.documentElement.removeAttribute('style')
  })

  it('returns a no-op from an event this Hive does not have', () => {
    const { wrapper, page } = loadPage()
    const stop = page.hive.on('from-a-later-hive', () => {})
    expect(() => stop()).not.toThrow()
    wrapper.unmount()
  })

  it('settles hive.commands after a shortcut is rebound', async () => {
    const { wrapper, page } = loadPage()
    useKeybindings().addBinding('palette.toggle', 'mod+shift+y')
    const rows = await (page.hive as unknown as { commands(): Promise<{ id: string; keys: string[] }[]> }).commands()
    expect(rows.find((row) => row.id === 'palette.toggle')?.keys).toContain('mod+shift+y')
    useKeybindings().clearAll()
    wrapper.unmount()
  })

  it('saves a write made just before closing', async () => {
    const { wrapper, page } = loadPage()
    page.localStorage.setItem('last', 'word')
    await page.hive.close()
    expect(service.SaveStorage).toHaveBeenCalledWith('applet-builder', '{"last":"word"}')
    wrapper.unmount()
  })

  it('saves a pending write when the page goes away', async () => {
    const { wrapper, page, listeners } = loadPage()
    page.localStorage.setItem('last', 'word')
    for (const listener of listeners.pagehide ?? []) listener({})
    await flushPromises()
    expect(service.SaveStorage).toHaveBeenCalledWith('applet-builder', '{"last":"word"}')
    wrapper.unmount()
  })

  it('takes the token and the saved storage off the window', () => {
    const { wrapper, page } = loadPage({ a: '1' })
    expect(page.__hiveToken).toBeUndefined()
    expect(page.__hiveStorage).toBeUndefined()
    expect(page.localStorage.getItem('a')).toBe('1')
    wrapper.unmount()
  })

  it('reaches every service call through the host', async () => {
    service.Exec.mockResolvedValue({ stdout: 'hi', stderr: '', code: 0 })
    service.ReadFile.mockResolvedValue('text')
    service.Context.mockResolvedValue({ id: 'pong' })
    const { wrapper, page } = loadPage()

    await expect(page.hive.exec('echo hi', { timeout: 5 })).resolves.toMatchObject({ stdout: 'hi' })
    await expect(page.hive.readFile('a.txt')).resolves.toBe('text')
    await page.hive.writeFile('a.txt', 'body')
    await expect(page.hive.context()).resolves.toEqual({ id: 'pong' })
    await page.hive.toast('hello')

    expect(service.Exec).toHaveBeenCalledWith(
      'applet-builder',
      expect.objectContaining({ command: 'echo hi', timeoutMillis: 5 }),
    )
    expect(service.WriteFile).toHaveBeenCalledWith('applet-builder', 'a.txt', 'body')
    wrapper.unmount()
  })

  it('starts and pins a chat for the applet that asks', async () => {
    service.StartChat.mockResolvedValue({
      id: 'c1',
      workspace: 'orchestrator',
      name: 'Run',
      slug: 'agentws-x',
      pinnedAt: 5,
    })
    service.PinChat.mockResolvedValue({
      id: 'c1',
      workspace: 'orchestrator',
      name: 'Run',
      slug: 'agentws-x',
      pinnedAt: 0,
    })
    const { wrapper, page } = loadPage()

    await expect(
      page.hive.startChat({ workspace: 'orchestrator', name: 'Run', prompt: 'go', pinToCode: true }),
    ).resolves.toMatchObject({ id: 'c1', pinnedAt: 5 })
    await page.hive.unpinChat('c1')
    await page.hive.pinChat('c1')

    expect(service.StartChat).toHaveBeenCalledWith('applet-builder', {
      workspace: 'orchestrator',
      name: 'Run',
      prompt: 'go',
      pinToCode: true,
    })
    expect(service.PinChat.mock.calls).toEqual([
      ['applet-builder', 'c1', false],
      ['applet-builder', 'c1', true],
    ])
    wrapper.unmount()
  })

  it('asks Hive for the authoring prompt with the answers it was given', async () => {
    render.mockResolvedValue({ text: 'the prompt' })
    const { wrapper, page } = loadPage()
    const brief = { style: 'hive', reference: '' }

    await expect(page.hive.authoringPrompt(brief)).resolves.toBe('the prompt')
    expect(render).toHaveBeenCalledWith('applets', { webhookPath: '', webhookSample: '', appletBrief: brief })
    wrapper.unmount()
  })

  it('rejects when the host reports a failure', async () => {
    service.ReadFile.mockRejectedValue(new Error('no such file'))
    const { wrapper, page } = loadPage()
    await expect(page.hive.readFile('absent')).rejects.toThrow('no such file')
    wrapper.unmount()
  })

  it('pumps a spawned process to its callbacks until it exits', async () => {
    service.Spawn.mockResolvedValue('p1')
    service.SpawnRead.mockResolvedValueOnce({ stdout: 'one', stderr: '', done: false, code: 0 }).mockResolvedValueOnce({
      stdout: 'two',
      stderr: 'warn',
      done: true,
      code: 3,
    })
    const { wrapper, page } = loadPage()
    const onStdout = vi.fn()
    const onStderr = vi.fn()
    const exited = new Promise((resolve) => {
      void page.hive.spawn('run', { onStdout, onStderr, onExit: resolve }).then(async (process) => {
        await process.write('in')
        await process.kill()
      })
    })

    await expect(exited).resolves.toBe(3)
    expect(onStdout.mock.calls.flat()).toEqual(['one', 'two'])
    expect(onStderr.mock.calls.flat()).toEqual(['warn'])
    expect(service.SpawnWrite).toHaveBeenCalledWith('p1', 'in')
    expect(service.SpawnKill).toHaveBeenCalledWith('p1')
    wrapper.unmount()
  })

  it('saves localStorage through the host after a burst of writes', async () => {
    vi.useFakeTimers()
    try {
      const { wrapper, page } = loadPage()
      page.localStorage.setItem('a', '1')
      page.localStorage.setItem('b', '2')
      page.localStorage.removeItem('a')
      expect(service.SaveStorage).not.toHaveBeenCalled()
      await vi.advanceTimersByTimeAsync(250)
      await flushPromises()
      expect(service.SaveStorage).toHaveBeenCalledTimes(1)
      expect(service.SaveStorage).toHaveBeenCalledWith('applet-builder', '{"b":"2"}')
      wrapper.unmount()
    } finally {
      vi.useRealTimers()
    }
  })

  it('closes on Escape unless the page kept the key', async () => {
    vi.useFakeTimers()
    try {
      const { wrapper, listeners } = loadPage()
      const keydown = listeners.keydown?.[0]
      keydown?.({ key: 'Escape', defaultPrevented: true })
      await vi.advanceTimersByTimeAsync(5)
      await flushPromises()
      expect(wrapper.emitted('close')).toBeUndefined()

      keydown?.({ key: 'Escape', defaultPrevented: false })
      await vi.advanceTimersByTimeAsync(5)
      await flushPromises()
      expect(wrapper.emitted('close')).toHaveLength(1)
      wrapper.unmount()
    } finally {
      vi.useRealTimers()
    }
  })

  describe('keys', () => {
    function keysSeenByTheApp() {
      const seen: string[] = []
      const listener = (event: KeyboardEvent) => seen.push(event.key)
      window.addEventListener('keydown', listener)
      return { seen, stop: () => window.removeEventListener('keydown', listener) }
    }

    async function press(keydown: Listener | undefined, event: object) {
      keydown?.(event)
      await vi.advanceTimersByTimeAsync(5)
      await flushPromises()
    }

    it('hands the app a chord from a panel, unless the page kept it', async () => {
      vi.useFakeTimers()
      const app = keysSeenByTheApp()
      try {
        const { wrapper, listeners } = loadPage()
        const keydown = listeners.keydown?.[0]
        await press(keydown, { key: 'k', metaKey: true, defaultPrevented: true })
        expect(app.seen).toEqual([])
        await press(keydown, { key: 'k', metaKey: true, defaultPrevented: false })
        expect(app.seen).toEqual(['k'])
        wrapper.unmount()
      } finally {
        app.stop()
        vi.useRealTimers()
      }
    })

    it('keeps a bare key and a modifier alone', async () => {
      vi.useFakeTimers()
      const app = keysSeenByTheApp()
      try {
        const { wrapper, listeners } = loadPage()
        const keydown = listeners.keydown?.[0]
        await press(keydown, { key: 'j', defaultPrevented: false })
        await press(keydown, { key: 'Meta', metaKey: true, defaultPrevented: false })
        expect(app.seen).toEqual([])
        wrapper.unmount()
      } finally {
        app.stop()
        vi.useRealTimers()
      }
    })

    it('hands on the next key while a sequence waits', async () => {
      vi.useFakeTimers()
      const app = keysSeenByTheApp()
      const { pendingSequence } = useKeybindings()
      const { wrapper, listeners } = loadPage()
      const keydown = listeners.keydown?.[0]
      // The app is what decides that a chord started a sequence.
      const start = () => {
        pendingSequence.value = { steps: ['mod+g'] } as never
      }
      window.addEventListener('keydown', start, { once: true })
      try {
        await press(keydown, { key: 'g', metaKey: true, defaultPrevented: false })
        await press(keydown, { key: 'i', defaultPrevented: false })
        expect(app.seen).toEqual(['g', 'i'])
        // Timed out: the app drops the key that was on its way, and the page stops asking.
        pendingSequence.value = null
        await press(keydown, { key: 'j', defaultPrevented: false })
        await press(keydown, { key: 'k', defaultPrevented: false })
        expect(app.seen).toEqual(['g', 'i'])
        wrapper.unmount()
      } finally {
        pendingSequence.value = null
        app.stop()
        vi.useRealTimers()
      }
    })
  })

  describe('render and follow', () => {
    const first: AppletRender = { data: 'a', source: 's', lang: 'chart', docPath: 'notes/a.md' }
    const second: AppletRender = { ...first, data: 'b' }

    it('holds only the latest render until a listener subscribes', async () => {
      const current = ref<AppletRender | undefined>(first)
      const { wrapper, page } = loadHostedPage({ render: () => current.value })
      await flushPromises()
      current.value = second
      await flushPromises()
      const heard: unknown[] = []
      page.hive.on('render', (data) => heard.push(data))
      expect(heard).toEqual([second])

      current.value = { ...second, data: 'c' }
      await flushPromises()
      expect(heard).toEqual([second, { ...second, data: 'c' }])
      wrapper.unmount()
    })

    it('sends a render again when the page reloads', async () => {
      const { wrapper, page } = loadHostedPage({ render: () => first })
      await flushPromises()
      const heard: unknown[] = []
      page.hive.on('render', (data) => heard.push(data))
      expect(heard).toEqual([first])

      const reloaded = runBridge(wrapper)
      await flushPromises()
      const again: unknown[] = []
      reloaded.page.hive.on('render', (data) => again.push(data))
      expect(again).toEqual([first])
      wrapper.unmount()
    })

    it('sends nothing without a render', async () => {
      const { wrapper, page } = loadHostedPage({})
      await flushPromises()
      const heard: unknown[] = []
      page.hive.on('render', (data) => heard.push(data))
      expect(heard).toEqual([])
      wrapper.unmount()
    })

    it('hands a followed link to the host, and rejects it when there is no host', async () => {
      const onFollow = vi.fn()
      const hosted = loadHostedPage({ onFollow })
      await hosted.page.hive.follow('other.md')
      expect(onFollow).toHaveBeenCalledWith('other.md')
      hosted.wrapper.unmount()

      const bare = loadHostedPage({})
      await expect(bare.page.hive.follow('other.md')).rejects.toThrow('hive.follow')
      bare.wrapper.unmount()
    })
  })

  describe('Escape by surface', () => {
    it.each([
      ['popup', true],
      ['dropdown', true],
      ['tab', false],
      ['page', false],
      ['titlebar', true],
    ] as const)('on %s closes: %s', async (surface, closes) => {
      vi.useFakeTimers()
      try {
        const { wrapper, listeners, closed } = loadHostedPage({}, () => surface)
        listeners.keydown?.[0]?.({ key: 'Escape', defaultPrevented: false })
        await vi.advanceTimersByTimeAsync(5)
        await flushPromises()
        expect(closed).toHaveBeenCalledTimes(closes ? 1 : 0)
        wrapper.unmount()
      } finally {
        vi.useRealTimers()
      }
    })
  })

  describe('commands', () => {
    it('holds a command until the page listens', async () => {
      const { wrapper, page } = loadPage()
      await flushPromises()
      useApplets().deliverCommand('applet-builder', 'next')
      await flushPromises()
      const heard: unknown[] = []
      page.hive.on('command', (id) => heard.push(id))
      expect(heard).toEqual(['next'])

      useApplets().deliverCommand('applet-builder', 'again')
      await flushPromises()
      expect(heard).toEqual(['next', 'again'])
      wrapper.unmount()
    })

    it('puts a row in the palette and runs it in the page', async () => {
      const { wrapper, page } = loadPage()
      await page.hive.setCommands([{ id: 'jazz', title: 'Jazz' }])
      const heard: unknown[] = []
      page.hive.on('command', (id) => heard.push(id))
      void useApplets().pageRows.value[0].run()
      await flushPromises()
      expect(heard).toEqual(['jazz'])
      wrapper.unmount()
    })
  })
})
