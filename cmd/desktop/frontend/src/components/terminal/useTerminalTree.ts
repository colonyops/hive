import { useIntervalFn } from '@vueuse/core'
import { computed, onScopeDispose, watch } from 'vue'
import { useSessionStatuses } from '../../composables/useSessionStatuses'
import { useTerminalWindowListings } from '../../composables/useTerminalWindowListings'
import { useWailsEvent } from '../../composables/useWailsEvent'
import { activityIndicator, type StatusIndicator } from '../../lib/agentActivity'
import { agentIconID, type AgentIconID } from '../../lib/agentIcon'
import { orderedTabs, type PanelTab } from '../../lib/panelLayout'
import type { WindowState } from '../../lib/terminalClient'
import type { TaskItem } from '../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import { windowIdOf, windowOrder, windowTabId } from '../../lib/windowTabs'
import { useAgentSessionsAll } from '../../stores/useAgentSessionsAll'
import { useAssignedTasks } from '../../stores/useAssignedTasks'
import { usePanelLayouts } from '../../stores/usePanelLayouts'
import { useTerminalAvailability } from '../../stores/useTerminalAvailability'
import { useTerminalPinnedChats } from '../../stores/useTerminalPinnedChats'
import {
  serverHue,
  terminalSessionGroups,
  useTerminalSessions,
  type ServerHue,
  type TerminalSessionGroup,
  type TerminalSessionRow,
} from '../../stores/useTerminalSessions'
import { useTerminalShowWindows } from '../../stores/useTerminalShowWindows'
import type { TerminalPool } from './useTerminalPool'

// One keyed list feeds a session's subtree whichever source is fresher, so the
// listed -> live swap on attach patches rows in place (window ids are stable
// across the swap) instead of unmounting one branch and mounting the other.
export interface TreeWindowRow {
  windowId: string
  name: string
  active: boolean
  live: boolean
  indicator: StatusIndicator | null
  /** Whose mark the row carries: the tool hive detected, or failing that the window's name. */
  agent?: AgentIconID
}

/**
 * A row under a session: a window or a view, each the mirror of one tab, or a
 * task the session has claimed, which opens in the session's Tasks tab.
 */
export interface TreeItem {
  key: string
  /** The tab this row mirrors, which is what a drag moves. A task row mirrors none. */
  tabId: string
  win: TreeWindowRow | null
  view: { panel: string; tab: PanelTab } | null
  task?: TaskItem
}

export type TerminalTree = ReturnType<typeof useTerminalTree>

const SERVER_POLL_MS = 30_000

/**
 * The session tree's model: which rows exist, whether tmux is holding each one,
 * and the windows under them. Rows come from hive's listing, the scratch
 * terminal, and the pinned agent chats. A pinned chat is a tmux session
 * addressed like a hive one (ADR agent-workspace-sessions-are-tmux-sessions),
 * but nothing in hive's listing or status projection knows about it, which is
 * the axis `isHiveSession` splits on.
 */
export function useTerminalTree(options: { pool: TerminalPool; active: () => boolean }) {
  const { pool, activeSlug } = options.pool
  const panelLayouts = usePanelLayouts()
  const { client } = useTerminalAvailability()
  const {
    sessions: sessionRows,
    scratch: scratchRow,
    loading: sessionsLoading,
    loaded: sessionsLoaded,
    error: sessionsError,
    reload: reloadLocalSessions,
    sessionRepository,
    sessionServer,
    servers,
    serversError,
    serversLoaded,
    reloadServers,
  } = useTerminalSessions()
  const { rows: chatRows, slugs: chatSlugs, unpinSlug, chatIdOf } = useTerminalPinnedChats()
  const { tasksOf } = useAssignedTasks()
  const { recents, recentsLoaded, reload: reloadRecents } = useAgentSessionsAll()
  const {
    statuses: sessionStatuses,
    loaded: statusesLoaded,
    startPolling: startStatusPolling,
    stopPolling: stopStatusPolling,
  } = useSessionStatuses()
  const { showWindows: showAllWindows, ready: showAllWindowsReady } = useTerminalShowWindows()
  const { listings: sessionWindows, settled: listingsSettled, refresh: refreshListings } = useTerminalWindowListings()

  // The tree is the attach surface, so only an active session belongs in it: a
  // recycled or corrupted one has no checkout left to open a terminal in. They
  // still arrive in the listing, which is what prune counts and acts on.
  const activeSessions = computed(() => sessionRows.value.filter((row) => row.state === 'active'))
  // An offline server's last-known rows stay in the tree but out of this set:
  // nothing can attach to them until the server answers again.
  const serverSessions = computed(() =>
    servers.value.flatMap((list) => list.sessions.filter((row) => row.state === 'active' && !row.offline)),
  )
  const serverNames = computed(() => servers.value.map((list) => list.server.name))
  const offlineServers = computed(() =>
    servers.value
      .filter((list) => list.server.state !== 'connected')
      .map((list) => ({ ...list.server, sessions: list.sessions.filter((row) => row.state === 'active').length })),
  )

  function hue(server: string): ServerHue {
    return serverHue(serverNames.value, server)
  }

  // An offline row is out of `attachable` but not gone: only a server that
  // answers without the session says it is gone.
  function isOfflineSlug(slug: string): boolean {
    return servers.value.some((list) => list.sessions.some((row) => row.offline && row.slug === slug))
  }

  // Whether a slug on a server can be judged yet. A server that has not
  // answered says nothing about its sessions, so a remembered one has to wait.
  function serverPending(slug: string): boolean {
    if (!slug.includes(':')) return false
    if (!serversLoaded.value || serversError.value) return true
    const name = slug.slice(0, slug.indexOf(':'))
    const list = servers.value.find((candidate) => candidate.server.name === name)
    return !!list && list.server.state !== 'connected'
  }

  // The scratch terminal and the pinned chats are part of this set rather than
  // beside it: the pool, the window sweep and the watcher that lets go of a
  // session the listing stopped carrying all read it. Unpinning a chat is
  // exactly that removal, which is what detaches it.
  const attachable = computed(() => [
    ...chatRows.value,
    ...(scratchRow.value ? [scratchRow.value] : []),
    ...activeSessions.value,
    ...serverSessions.value,
  ])
  const sessionGroups = computed(() =>
    terminalSessionGroups(activeSessions.value, scratchRow.value, chatRows.value, servers.value),
  )
  const attachedRow = computed(() => attachable.value.find((row) => row.slug === activeSlug.value) ?? null)

  // The tree has no other way to learn whether tmux is holding one of these, so
  // the sweep asks about them whatever "always show windows" says.
  // A server's sessions are swept too: the status poll reports nothing for a
  // server that fails it, so it cannot tell a stopped terminal from an
  // unanswered poll, and the sweep is the only source of a server row's liveness.
  const alwaysSwept = computed(() => [
    ...chatRows.value,
    ...(scratchRow.value ? [scratchRow.value] : []),
    ...serverSessions.value,
  ])
  const prunableCount = computed(() => sessionRows.value.filter((row) => row.state !== 'active').length)

  function isScratch(row: TerminalSessionRow): boolean {
    return !!scratchRow.value && row.slug === scratchRow.value.slug
  }

  function isChat(row: TerminalSessionRow): boolean {
    return chatSlugs.value.has(row.slug)
  }

  function isHiveSession(row: TerminalSessionRow): boolean {
    return !isScratch(row) && !isChat(row)
  }

  /** A hive session on a server: no local checkout or agents. */
  function isServerSession(row: TerminalSessionRow): boolean {
    return !!row.server
  }

  function reloadSessions(): Promise<void> {
    void reloadServers()
    return reloadLocalSessions()
  }

  // Not keyed on the attached slug: attaching cannot change another session's
  // windows, and sweeping on every switch cost the switch itself. Held while
  // off-screen (an unattached session answers a listing by spawning tmux twice)
  // and until the session list has landed (sweeping a set we know is stale
  // would report the listings settled before the real ones are in flight).
  function sweepListings(): void {
    const transport = client.value
    if (!options.active() || !transport || !sessionsLoaded.value) return
    if (showAllWindows.value) void refreshListings(transport, attachable.value)
    else if (alwaysSwept.value.length) void refreshListings(transport, alwaysSwept.value)
  }

  watch([showAllWindows, attachable, client, sessionsLoaded, options.active], sweepListings)
  watch(options.pool.endedSlugs, sweepListings)

  // Re-entry revalidates: the hub is where sessions are created, renamed and
  // deleted. The chat rows come from the Agents area's own listing, which
  // nothing else in this mode refreshes.
  watch(
    options.active,
    (active) => {
      if (!active) {
        stopStatusPolling()
        return
      }
      void reloadRecents()
      void reloadServers()
      startStatusPolling()
    },
    { immediate: true },
  )
  onScopeDispose(stopStatusPolling)

  // Nothing tells this app that a session changed on a server, so the
  // servers' lists are read again on a timer while the mode is on screen.
  const serverPoll = useIntervalFn(() => void reloadServers(), SERVER_POLL_MS, { immediate: false })
  watch(options.active, (active) => (active ? serverPoll.resume() : serverPoll.pause()), { immediate: true })

  // Session creation runs as a job, so jobs:updated is what lands a launched
  // session; sessions:updated covers the CLI writing hive.db from another process.
  useWailsEvent('jobs:updated', () => void reloadSessions())
  useWailsEvent('sessions:updated', () => void reloadSessions())

  // Hive's status projection is keyed by session id and knows nothing about the
  // scratch terminal or a pinned chat, so those read their liveness off the
  // window sweep and their own live attach.
  function rowRunning(row: TerminalSessionRow): boolean {
    if (isHiveSession(row) && !isServerSession(row)) return !!sessionStatuses.value[row.id]?.running
    if (sessionWindows.value[row.slug]?.length) return true
    const live = pool.get(row.slug)
    return !!live && live.status.value !== 'ended'
  }

  // Greyed only once its state is known: undefined until the first status poll
  // (or window sweep) lands.
  function rowIdle(row: TerminalSessionRow): boolean {
    if (isHiveSession(row) && !isServerSession(row)) return sessionStatuses.value[row.id]?.running === false
    return listingsSettled.value && !rowRunning(row)
  }

  function groupAttached(group: TerminalSessionGroup): boolean {
    return group.sessions.some((row) => row.slug === activeSlug.value)
  }

  function groupRunning(group: TerminalSessionGroup): boolean {
    return group.sessions.some(rowRunning)
  }

  function windowStatus(row: TerminalSessionRow, windowId: string) {
    return sessionStatuses.value[row.id]?.windows?.find((window) => window.windowId === windowId)
  }

  function windowIndicator(row: TerminalSessionRow, windowId: string): StatusIndicator | null {
    const status = windowStatus(row, windowId)
    return status ? activityIndicator(status.status, status.tool) : null
  }

  function windowAgent(row: TerminalSessionRow, windowId: string, name: string): AgentIconID | undefined {
    return agentIconID(windowStatus(row, windowId)?.tool ?? '') ?? agentIconID(name)
  }

  // The scratch section is exempt from "always show windows": its tabs are the
  // section itself, and hiding them leaves a heading that says nothing.
  function listedWindows(row: TerminalSessionRow): WindowState[] {
    if (!showAllWindows.value && !isScratch(row)) return []
    return sessionWindows.value[row.slug] ?? []
  }

  // A pooled session's live tab set is fresher than its listing, but while its
  // attach is in flight the cached listing stands in so selecting a session does
  // not collapse its subtree. A chat that holds only its conversation is a leaf;
  // once it holds another window or a view, its rows are how to reach each one.
  function buildWindowRows(row: TerminalSessionRow): TreeWindowRow[] {
    const layout = panelLayouts.layoutOf(row.id)
    const rows = unorderedWindowRows(row)
    if (isChat(row) && rows.length <= 1 && orderedTabs(layout).every(({ tab }) => windowIdOf(tab))) return []
    const order = windowOrder(layout)
    const rank = (windowId: string): number => {
      const at = order.indexOf(windowId)
      return at < 0 ? order.length : at
    }
    return rows.sort((a, b) => rank(a.windowId) - rank(b.windowId))
  }

  function unorderedWindowRows(row: TerminalSessionRow): TreeWindowRow[] {
    const live = pool.get(row.slug)
    if (live?.tabs.value.length && (row.slug === activeSlug.value || showAllWindows.value || isScratch(row))) {
      return live.tabs.value.map((tab) => ({
        windowId: tab.windowId,
        name: tab.name || tab.windowId,
        active: row.slug === activeSlug.value && tab.windowId === live.activeWindowId.value,
        live: true,
        indicator: windowIndicator(row, tab.windowId),
        agent: windowAgent(row, tab.windowId, tab.name),
      }))
    }
    return listedWindows(row).map((win) => ({
      windowId: win.windowId,
      name: win.name || win.windowId,
      active: false,
      live: false,
      indicator: windowIndicator(row, win.windowId),
      agent: windowAgent(row, win.windowId, win.name),
    }))
  }

  // Keyed by session id and derived once per invalidation: the template and the
  // keyboard walk read every session's rows per render, and deriving them per
  // call re-ran the whole tree on every status poll.
  const windowRows = computed<Record<string, TreeWindowRow[]>>(() => {
    const rows: Record<string, TreeWindowRow[]> = {}
    for (const row of attachable.value) rows[row.id] = buildWindowRows(row)
    return rows
  })

  function windowRowsFor(row: TerminalSessionRow): TreeWindowRow[] {
    return windowRows.value[row.id] ?? []
  }

  // The rows mirror the tabs, in the layout's order. A window no tab holds yet,
  // as before the session's first attach, follows them: that is where the window
  // chords count it, so the walk and the chords agree.
  function buildTreeItems(row: TerminalSessionRow): TreeItem[] {
    const windows = windowRowsFor(row)
    const tabs = orderedTabs(panelLayouts.layoutOf(row.id))
    const placed = tabs.flatMap(({ panel, tab }): TreeItem[] => {
      const windowId = windowIdOf(tab)
      if (!windowId) return [{ key: `view:${tab.id}`, tabId: tab.id, win: null, view: { panel, tab } }]
      const win = windows.find((candidate) => candidate.windowId === windowId)
      return win ? [{ key: win.windowId, tabId: tab.id, win, view: null }] : []
    })
    const unplaced = windows
      .filter((win) => !tabs.some(({ tab }) => tab.id === windowTabId(win.windowId)))
      .map((win) => ({ key: win.windowId, tabId: windowTabId(win.windowId), win, view: null }))
    const tasks = claimedTasks(row).map((task) => ({ key: `task:${task.id}`, tabId: '', win: null, view: null, task }))
    return [...placed, ...unplaced, ...tasks]
  }

  // Tasks live in this machine's hive.db, so a server's session claims none here.
  function claimedTasks(row: TerminalSessionRow): readonly TaskItem[] {
    if (isScratch(row) || isServerSession(row)) return []
    const claimant = isChat(row) ? chatIdOf(row.slug) : row.id
    return claimant ? tasksOf(claimant) : []
  }

  const treeItems = computed<Record<string, TreeItem[]>>(() => {
    const items: Record<string, TreeItem[]> = {}
    for (const row of attachable.value) items[row.id] = buildTreeItems(row)
    return items
  })

  function treeItemsFor(row: TerminalSessionRow): TreeItem[] {
    return treeItems.value[row.id] ?? []
  }

  return {
    activeSessions,
    attachable,
    attachedRow,
    sessionGroups,
    alwaysSwept,
    prunableCount,
    recents,
    reloadRecents,
    recentsLoaded,
    chatSlugs,
    unpinSlug,
    sessionsLoading,
    sessionsLoaded,
    sessionsError,
    reloadSessions,
    sessionRepository,
    statusesLoaded,
    showAllWindows,
    showAllWindowsReady,
    listingsSettled,
    refreshListings,
    sweepListings,
    isScratch,
    isChat,
    isHiveSession,
    isServerSession,
    servers,
    serversError,
    offlineServers,
    isOfflineSlug,
    serverPending,
    reloadServers,
    serversLoaded,
    hue,
    sessionServer,
    rowRunning,
    rowIdle,
    groupAttached,
    groupRunning,
    windowStatus,
    windowAgent,
    windowRowsFor,
    treeItemsFor,
  }
}
