import { computed, nextTick, ref, type Ref } from 'vue'
import { isEditableTarget } from '../../lib/isEditableTarget'
import { paneMayAutoFocus, terminalTreeFocused } from '../../lib/terminalTree'
import type { TerminalSessionGroup, TerminalSessionRow } from '../../stores/useTerminalSessions'
import type { TaskItem } from '../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import type { TreeItem, TreeWindowRow } from './useTerminalTree'

export type TreeKeyboardNav = ReturnType<typeof useTreeKeyboardNav>

export const sessionKey = (row: TerminalSessionRow): string => `s:${row.id}`
export const windowKey = (row: TerminalSessionRow, windowId: string): string => `w:${row.id}:${windowId}`
export const viewKey = (row: TerminalSessionRow, tabId: string): string => `v:${row.id}:${tabId}`
export const taskKey = (row: TerminalSessionRow, taskId: string): string => `t:${row.id}:${taskId}`

function itemKey(row: TerminalSessionRow, item: TreeItem): string {
  if (item.task) return taskKey(row, item.task.id)
  return item.win ? windowKey(row, item.win.windowId) : viewKey(row, item.tabId)
}

// A row's id can hold a colon (a server's rows do), so the last one splits the key. An
// applet's tab id holds one of its own, and an applet id never does.
function parseKey(key: string): { kind: string; rowID: string; id: string } {
  const kind = key.slice(0, key.indexOf(':'))
  const rest = key.slice(kind.length + 1)
  if (kind === 's') return { kind, rowID: rest, id: '' }
  const applet = kind === 'v' ? /:(applet:[^:]+)$/.exec(rest) : null
  if (applet) return { kind, rowID: rest.slice(0, applet.index), id: applet[1] }
  const at = rest.lastIndexOf(':')
  return { kind, rowID: rest.slice(0, at), id: rest.slice(at + 1) }
}

/**
 * The session tree's arrow-key walk. An arrow is a click on the next row, not
 * a cursor that moves ahead of the selection, so there is one selected row
 * rather than a selection and a pending cursor to reconcile.
 *
 * Only rows a click does something to are walked: a repo header collapses on
 * click, so it stays mouse- and Tab-reachable. A running session is its tabs,
 * windows and views alike, so its own row drops out unless it has none to
 * stand in for it (window listing off). Rows are keyed rather than indexed,
 * because the tree re-sorts under a poll.
 */
export function useTreeKeyboardNav(options: {
  groups: Ref<TerminalSessionGroup[]>
  expanded: (group: TerminalSessionGroup) => boolean
  /** A folded session shows no window rows, so its own row stands in for them. */
  sessionExpanded?: (row: TerminalSessionRow) => boolean
  rows: Ref<TerminalSessionRow[]>
  attachedRow: Ref<TerminalSessionRow | null>
  activeSlug: Ref<string>
  windowRowsFor: (row: TerminalSessionRow) => TreeWindowRow[]
  treeItemsFor: (row: TerminalSessionRow) => TreeItem[]
  rowRunning: (row: TerminalSessionRow) => boolean
  renaming: () => boolean
  selectSession: (slug: string) => void
  startSession: (slug: string) => Promise<void>
  goToWindow: (row: TerminalSessionRow, win: TreeWindowRow) => Promise<void>
  openView: (row: TerminalSessionRow, panel: string, tabId: string) => void
  openTask: (row: TerminalSessionRow, task: TaskItem) => void
}) {
  const root = ref<HTMLElement | null>(null)
  const filterInput = ref<{ select: () => void } | null>(null)

  const keys = computed<string[]>(() => {
    const keys: string[] = []
    for (const group of options.groups.value) {
      if (!options.expanded(group)) continue
      for (const row of group.sessions) {
        if (row.offline) continue
        const items = options.sessionExpanded?.(row) === false ? [] : options.treeItemsFor(row)
        // A task row opens the Tasks tab, not the session's terminal, so it cannot stand in for the session.
        const hasTabs = items.some((item) => !item.task)
        if (!options.rowRunning(row) || options.sessionExpanded?.(row) === false || !hasTabs) keys.push(sessionKey(row))
        for (const item of items) keys.push(itemKey(row, item))
      }
    }
    return keys
  })

  const selectedKey = computed(() => {
    const row = options.attachedRow.value
    if (!row) return ''
    if (options.sessionExpanded?.(row) === false) return sessionKey(row)
    const active = options.windowRowsFor(row).find((win) => win.active)
    return active ? windowKey(row, active.windowId) : sessionKey(row)
  })

  // The row last landed on, by either input. It cannot be derived from the
  // selection: attaching a session also selects its active window, so a
  // position read back off the selection would sit one row below the session
  // row the arrow just picked, and the next arrow would skip that window.
  const cursorRequest = ref('')

  const cursorKey = computed(() => {
    if (keys.value.includes(cursorRequest.value)) return cursorRequest.value
    if (keys.value.includes(selectedKey.value)) return selectedKey.value
    return ''
  })

  // Nothing is selected on the way in, so the first row carries the tab stop.
  const tabStopKey = computed(() => cursorKey.value || keys.value[0] || '')

  function rowElement(key: string): HTMLElement | null {
    if (!key) return null
    const rows = root.value?.querySelectorAll<HTMLElement>('[data-tree-key]') ?? []
    return Array.from(rows).find((row) => row.dataset.treeKey === key) ?? null
  }

  // The click handlers, reached by key. Re-picking the attached session is where
  // the two part company: a click there means "put me back in the pane", and an
  // arrow that did the same would hand the next keystroke to tmux.
  async function activate(key: string): Promise<void> {
    const { kind, rowID, id } = parseKey(key)
    const row = options.rows.value.find((candidate) => candidate.id === rowID)
    if (!row) return
    if (kind === 's') {
      if (row.slug !== options.activeSlug.value) options.selectSession(row.slug)
      return
    }
    if (kind === 't') {
      const task = options.treeItemsFor(row).find((candidate) => candidate.task?.id === id)?.task
      if (task) options.openTask(row, task)
      return
    }
    if (kind === 'v') {
      const item = options.treeItemsFor(row).find((candidate) => candidate.view && candidate.tabId === id)
      if (item?.view) options.openView(row, item.view.panel, item.tabId)
      return
    }
    const win = options.windowRowsFor(row).find((candidate) => candidate.windowId === id)
    if (win) await options.goToWindow(row, win)
  }

  async function move(delta: number): Promise<void> {
    const all = keys.value
    if (!all.length) return
    const at = all.indexOf(cursorKey.value)
    // Clamped, not wrapped: running off the end and landing at the top reads as a jump.
    const next = all[Math.min(all.length - 1, Math.max(0, at + delta))]
    if (!next || next === cursorKey.value) return
    cursorRequest.value = next
    // Walking past a session is not an intent to type in it; the row still
    // takes DOM focus so the ring and the tab stop follow the walk.
    paneMayAutoFocus.value = false
    rowElement(next)?.focus()
    await activate(next)
  }

  function onKeydown(event: KeyboardEvent): void {
    // Modified arrows belong to the keymap: Cmd+Left is how focus got here.
    if (event.metaKey || event.ctrlKey || event.altKey) return
    if (options.renaming() || isEditableTarget(event.target)) return
    const delta = { ArrowDown: 1, j: 1, ArrowUp: -1, k: -1 }[event.key]
    if (delta === undefined) return
    event.preventDefault()
    void move(delta)
  }

  function onFocusOut(event: FocusEvent): void {
    const next = event.relatedTarget
    if (next instanceof Node && root.value?.contains(next)) return
    terminalTreeFocused.value = false
  }

  // Nothing to land on while the list is still loading, so take the panel
  // itself and let the first arrow seed the cursor.
  function focusTree(): void {
    void nextTick(() => (rowElement(cursorKey.value) ?? root.value)?.focus())
  }

  // Selected, not just focused: `/` on a field with a query means a new search
  // far more often than an edit of the old one.
  function focusFilter(): void {
    void nextTick(() => filterInput.value?.select())
  }

  // The mouse's path, shared with Enter: both mean "go to work in this", so the
  // pane may take focus as it comes up.
  function openWindow(row: TerminalSessionRow, win: TreeWindowRow): void {
    cursorRequest.value = windowKey(row, win.windowId)
    paneMayAutoFocus.value = true
    void options.goToWindow(row, win)
  }

  function clickView(row: TerminalSessionRow, panel: string, tabId: string): void {
    cursorRequest.value = viewKey(row, tabId)
    options.openView(row, panel, tabId)
  }

  function clickTask(row: TerminalSessionRow, task: TaskItem): void {
    cursorRequest.value = taskKey(row, task.id)
    options.openTask(row, task)
  }

  function clickSession(row: TerminalSessionRow): void {
    cursorRequest.value = sessionKey(row)
    paneMayAutoFocus.value = true
    options.selectSession(row.slug)
  }

  // Enter on a row the walk only stops at because no terminal is behind it
  // starts one; a click still just opens it, next to the pane's Start button.
  function enterSession(row: TerminalSessionRow): void {
    cursorRequest.value = sessionKey(row)
    paneMayAutoFocus.value = true
    if (options.rowRunning(row)) options.selectSession(row.slug)
    else void options.startSession(row.slug)
  }

  return {
    root,
    filterInput,
    cursorRequest,
    tabStopKey,
    onKeydown,
    onFocusOut,
    focusTree,
    focusFilter,
    openWindow,
    clickView,
    clickTask,
    clickSession,
    enterSession,
  }
}
