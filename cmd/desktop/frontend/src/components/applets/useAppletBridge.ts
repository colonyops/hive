import { useEventListener, useMutationObserver } from '@vueuse/core'
import { Browser } from '@wailsio/runtime'
import { onBeforeUnmount, watch, type Ref } from 'vue'
import { useClipboard } from '@hive/ui/composables/useClipboard'
import { useCodeHighlight } from '@hive/ui/lib/highlight'
import { useHiveUiPlatform } from '@hive/ui/platform'
import {
  BridgeToken,
  Context,
  Exec,
  KillSpawns,
  PinChat,
  ReadFile,
  SaveStorage,
  Spawn,
  SpawnKill,
  SpawnRead,
  SpawnWrite,
  StartChat,
  WriteFile,
} from '../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/appletsservice'
import { Render } from '../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/promptsservice'
import type { Applet } from '../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/app/models'
import { useCommandPalette } from '../../composables/useCommands'
import { useKeybindings } from '../../composables/useKeybindings'
import { useToasts } from '../../composables/useToasts'
import { appletCommandID, commandById, commands } from '../../keybindings/catalog'
import { router } from '../../router'
import { SURFACES, type AppletSurface } from '../../stores/appletSurfaces'
import { BUILDER_ID, useApplets, type AppletFrameHandle, type AppletPageRow } from '../../stores/useApplets'
import { usePopupTerminal } from '../../stores/usePopupTerminal'
import { createAppletMarkdown } from './markdown'

const DEFAULT_DROPDOWN_WIDTH = 320
const DEFAULT_DROPDOWN_HEIGHT = 360
const PORT_LINGER_MS = 1000

type AppletBrief = NonNullable<Parameters<typeof Render>[1]['appletBrief']>

// eslint-disable-next-line @typescript-eslint/no-explicit-any -- the page is free-form; the services validate
type BridgeArgs = Record<string, any>

// Custom properties do not cross into a frame, and browsers do not reliably enumerate
// them, so the tokens a page can use are named here.
const THEME_PROPERTIES = [
  'color-scheme',
  ...[
    'app',
    'raised',
    'sidebar',
    'pane',
    'list',
    'chip',
    'hover',
    'border',
    'card',
    'strong',
    'row',
    'row-hover',
    'text',
    'text-2',
    'text-3',
    'text-4',
    'accent',
    'accent-contrast',
    'accent-tint',
    'selection',
    'backdrop',
    'code-key',
    'code-string',
    'code-comment',
    'kind-pr',
    'kind-issue',
    ...['info', 'success', 'warning', 'error', 'running'].flatMap((severity) => [
      `severity-${severity}`,
      `severity-${severity}-tint`,
    ]),
  ].map((token) => `--hv-${token}`),
]

// The interface text size rides with the theme so a page can scale with the app: a
// number for zoom, and the root font size for rem.
function readTheme(): Record<string, string> {
  const computed = getComputedStyle(document.documentElement)
  return {
    ...Object.fromEntries(THEME_PROPERTIES.map((name) => [name, computed.getPropertyValue(name).trim()])),
    '--hv-interface-scale': computed.getPropertyValue('--interface-scale').trim() || '1',
    '--hv-font-size': computed.fontSize,
  }
}

function openExternal(url: string): Promise<void> {
  if (!/^(https?:|mailto:)/i.test(url)) throw new Error('hive opens only https, http and mailto links.')
  return Browser.OpenURL(url)
}

const rowText = (value: unknown): string =>
  typeof value === 'string' || typeof value === 'number' ? String(value) : ''
const optionalString = (value: unknown): string | undefined => (typeof value === 'string' ? value : undefined)

// A row goes in the palette, so one with no id or title should say so to the page that sent
// it rather than draw a blank row. A scope this Hive does not know falls back to the default,
// and a field of the wrong type is left out, so a page for a later Hive still fills its rows
// and one bad field cannot throw inside the palette.
function parsePageRows(rows: unknown): AppletPageRow[] {
  if (!Array.isArray(rows)) throw new Error('setCommands takes a list of rows.')
  return rows.map((row: Record<string, unknown> | null) => {
    const id = rowText(row?.id)
    const title = rowText(row?.title)
    if (!row || !id || !title) throw new Error('A palette row needs an id and a title.')
    return {
      id,
      title,
      group: optionalString(row.group),
      keywords: Array.isArray(row.keywords) ? row.keywords.filter((word) => typeof word === 'string') : undefined,
      icon: optionalString(row.icon),
      hint: optionalString(row.hint),
      kind: optionalString(row.kind),
      scope: row.scope === 'goto' || row.scope === 'actions' ? row.scope : undefined,
    }
  })
}

// What a page's relative cwd means for a command it runs: under where its commands run.
function terminalDir(cwd: unknown, context: { cwd: string }): string {
  const asked = typeof cwd === 'string' ? cwd : ''
  if (asked === '') return context.cwd
  return asked.startsWith('/') || asked.startsWith('~') ? asked : `${context.cwd}/${asked}`
}

/** What a markdown fence hands its page: the fence body, and where it sits. */
export interface AppletRender {
  /** The parsed YAML body, or the raw text for a text-body fence. */
  data: unknown
  source: string
  lang: string
  docPath: string
}

export interface AppletBridgeOptions {
  // A frame's host keys it by applet id, so the id cannot change under it.
  applet: () => Applet
  frame: Ref<HTMLIFrameElement | null>
  surface: () => AppletSurface
  sessionSlug: () => string
  onScreen: () => boolean
  close: () => void
  resize: (size: { width?: number; height?: number }) => void
  render?: () => AppletRender | undefined
  onFollow?: (href: string) => void
}

// What window.hive reaches, for one frame. The window does not prove who is asking,
// because a frame can navigate to another page and keep it, so only the applet's own
// pages hold the token (ADR applets-are-web-pages-with-full-access-to-the-machine).
export function useAppletBridge(options: AppletBridgeOptions): void {
  const { frame } = options
  const id = options.applet().id
  const applets = useApplets()
  const popupTerminal = usePopupTerminal()
  const { showToast } = useToasts()
  const clipboard = useClipboard()
  const { theme } = useHiveUiPlatform()
  const rendering = createAppletMarkdown(useCodeHighlight(), () => theme.value)
  const token = BridgeToken(id)

  // The page's own end of the channel. It stays with that page when the frame navigates, so
  // nothing here can reach what loads next.
  let port: MessagePort | null = null

  function post(message: object): void {
    port?.postMessage(message)
  }

  // The interface scale is an inline style on the root, which changes for other reasons
  // too, so a page hears only a theme that differs from the last one.
  let lastTheme = JSON.stringify(readTheme())
  useMutationObserver(
    document.documentElement,
    () => {
      const theme = readTheme()
      const serialized = JSON.stringify(theme)
      if (serialized === lastTheme) return
      lastTheme = serialized
      post({ theme })
    },
    { attributeFilter: ['data-theme', 'style'] },
  )

  const keybindings = useKeybindings()
  const palette = useCommandPalette()

  // A page cannot hear anything until its bridge has loaded, and says when it has.
  let pageReady = false
  const queuedCommands: string[] = []

  function postCommand(command: string): void {
    post({ event: 'command', data: command })
  }

  function deliverRender(): void {
    const render = options.render?.()
    if (!render || !pageReady) return
    // Copied field by field: a reactive object from the host cannot be cloned onto the port.
    const { data, source, lang, docPath } = render
    post({ event: 'render', data: { data, source, lang, docPath } })
  }

  const handle: AppletFrameHandle = {
    surface: options.surface(),
    post,
    onScreen: options.onScreen,
    deliverCommand(command) {
      if (pageReady) postCommand(command)
      else queuedCommands.push(command)
    },
  }
  const disconnect = applets.connectFrame(id, handle)
  watch(options.onScreen, (shown) => {
    if (shown) applets.frameShown(id, handle)
  })

  // A page that reloads says ready again, and gets the render then.
  watch(() => options.render?.(), deliverRender)

  watch(options.sessionSlug, (slug) => {
    post({ event: 'session', data: slug })
  })

  const processes = new Set<string>()
  let closed = false

  function endProcesses(): void {
    if (processes.size > 0) void KillSpawns([...processes])
    processes.clear()
  }

  const execRequest = (args: BridgeArgs) => ({
    command: String(args.command ?? ''),
    sessionSlug: options.sessionSlug(),
    cwd: String(args.cwd ?? ''),
    env: (args.env ?? {}) as Record<string, string>,
    stdin: String(args.stdin ?? ''),
    timeoutMillis: Number(args.timeout ?? 0),
  })

  function others(message: object): void {
    for (const peer of applets.otherFrames(id, handle)) peer.post(message)
  }

  const methods: Record<string, (args: BridgeArgs) => unknown> = {
    context: () => Context(id, options.sessionSlug()),
    theme: readTheme,
    markdown: (args) => rendering.markdown(String(args.source ?? ''), args.styles === true),
    highlight: (args) => rendering.highlight(String(args.code ?? ''), String(args.lang ?? ''), args.styles === true),
    openURL: (args) => openExternal(String(args.url ?? '')),
    markdownLink(args) {
      const href = String(args.href ?? '')
      if (options.surface() === 'markdown' && options.onFollow) return options.onFollow(href)
      return openExternal(href)
    },
    exec: (args) => Exec(id, execRequest(args)),
    async spawn(args) {
      const handle = await Spawn(id, execRequest(args))
      // The frame can close while the process is starting.
      if (closed) void KillSpawns([handle])
      else processes.add(handle)
      return handle
    },
    async spawnRead(args) {
      const output = await SpawnRead(String(args.handle))
      if (output.done) processes.delete(String(args.handle))
      return output
    },
    spawnWrite: (args) => SpawnWrite(String(args.handle), String(args.data)),
    spawnKill: (args) => SpawnKill(String(args.handle)),
    readFile: (args) => ReadFile(id, String(args.path)),
    writeFile: (args) => WriteFile(id, String(args.path), String(args.content)),
    saveStorage: (args) => SaveStorage(id, String(args.encoded)),
    storageChanged: (args) => others({ storage: args as object }),
    broadcast: (args) => others({ event: 'message', data: args.data as unknown }),
    async terminal(args) {
      const context = await Context(id, options.sessionSlug())
      popupTerminal.launch({
        command: String(args.command ?? ''),
        dir: terminalDir(args.cwd, context),
        env: [`HIVE_APPLET_DIR=${context.dir}`],
      })
    },
    toast(args) {
      const severity = args.severity as 'info' | 'success' | 'warning' | 'error' | undefined
      showToast(String(args.message ?? ''), { severity, body: args.body as string | undefined })
    },
    async copy(args) {
      if (!(await clipboard.copy(String(args.text ?? '')))) throw new Error('The clipboard refused the text.')
    },
    startChat: (args) =>
      StartChat(id, {
        workspace: String(args.workspace ?? ''),
        name: String(args.name ?? ''),
        prompt: String(args.prompt ?? ''),
        pinToCode: args.pinToCode === true,
      }),
    pinChat: (args) => PinChat(id, String(args.id), true),
    unpinChat: (args) => PinChat(id, String(args.id), false),
    // The Applet Builder's own call, kept off the API so its shape can change with the
    // prompt. A directory that replaces the Builder keeps it.
    async authoringPrompt(args) {
      if (id !== BUILDER_ID) throw new Error('hive.authoringPrompt is only for the Applet Builder.')
      const prompt = await Render('applets', {
        webhookPath: '',
        webhookSample: '',
        appletBrief: args.brief as AppletBrief,
      })
      return prompt.text
    },
    close: () => options.close(),
    // Asked of the host because a page reached by a link in the frame cannot read its
    // surface. A tab leaves the key alone: it sits beside terminals and has a close button.
    // A markdown fence sits inside a document, which has nothing of its own to close.
    escape() {
      const surface = options.surface()
      if (surface !== 'tab' && surface !== 'page' && surface !== 'markdown') options.close()
    },
    follow(args) {
      if (!options.onFollow) throw new Error('hive.follow is only for a page shown in a document.')
      options.onFollow(String(args.href))
    },
    open: () => applets.runCommand(appletCommandID(id)),
    dropdown(args) {
      if (options.surface() !== 'titlebar' || !frame.value)
        throw new Error('Only a title bar page can open a dropdown.')
      const applet = options.applet()
      applets.toggleDropdown({
        applet,
        entry: String(args.entry ?? applet.entry),
        width: Number(args.width ?? DEFAULT_DROPDOWN_WIDTH),
        height: Number(args.height ?? DEFAULT_DROPDOWN_HEIGHT),
        anchor: frame.value,
      })
    },
    resize(args) {
      if (SURFACES[options.surface()].panel) {
        throw new Error('A pop-up takes its size from applet.yaml, and a tab from its panel.')
      }
      options.resize({ width: args.width as number | undefined, height: args.height as number | undefined })
    },
    ready() {
      pageReady = true
      queuedCommands.splice(0).forEach(postCommand)
      deliverRender()
    },
    command(args) {
      const commandID = String(args.id)
      if (!commandById.value.has(commandID)) throw new Error(`hive has no command "${commandID}"`)
      applets.runCommand(commandID)
    },
    commands: () =>
      commands.value.map(({ id: commandID, title, group }) => ({
        id: commandID,
        title,
        group,
        // An override is a reactive array, which postMessage cannot clone.
        keys: [...keybindings.combosFor(commandID)],
      })),
    setCommands(args) {
      applets.setFrameRows(handle, id, parsePageRows(args.rows))
    },
    openPalette(args) {
      palette.openWithScope('all')
      palette.setQuery(String(args.query ?? ''))
    },
    navigate: (args) => router.push(String(args.path)).then(() => undefined),
    key({ continuing, ...init }) {
      // The sequence timed out while the page waited for its next key.
      if (continuing && keybindings.pendingSequence.value === null) return false
      window.dispatchEvent(new KeyboardEvent('keydown', { ...init, bubbles: true, cancelable: true }))
      return keybindings.pendingSequence.value !== null
    },
  }

  function serve(event: MessageEvent, from: MessagePort): void {
    const message = event.data as { id?: number; method?: string; args?: BridgeArgs }
    // A page saves its storage as it goes away, which can land after the frame has.
    if (closed && message.method !== 'saveStorage') return
    const reply = (body: { result?: unknown; error?: string }) => {
      try {
        from.postMessage({ id: message.id, ...body })
      } catch (cause) {
        // What a method returned cannot cross. The page must not wait forever for it.
        from.postMessage({ id: message.id, error: `hive could not send its reply: ${String(cause)}` })
      }
    }
    const method = methods[message.method ?? '']
    if (!method) {
      reply({ error: `hive has no method "${message.method}"` })
      return
    }
    Promise.resolve()
      .then(() => method(message.args ?? {}))
      .then(
        (result) => reply({ result }),
        (cause: unknown) => reply({ error: cause instanceof Error ? cause.message : String(cause) }),
      )
  }

  // The only message that arrives on the window. It proves the page with the token, and
  // hands over the port everything else uses.
  useEventListener(window, 'message', (event: MessageEvent) => {
    const message = event.data as { hiveApplet?: number; token?: string; method?: string } | null
    const [from] = event.ports
    if (event.source !== frame.value?.contentWindow || message?.hiveApplet !== 1) return
    if (message.method !== 'connect' || !from) return
    void token.then(
      (expected) => {
        if (message.token !== expected || closed) return
        // A new port is a new page in this frame, so what the last one set up goes with it.
        if (port && port !== from) {
          port.close()
          endProcesses()
          pageReady = false
          applets.setFrameRows(handle, id, [])
        }
        port = from
        from.onmessage = (received) => serve(received, from)
      },
      () => {},
    )
  })

  watch(
    () => options.applet().revision,
    () => {
      endProcesses()
      pageReady = false
      applets.setFrameRows(handle, id, [])
    },
  )
  onBeforeUnmount(() => {
    closed = true
    disconnect()
    endProcesses()
    // Left open for now, for the save a page sends as it goes away.
    const last = port
    setTimeout(() => last?.close(), PORT_LINGER_MS)
  })
}
