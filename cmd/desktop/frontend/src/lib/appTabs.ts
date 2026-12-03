import type { RouteLocationRaw, RouteParamsGeneric, RouteRecordNameGeneric } from 'vue-router'
import { appletIdOfTabId, appletTabId, isAppletTabId, type AppletTabId } from './appletTabs'

/** The three areas every window has. They hold the left of the strip and never close. */
export type PinnedTabId = 'inbox' | 'code' | 'chats'
/** A built-in page the user can add to the strip. */
export type ViewTabId = 'drive' | 'tasks' | 'runs' | 'messages' | 'settings'
/** A page the strip can hold more than once, each with its own state. */
export type MultiViewTabId = 'drive' | 'tasks'
/**
 * A second or later copy of a page: `tasks:2`. The first copy keeps the bare
 * id, so a strip saved before there were copies still names it.
 */
export type ViewInstanceTabId = `${MultiViewTabId}:${number}`
/** A tab the user added, closed, and can drag: a built-in page, a copy of one, or an applet. */
export type GlobalTabId = ViewTabId | ViewInstanceTabId | AppletTabId
export type AppTabId = PinnedTabId | GlobalTabId

/** The area that owns the frame under the title bar. */
export type AppMode = 'hub' | 'terminal' | 'agents' | 'settings' | 'drive' | 'tasks' | 'runs' | 'messages' | 'applet'

const TAB_MODES: Record<PinnedTabId | ViewTabId, AppMode> = {
  inbox: 'hub',
  code: 'terminal',
  chats: 'agents',
  drive: 'drive',
  tasks: 'tasks',
  runs: 'runs',
  messages: 'messages',
  settings: 'settings',
}

/** A route with no tab yet (before the first navigation) shows the hub. */
export function modeOfTab(tab: AppTabId | null): AppMode {
  if (!tab) return 'hub'
  if (isAppletTabId(tab)) return 'applet'
  return TAB_MODES[isViewInstanceTabId(tab) ? viewOfInstance(tab) : tab]
}

export const PINNED_TABS: readonly PinnedTabId[] = ['inbox', 'code', 'chats']
export const VIEW_TABS: readonly ViewTabId[] = ['drive', 'tasks', 'runs', 'messages', 'settings']

export function isViewTabId(value: unknown): value is ViewTabId {
  return typeof value === 'string' && (VIEW_TABS as readonly string[]).includes(value)
}

export const MULTI_VIEW_TABS: readonly MultiViewTabId[] = ['drive', 'tasks']

export function isMultiViewTabId(value: unknown): value is MultiViewTabId {
  return typeof value === 'string' && (MULTI_VIEW_TABS as readonly string[]).includes(value)
}

const INSTANCE_PATTERN = /^(drive|tasks):([1-9]\d*)$/

export function isViewInstanceTabId(value: unknown): value is ViewInstanceTabId {
  const match = typeof value === 'string' ? INSTANCE_PATTERN.exec(value) : null
  return !!match && Number(match[2]) >= 2
}

function viewOfInstance(id: ViewInstanceTabId): MultiViewTabId {
  return id.slice(0, id.indexOf(':')) as MultiViewTabId
}

/** The page a tab shows: `tasks:2` shows Tasks. An applet shows no built-in page. */
export function viewOfTab(id: GlobalTabId): ViewTabId | null {
  if (isViewInstanceTabId(id)) return viewOfInstance(id)
  return isViewTabId(id) ? id : null
}

/** Which copy of its page a tab is: 1 for the bare id, n for `kind:n`. */
export function instanceNumber(id: GlobalTabId): number {
  return isViewInstanceTabId(id) ? Number(id.slice(id.indexOf(':') + 1)) : 1
}

export function viewInstanceTabId(view: MultiViewTabId, n: number): MultiViewTabId | ViewInstanceTabId {
  return n <= 1 ? view : `${view}:${n}`
}

/** The tab a new copy of `view` takes: the lowest copy not in `open`, starting with the bare id. */
export function nextViewInstance(
  view: MultiViewTabId,
  open: readonly GlobalTabId[],
): MultiViewTabId | ViewInstanceTabId {
  const taken = new Set(open)
  let n = 1
  while (taken.has(viewInstanceTabId(view, n))) n++
  return viewInstanceTabId(view, n)
}

export function isGlobalTabId(value: unknown): value is GlobalTabId {
  return isViewTabId(value) || isViewInstanceTabId(value) || (typeof value === 'string' && isAppletTabId(value))
}

function instanceParam(params: RouteParamsGeneric): number {
  const raw = params.instance
  const n = typeof raw === 'string' && /^\d+$/.test(raw) ? Number(raw) : 1
  return n >= 1 ? n : 1
}

export function isPinnedTabId(value: unknown): value is PinnedTabId {
  return typeof value === 'string' && (PINNED_TABS as readonly string[]).includes(value)
}

/**
 * The tab a route belongs to. Every route has one, so the strip always has a
 * tab selected: the hub's pages (feed, flows, profile settings, dev) are Inbox.
 */
export function tabOfRoute(
  name: RouteRecordNameGeneric | null | undefined,
  params: RouteParamsGeneric,
): AppTabId | null {
  switch (name) {
    case undefined:
    case null:
      return null
    case 'terminal':
      return 'code'
    case 'agents':
      return 'chats'
    case 'drive':
    case 'tasks':
      return viewInstanceTabId(name, instanceParam(params))
    case 'messages':
      return 'messages'
    case 'action-runs':
      return 'runs'
    case 'application-settings':
      return 'settings'
    case 'applet':
      return typeof params.id === 'string' && params.id ? appletTabId(params.id) : null
    default:
      return 'inbox'
  }
}

/** Where a global tab opens when it has no page of its own to return to yet. */
export function globalTabLocation(id: GlobalTabId): RouteLocationRaw {
  if (isViewInstanceTabId(id)) {
    return { name: viewOfInstance(id), params: { instance: String(instanceNumber(id)) } }
  }
  switch (id) {
    case 'drive':
      return { name: 'drive' }
    case 'tasks':
      return { name: 'tasks' }
    case 'messages':
      return { name: 'messages' }
    case 'runs':
      return { name: 'action-runs' }
    case 'settings':
      return { name: 'application-settings' }
    default:
      return { name: 'applet', params: { id: appletIdOfTabId(id) } }
  }
}

/** How much of each tab the title-bar strip can afford to show. */
export interface TabStripDensity {
  globalLabels: boolean
  pinnedLabels: boolean
}

export interface TabStripSpace {
  /** The strip's own width, or 0 before it is measured. */
  width: number
  /** What Inbox, Code and Chats take with their labels. */
  pinnedLabeledWidth: number
  globalCount: number
  /** A global tab is in front, so it keeps its close button even as an icon. */
  globalSelected: boolean
}

// Matched to the classes in TitleBarTabs.vue.
const TAB_GAP = 4
const GLOBAL_LABELED_MIN = 84
const GLOBAL_ICON = 32
const CLOSE_BUTTON = 22
const ADD_BUTTON = 32
const SEPARATOR = 17

/**
 * Crunches the strip the way a browser does: global tabs shrink and truncate
 * down to a minimum, then drop to icons; the pinned tabs drop their labels
 * only once icon-only global tabs still do not fit. Past that the strip
 * scrolls. An unmeasured strip shows everything, so nothing flickers in on
 * mount and a test without layout sees the labels.
 */
export function tabStripDensity(space: TabStripSpace): TabStripDensity {
  const { width, pinnedLabeledWidth, globalCount, globalSelected } = space
  if (width <= 0) return { globalLabels: true, pinnedLabels: true }
  const room = width - pinnedLabeledWidth - ADD_BUTTON - (globalCount ? SEPARATOR : 0)
  const need = (perTab: number, extra = 0) => globalCount * perTab + Math.max(0, globalCount - 1) * TAB_GAP + extra
  if (room >= need(GLOBAL_LABELED_MIN)) return { globalLabels: true, pinnedLabels: true }
  if (room >= need(GLOBAL_ICON, globalSelected ? CLOSE_BUTTON : 0)) return { globalLabels: false, pinnedLabels: true }
  return { globalLabels: false, pinnedLabels: false }
}
