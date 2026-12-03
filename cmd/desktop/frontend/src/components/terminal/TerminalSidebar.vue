<script setup lang="ts">
import { computed, nextTick, proxyRefs, ref, toRef, useTemplateRef, watch } from 'vue'
import { useNow } from '@vueuse/core'
import IconChevronDown from '~icons/lucide/chevron-down'
import IconCircleAlert from '~icons/lucide/circle-alert'
import IconChevronRight from '~icons/lucide/chevron-right'
import IconChevronsDownUp from '~icons/lucide/chevrons-down-up'
import IconChevronsUpDown from '~icons/lucide/chevrons-up-down'
import IconEllipsisVertical from '~icons/lucide/ellipsis-vertical'
import IconMessagesSquare from '~icons/lucide/messages-square'
import IconPinOff from '~icons/lucide/pin-off'
import IconPlus from '~icons/lucide/plus'
import IconRotateCw from '~icons/lucide/rotate-cw'
import IconServer from '~icons/lucide/server'
import IconTrash from '~icons/lucide/trash-2'
import IconX from '~icons/lucide/x'
import IconButton from '@hive/ui/components/ui/IconButton.vue'
import AppMenu from '@hive/ui/components/ui/AppMenu.vue'
import BaseBadge from '@hive/ui/components/ui/BaseBadge.vue'
import BaseIconBadge from '@hive/ui/components/ui/BaseIconBadge.vue'
import EmptyState from '@hive/ui/components/ui/EmptyState.vue'
import InlineError from '@hive/ui/components/ui/InlineError.vue'
import Kbd from '@hive/ui/components/ui/Kbd.vue'
import PanelResizeHandle from '@hive/ui/components/ui/PanelResizeHandle.vue'
import TreeRail from '@hive/ui/components/ui/TreeRail.vue'
import SessionAddMenu from './SessionAddMenu.vue'
import SessionTabIcon from './SessionTabIcon.vue'
import { useTerminalAgentIcons } from '../../stores/useTerminalAgentIcons'
import SessionRowMenu from '../SessionRowMenu.vue'
import SessionTagsIndicator from '../SessionTagsIndicator.vue'
import SidebarToolbar from '../sidebar/SidebarToolbar.vue'
import SessionFilterButton from './SessionFilterButton.vue'
import SessionViewBar from './SessionViewBar.vue'
import SessionViewDialogs from './SessionViewDialogs.vue'
import { dropClass, dropEdge, useDragReorder } from '../../composables/useDragReorder'
import { formatCombo, useKeybindings } from '../../composables/useKeybindings'
import { useNewSession } from '../../composables/useNewSession'
import { useResizablePanel } from '@hive/ui/composables/useResizablePanel'
import { TERMINAL_SIDEBAR } from '../../lib/modeSidebars'
import { useSelectionRail } from '@hive/ui/composables/useSelectionRail'
import type { OrderDropTarget } from '../../lib/listOrder'
import { closeTab, moveTabBeside, focusedTab } from '../../lib/panelLayout'
import { focusedWindow, windowIdOfTab, windowOrder } from '../../lib/windowTabs'
import { paneMayAutoFocus, terminalTreeFocused } from '../../lib/terminalTree'
import { usePanelLayouts } from '../../stores/usePanelLayouts'
import { sessionAgeDays, useTerminalSessionAge } from '../../stores/useTerminalSessionAge'
import type { TerminalSessionGroup, TerminalSessionRow } from '../../stores/useTerminalSessions'
import type { MenuEntry } from '@hive/ui/types/menu'
import { appletIdOf } from '../../lib/appletTabs'
import { useApplets } from '../../stores/useApplets'
import type { PanelTab } from '../../lib/panelLayout'
import { viewOfTab } from './panelViews'
import { useTerminalModeContext } from './terminalModeContext'
import { useTreeRowMenus, windowMenuKey } from './useTreeRowMenus'
import type { TreeItem, TreeWindowRow } from './useTerminalTree'
import { viewKey } from './useTreeKeyboardNav'

const props = defineProps<{ active: boolean }>()
const { monochrome: monochromeAgentIcons } = useTerminalAgentIcons()
const { pool, tree, view, viewMenus, nav, attach, ops, rename, sessions, panels } = useTerminalModeContext()
const applets = useApplets()

const sessionRename = ref<{ id: string; name: string } | null>(null)
const sessionRenameInputs = useTemplateRef<HTMLInputElement[]>('sessionRenameInput')

async function startSessionRename(row: TerminalSessionRow): Promise<void> {
  if (!tree.isHiveSession(row) || row.offline) return
  paneMayAutoFocus.value = false
  sessionRename.value = { id: row.id, name: row.name }
  await nextTick()
  const input = sessionRenameInputs.value?.[0]
  input?.focus()
  input?.select()
}

function commitSessionRename(row: TerminalSessionRow): void {
  const draft = sessionRename.value
  if (draft?.id !== row.id) return
  sessionRename.value = null
  if (!row.offline) void sessions.renameSession(row, draft.name)
}

watch(
  () => props.active,
  (active) => {
    if (!active) sessionRename.value = null
  },
)

function viewRowLabel(tab: PanelTab): string {
  return applets.tabTitle(tab) ?? viewOfTab(tab)?.label ?? tab.id
}
const { openBlank: openNewSession } = useNewSession()
const panelLayouts = usePanelLayouts()

function viewRowActive(row: TerminalSessionRow, tabId: string): boolean {
  return row.slug === pool.visibleSlug && focusedTab(panelLayouts.layoutOf(row.id)) === tabId
}

// tmux's active window is not what the keyboard is in while a view has the focus.
function windowRowActive(row: TerminalSessionRow, win: TreeWindowRow): boolean {
  return win.active && !(row.slug === pool.visibleSlug && !focusedWindow(panelLayouts.layoutOf(row.id)))
}

function closeViewRow(row: TerminalSessionRow, panel: string, tabId: string): void {
  panelLayouts.apply(row.id, (layout) => closeTab(layout, panel, tabId))
}
const menus = proxyRefs(useTreeRowMenus({ windowMenuAllowed: ops.rowHasWindowActions }))
const sidebarEl = toRef(nav, 'root')
const filterInput = toRef(nav, 'filterInput')
const { enabled: showSessionAge, thresholdDays: sessionAgeThresholdDays } = useTerminalSessionAge()
const now = useNow({ interval: 60_000 })
const sessionAgeBadges = computed<Record<string, { days: number; title: string }>>(() => {
  if (!showSessionAge.value) return {}
  const badges: Record<string, { days: number; title: string }> = {}
  for (const row of tree.activeSessions) {
    const days = sessionAgeDays(row.createdAt, sessionAgeThresholdDays.value, now.value.getTime())
    if (days === null || !row.createdAt) continue
    badges[row.id] = {
      days,
      title: `Started ${new Date(row.createdAt).toLocaleString()}; ${days} ${days === 1 ? 'day' : 'days'} old`,
    }
  }
  return badges
})

const sidebarMenuEntries = computed<MenuEntry[]>(() => [
  ...viewMenus.viewEntries,
  { kind: 'separator' },
  {
    kind: 'action',
    id: 'reload',
    label: tree.sessionsLoading ? 'Reloading sessions…' : 'Reload sessions',
    icon: IconRotateCw,
    disabled: tree.sessionsLoading,
    testid: 'terminal-sessions-refresh',
  },
  { kind: 'separator' },
  {
    kind: 'action',
    id: 'collapse-all',
    label: 'Collapse all',
    icon: IconChevronsDownUp,
    testid: 'terminal-sessions-collapse-all',
  },
  {
    kind: 'action',
    id: 'expand-all',
    label: 'Expand all',
    icon: IconChevronsUpDown,
    testid: 'terminal-sessions-expand-all',
  },
  { kind: 'separator' },
  {
    kind: 'action',
    id: 'prune',
    label: tree.prunableCount ? `Prune ${tree.prunableCount} recycled…` : 'Nothing to prune',
    icon: IconTrash,
    testid: 'terminal-sessions-prune',
  },
])

function onSidebarMenuSelect(id: string): void {
  if (viewMenus.onViewSelect(id)) return
  if (id === 'reload') void tree.reloadSessions()
  else if (id === 'collapse-all' || id === 'expand-all') {
    view.expansion.setAll(id === 'expand-all')
    view.sessionExpansion.setAll(id === 'expand-all')
  } else if (id === 'prune' && tree.prunableCount) sessions.requestPrune(tree.prunableCount)
}

// A chat's own lifecycle stays in the Chats area, which owns its record; this
// menu offers the two things only the pin created. Unpinning drops the row from
// `attachable`, which is what detaches it; the agent keeps running (ADR
// agent-workspace-sessions-are-tmux-sessions).
const chatMenuEntries: MenuEntry[] = [
  {
    kind: 'action',
    id: 'open-in-agents',
    label: 'Open in Chats',
    icon: IconMessagesSquare,
    testid: 'terminal-chat-open-in-agents',
  },
  { kind: 'separator' },
  { kind: 'action', id: 'unpin', label: 'Unpin from Code', icon: IconPinOff, testid: 'terminal-chat-unpin' },
]

function onChatMenuSelect(row: TerminalSessionRow, id: string): void {
  menus.openRow = ''
  if (id === 'unpin') void tree.unpinSlug(row.slug)
  else if (id === 'open-in-agents') ops.openChatInAgents(row)
}

function serverOffline(name: string): boolean {
  return tree.offlineServers.some((server) => server.name === name)
}

function hostTitle(row: TerminalSessionRow): string {
  const server = tree.servers.find((list) => list.server.name === row.server)?.server
  if (row.offline) return `${row.server} is ${server?.state ?? 'offline'}`
  return server?.ssh ? `${row.server} · ${server.ssh}` : row.server
}

function terminalState(row: TerminalSessionRow): 'running' | 'stopped' | undefined {
  if (tree.rowRunning(row)) return 'running'
  return tree.rowIdle(row) ? 'stopped' : undefined
}

// A chat is picked to work in it, and its tabs are how to reach each part of it.
function pickSession(
  group: TerminalSessionGroup,
  row: TerminalSessionRow,
  pick: (row: TerminalSessionRow) => void,
): void {
  if (group.kind === 'chats') view.sessionExpansion.unfold(row)
  pick(row)
}

function runWindowAction(row: TerminalSessionRow, windowId: string, entryID: string): void {
  menus.openWindow = ''
  ops.runWindowAction(row, windowId, entryID)
}

// The chord worth showing is the one that leaves where focus already is.
const { combosFor } = useKeybindings()
const focusHint = computed(() => {
  const inTree = terminalTreeFocused.value
  const combo = combosFor(inTree ? 'terminal.focus-pane' : 'terminal.focus-sidebar')[0]
  if (!combo) return null
  return { keys: formatCombo(combo), label: inTree ? 'terminal' : 'tree' }
})

const { size: sidebarWidth, startResize, step } = useResizablePanel(TERMINAL_SIDEBAR.panel)

// The selection markers are two elements that travel: one tracks the attached
// session, one the active window. Measured off the rows, because row heights
// differ by kind and a group's own height animates.
const treeContent = ref<HTMLElement | null>(null)
const treeSettled = ref(false)
const { rails, update: settleRails } = useSelectionRail(
  treeContent,
  [
    '[data-testid="terminal-session-row"][data-attached="true"]',
    '[data-testid="terminal-window-row"][data-active="true"], [data-testid="terminal-view-row"][data-active="true"]',
  ],
  {
    sources: [
      () => pool.activeSlug,
      () => pool.current?.activeWindowId.value,
      () => focusedTab(panels.layout),
      () => windowOrder(panels.layout).join(' '),
    ],
    settle: () => treeSettled.value,
  },
)

// Motion stays off until the tree has been through a frame: on the first paint
// every row is an enter, so the panel would animate in as one block and the
// rails would force layout through all of it. A reveal is a first paint too: a
// mode hidden with v-show measures every row at 0, so the update that shows it
// would FLIP each row in from the top of the panel.
let settleRun = 0
function settleTree(): void {
  const run = ++settleRun
  void nextTick(() =>
    requestAnimationFrame(() =>
      requestAnimationFrame(() => {
        if (run !== settleRun) return
        treeSettled.value = true
        settleRails()
      }),
    ),
  )
}
watch(
  () => view.ready,
  (ready) => {
    if (ready && props.active) settleTree()
  },
  { immediate: true },
)
// Ahead of the render, which is what has to see motion off.
watch(
  () => props.active,
  (shown) => {
    settleRun++
    treeSettled.value = false
    if (shown && view.ready) settleTree()
  },
)

// Expand/collapse animates the measured height; the hooks pin the start and end
// values and .tree-expand-* carries the transition. The animated element holds
// nothing but the panel, because a box cannot shrink below its own padding.
function settleHeight(el: Element): void {
  ;(el as HTMLElement).style.height = ''
}
const expandHooks = {
  onEnter(el: Element): void {
    const panel = el as HTMLElement
    panel.style.height = '0'
    panel.getBoundingClientRect() // commit the collapsed height before the target lands
    panel.style.height = `${panel.scrollHeight}px`
  },
  onAfterEnter: settleHeight,
  onEnterCancelled: settleHeight,
  onLeave(el: Element): void {
    const panel = el as HTMLElement
    panel.style.height = `${panel.scrollHeight}px`
    panel.getBoundingClientRect()
    panel.style.height = '0'
  },
}

// A window can only land back in the session it came from, and is movable only
// while that session holds a control client, which is exactly when the tree
// renders its live tabs.
const windowDrag = useDragReorder<{ slug: string; tabId: string }, OrderDropTarget & { tabId: string }>({
  mime: 'application/x-hive-terminal-window',
  payload: (dragged) => dragged.tabId,
  onDrop: (dragged, target) => {
    const row = tree.attachable.find((candidate) => candidate.slug === dragged.slug)
    if (!row) return
    panelLayouts.apply(row.id, (layout) => moveTabBeside(layout, dragged.tabId, target.tabId, target.edge))
    // tmux's order drives the window chords, so a window takes its place there too.
    const layout = panelLayouts.layoutOf(row.id)
    const windowId = windowIdOfTab(layout, dragged.tabId)
    if (!windowId) return
    const session = pool.pool.get(dragged.slug)
    const position = windowOrder(layout).indexOf(windowId)
    if (session && position >= 0) void session.moveWindow(windowId, position)
  },
})
const { target: windowDropTarget } = windowDrag

// Both edges of the dragged window name the gap it already fills, so neither marks a move.
function onWindowDragOver(event: DragEvent, row: TerminalSessionRow, item: TreeItem): void {
  const dragged = windowDrag.dragging.value
  const movable = dragged?.slug === row.slug && dragged.tabId !== item.tabId
  windowDrag.over(
    event,
    movable ? { id: windowMenuKey(row, item.key), tabId: item.tabId, edge: dropEdge(event) } : null,
  )
}

function draggingWindowRow(slug: string, tabId: string): boolean {
  const dragged = windowDrag.dragging.value
  return dragged?.slug === slug && dragged.tabId === tabId
}

// A fold must not hide an agent that is blocked on the user.
function foldedNeedsApproval(row: TerminalSessionRow): boolean {
  if (view.sessionExpansion.expanded(row)) return false
  return tree
    .treeItemsFor(row)
    .some((item) => item.win && tree.windowStatus(row, item.win.windowId)?.status === 'approval')
}
</script>

<template>
  <aside
    ref="sidebarEl"
    class="relative flex shrink-0 flex-col border-r border-border bg-sidebar"
    :style="{ width: sidebarWidth + 'px' }"
    data-testid="terminal-session-sidebar"
    tabindex="-1"
    @keydown="nav.onKeydown"
    @focusin="terminalTreeFocused = true"
    @focusout="nav.onFocusOut"
  >
    <SidebarToolbar
      ref="filterInput"
      v-model="view.query"
      filter-label="Filter sessions"
      new-label="New session"
      menu-label="Session list actions"
      :menu-entries="sidebarMenuEntries"
      :loading="tree.sessionsLoading || (!view.ready && !tree.sessionsError)"
      testid="terminal-sessions"
      new-testid="terminal-new-session"
      @escape="nav.focusTree"
      @keydown.down.prevent="nav.focusTree"
      @keydown.enter.prevent="nav.focusTree"
      @new="
        openNewSession(
          tree.sessionRepository(pool.activeSlug),
          'repository',
          undefined,
          tree.sessionServer(pool.activeSlug),
        )
      "
      @select="onSidebarMenuSelect"
    >
      <SessionFilterButton />
    </SidebarToolbar>
    <SessionViewBar />
    <SessionViewDialogs />
    <div class="hive-scroll min-h-0 flex-1 overflow-y-auto pb-4">
      <InlineError
        v-if="tree.sessionsError"
        testid="terminal-sessions-error"
        variant="line"
        class="px-3 py-2"
        :message="tree.sessionsError"
      />
      <!-- The rails' positioning context, and the box whose resize tells them a row moved. -->
      <div ref="treeContent" class="relative" :class="{ 'tree-settling': !treeSettled }">
        <div
          v-for="group in view.ready ? view.groups : []"
          :key="group.key"
          class="border-t border-border first:border-t-0"
        >
          <!-- Chats take a repository's header: it heads several rows, so its name cannot be one of them. -->
          <div
            v-if="group.kind !== 'scratch'"
            class="repo-group"
            role="button"
            tabindex="0"
            :data-testid="group.kind === 'chats' ? 'terminal-chats-group' : 'terminal-repo-group'"
            :data-repo="group.key"
            :aria-expanded="view.expansion.expanded(group)"
            @click="view.expansion.toggle(group)"
            @keydown.enter.self.prevent="view.expansion.toggle(group)"
            @keydown.space.self.prevent="view.expansion.toggle(group)"
          >
            <span class="min-w-0 truncate text-body text-text">{{ group.name }}</span>
            <span
              v-if="group.servers?.length"
              class="flex shrink-0 items-center gap-0.75"
              data-testid="terminal-repo-hosts"
            >
              <span
                v-for="name in group.servers"
                :key="name"
                class="size-1.5 rounded-full"
                :class="serverOffline(name) ? 'border border-severity-error bg-transparent' : tree.hue(name).fill"
                :title="serverOffline(name) ? `${name} is offline` : name"
              />
            </span>
            <div class="group-trailing" @click.stop>
              <span
                class="group-count font-mono text-caption"
                :class="tree.groupAttached(group) ? 'text-accent' : 'text-text-4'"
                >{{ group.sessions.length }}</span
              >
              <IconButton
                v-if="group.kind === 'repo' && group.sessions[0]?.repo"
                :label="`New session in ${group.name}`"
                :icon="IconPlus"
                size="sm"
                class="row-action group-add"
                data-testid="terminal-repo-new-session"
                @click="openNewSession(group.sessions[0].repo)"
              />
            </div>
            <span class="fold-cell text-text-4">
              <component :is="view.expansion.expanded(group) ? IconChevronDown : IconChevronRight" class="size-3" />
            </span>
          </div>
          <!-- The scratch terminal's heading is its session row, so it carries the row's controls and
               is a div: a button cannot hold one. -->
          <template v-else>
            <div
              v-for="row in group.sessions"
              :key="row.id"
              class="group-row"
              :class="{ 'menu-open': menus.openRow === row.id }"
              role="button"
              tabindex="-1"
              data-testid="terminal-scratch-heading"
              :data-slug="row.slug"
              :aria-expanded="view.expansion.expanded(group)"
              @click="view.expansion.toggle(group)"
              @keydown.enter.self.prevent="view.expansion.toggle(group)"
              @keydown.space.self.prevent="view.expansion.toggle(group)"
              @contextmenu.prevent="menus.toggleRow(row, $event)"
            >
              <span class="min-w-0 truncate text-body text-text" :title="row.slug">{{ group.name }}</span>
              <div class="row-trailing row-trailing-fold ml-auto" data-testid="terminal-session-trailing" @click.stop>
                <IconButton
                  label="New tab"
                  :icon="IconPlus"
                  size="sm"
                  class="row-action row-lead"
                  data-testid="terminal-new-window"
                  @click="panels.newWindow(row)"
                />
                <IconButton
                  :ref="(el) => menus.setRowToggle(row.id, el)"
                  label="Terminal actions"
                  :icon="IconEllipsisVertical"
                  size="sm"
                  class="row-action row-swap"
                  aria-haspopup="menu"
                  :aria-expanded="menus.openRow === row.id"
                  data-testid="terminal-session-menu-toggle"
                  @click="menus.toggleRow(row)"
                />
                <SessionRowMenu
                  v-if="menus.openRow === row.id"
                  :session="row"
                  scratch
                  :terminal="terminalState(row)"
                  :flip="menus.rowFlip"
                  :ignore="[menus.rowToggle(row.id)]"
                  @close="menus.openRow = ''"
                  @start="attach.startSession(row.slug)"
                  @kill="ops.requestKill(row)"
                />
                <span class="fold-cell row-fold text-text-4" @click="view.expansion.toggle(group)">
                  <component :is="view.expansion.expanded(group) ? IconChevronDown : IconChevronRight" class="size-3" />
                </span>
              </div>
            </div>
          </template>
          <Transition name="tree-expand" v-bind="expandHooks">
            <div v-if="view.expansion.expanded(group)">
              <TransitionGroup name="tree" tag="div" class="relative flex flex-col border-t border-border bg-app py-1">
                <div v-for="row in group.sessions" :key="row.id">
                  <!-- Not a <button>: the row's menu toggle is one, and buttons cannot nest. -->
                  <div
                    v-if="group.kind !== 'scratch'"
                    class="session-row"
                    :class="{
                      'session-row-attached': row.slug === pool.activeSlug,
                      'session-row-offline': row.offline,
                      'menu-open': menus.openRow === row.id || menus.openNewWindow === row.id,
                    }"
                    role="button"
                    :tabindex="row.offline ? undefined : nav.tabStopKey === `s:${row.id}` ? 0 : -1"
                    :aria-disabled="row.offline || undefined"
                    :data-testid="group.kind === 'chats' ? 'terminal-chat-row' : 'terminal-session-row'"
                    :data-slug="row.slug"
                    :data-tree-key="`s:${row.id}`"
                    :data-attached="row.slug === pool.activeSlug"
                    :data-offline="row.offline || undefined"
                    @click="!row.offline && pickSession(group, row, nav.clickSession)"
                    @keydown.enter.self.prevent="!row.offline && pickSession(group, row, nav.enterSession)"
                    @keydown.space.self.prevent="!row.offline && pickSession(group, row, nav.enterSession)"
                    @contextmenu.prevent="!row.offline && menus.toggleRow(row, $event)"
                  >
                    <input
                      v-if="sessionRename && sessionRename.id === row.id && !row.offline"
                      ref="sessionRenameInput"
                      v-model="sessionRename.name"
                      class="min-w-0 flex-1 bg-transparent text-body text-text outline-none"
                      aria-label="Session name"
                      data-testid="terminal-session-rename-input"
                      autocapitalize="off"
                      autocorrect="off"
                      spellcheck="false"
                      @click.stop
                      @dblclick.stop
                      @keydown.enter.stop.prevent="commitSessionRename(row)"
                      @keydown.esc.stop.prevent="sessionRename = null"
                      @blur="commitSessionRename(row)"
                    />
                    <span
                      v-else
                      class="min-w-0 truncate text-body"
                      :class="{ 'text-text-3': tree.rowIdle(row) }"
                      :title="row.repo ? `${row.slug}\n${row.repo}` : row.slug"
                      data-testid="terminal-session-name"
                      @dblclick.stop="startSessionRename(row)"
                      >{{ row.name }}</span
                    >
                    <BaseIconBadge
                      v-if="row.server"
                      :size="18"
                      rounded="rounded-[5px]"
                      :class="row.offline ? 'bg-severity-error-tint text-severity-error' : tree.hue(row.server).mark"
                      :title="hostTitle(row)"
                      :aria-label="row.offline ? `On ${row.server}, offline` : `On ${row.server}`"
                      role="img"
                      data-testid="terminal-session-host"
                      :data-server="row.server"
                    >
                      <component :is="row.offline ? IconCircleAlert : IconServer" class="size-3" aria-hidden="true" />
                    </BaseIconBadge>
                    <SessionTagsIndicator v-if="group.kind === 'repo'" :tags="row.tags" />
                    <span v-if="sessionRename?.id !== row.id || row.offline" class="flex-1" />
                    <BaseBadge
                      v-if="sessionAgeBadges[row.id]"
                      tone="accent"
                      class="session-age shrink-0 px-1.5 py-0.5 font-mono text-micro leading-none"
                      :title="sessionAgeBadges[row.id].title"
                      :aria-label="`${sessionAgeBadges[row.id].days} ${sessionAgeBadges[row.id].days === 1 ? 'day' : 'days'} old`"
                      data-testid="terminal-session-age"
                    >
                      {{ sessionAgeBadges[row.id].days }}d
                    </BaseBadge>
                    <!-- AppMenu anchors to the positioned row so its panel spans it; the grid
                         overlap keeps this slot from becoming a positioning ancestor. -->
                    <div
                      v-if="!row.offline"
                      class="row-trailing row-trailing-fold"
                      data-testid="terminal-session-trailing"
                      @click.stop
                    >
                      <IconButton
                        v-if="group.kind !== 'chats'"
                        label="New window"
                        :icon="IconPlus"
                        size="sm"
                        class="row-action row-lead"
                        aria-haspopup="menu"
                        :aria-expanded="menus.openNewWindow === row.id"
                        :disabled="ops.agentWindowBusy"
                        data-testid="terminal-new-window"
                        @click="menus.toggleNewWindow(row, $event)"
                      />
                      <SessionAddMenu
                        v-if="menus.openNewWindow === row.id"
                        :row="row"
                        :flip="menus.newWindowFlip"
                        :ignore="[menus.newWindowToggle]"
                        @close="menus.openNewWindow = ''"
                      />
                      <IconButton
                        :ref="(el) => menus.setRowToggle(row.id, el)"
                        :label="group.kind === 'chats' ? 'Chat actions' : 'Session actions'"
                        :icon="IconEllipsisVertical"
                        size="sm"
                        class="row-action row-swap"
                        aria-haspopup="menu"
                        :aria-expanded="menus.openRow === row.id"
                        :data-testid="
                          group.kind === 'chats' ? 'terminal-chat-menu-toggle' : 'terminal-session-menu-toggle'
                        "
                        @click="menus.toggleRow(row)"
                      />
                      <AppMenu
                        v-if="menus.openRow === row.id && group.kind === 'chats'"
                        :entries="chatMenuEntries"
                        :flip="menus.rowFlip"
                        width="min(230px, 100%)"
                        :ignore="[menus.rowToggle(row.id)]"
                        testid="terminal-chat-menu"
                        @select="onChatMenuSelect(row, $event)"
                        @close="menus.openRow = ''"
                      />
                      <SessionRowMenu
                        v-else-if="menus.openRow === row.id"
                        :session="row"
                        :terminal="terminalState(row)"
                        :extra="row.server ? [] : ops.sessionActionEntries"
                        :flip="menus.rowFlip"
                        :ignore="[menus.rowToggle(row.id)]"
                        @extra="ops.runSessionAction(row, $event)"
                        @close="menus.openRow = ''"
                        @start="attach.startSession(row.slug)"
                        @kill="ops.requestKill(row)"
                        @detail="sessions.openDetail(row)"
                        @edit="sessions.requestEdit(row)"
                        @recycle="sessions.requestRecycle(row)"
                        @delete="sessions.requestDelete(row)"
                      />
                      <IconButton
                        v-if="tree.treeItemsFor(row).length"
                        :label="view.sessionExpansion.expanded(row) ? `Collapse ${row.name}` : `Expand ${row.name}`"
                        :icon="view.sessionExpansion.expanded(row) ? IconChevronDown : IconChevronRight"
                        size="sm"
                        class="row-action row-fold"
                        :class="{ 'row-fold-flagged': foldedNeedsApproval(row) }"
                        :aria-expanded="view.sessionExpansion.expanded(row)"
                        data-testid="terminal-session-fold"
                        @click="view.sessionExpansion.toggle(row)"
                      />
                    </div>
                  </div>
                  <Transition name="tree-expand" v-bind="expandHooks">
                    <div
                      v-if="
                        tree.treeItemsFor(row).length &&
                        view.expansion.expanded(group) &&
                        view.sessionExpansion.expanded(row)
                      "
                    >
                      <TransitionGroup name="tree" tag="div" class="relative flex flex-col pb-1">
                        <!-- The slot carries the drag and its marker: the row's ::before and
                             ::after draw the tree connector. -->
                        <div
                          v-for="(item, index) in tree.treeItemsFor(row)"
                          :key="item.key"
                          class="window-slot"
                          :class="[
                            dropClass(windowDropTarget, windowMenuKey(row, item.key)),
                            { 'opacity-40': draggingWindowRow(row.slug, item.tabId) },
                          ]"
                          :draggable="(item.view !== null || !!item.win?.live) && rename.windowId !== item.key"
                          data-testid="terminal-window-slot"
                          @dragstart="windowDrag.start($event, { slug: row.slug, tabId: item.tabId })"
                          @dragover.prevent="onWindowDragOver($event, row, item)"
                          @drop.prevent="windowDrag.drop"
                          @dragend="windowDrag.end"
                        >
                          <div
                            v-if="item.win"
                            class="window-row"
                            :class="{
                              'window-row-flush': group.kind === 'scratch',
                              'window-row-last': index === tree.treeItemsFor(row).length - 1,
                              'window-row-active': windowRowActive(row, item.win),
                              'window-row-on-screen':
                                row.slug === pool.visibleSlug && panels.onScreen.has(item.win.windowId),
                              'has-swap': item.win.live,
                              'menu-open': menus.openWindow === windowMenuKey(row, item.win.windowId),
                            }"
                            role="button"
                            :tabindex="nav.tabStopKey === `w:${row.id}:${item.win.windowId}` ? 0 : -1"
                            :data-testid="item.win.live ? 'terminal-window-row' : 'terminal-listed-window-row'"
                            :data-window-id="item.win.windowId"
                            :data-tree-key="`w:${row.id}:${item.win.windowId}`"
                            :data-active="item.win.live ? windowRowActive(row, item.win) : undefined"
                            @click="nav.openWindow(row, item.win)"
                            @keydown.enter.self.prevent="nav.openWindow(row, item.win)"
                            @keydown.space.self.prevent="nav.openWindow(row, item.win)"
                            @dblclick="rename.start(item.win)"
                            @contextmenu.prevent="menus.toggleWindow(row, item.win.windowId, $event)"
                          >
                            <SessionTabIcon
                              kind="window"
                              :agent="item.win.agent"
                              :class="item.win.agent && !monochromeAgentIcons ? '' : 'text-text-4'"
                            />
                            <input
                              v-if="rename.windowId === item.win.windowId"
                              v-model="rename.draft"
                              class="min-w-0 flex-1 bg-transparent font-mono text-small text-text outline-none"
                              data-testid="terminal-rename-input"
                              autocapitalize="off"
                              autocorrect="off"
                              spellcheck="false"
                              autofocus
                              @click.stop
                              @dblclick.stop
                              @keydown.enter="rename.commit"
                              @keydown.esc="rename.windowId = ''"
                              @blur="rename.commit"
                            />
                            <span v-else class="min-w-0 flex-1 truncate font-mono text-small">{{ item.win.name }}</span>
                            <div class="window-trailing" data-testid="terminal-window-trailing" @click.stop>
                              <IconButton
                                v-if="item.win.live"
                                :label="`Close ${item.win.name}`"
                                :icon="IconX"
                                size="sm"
                                class="row-action row-swap"
                                data-testid="terminal-close-window"
                                @click="ops.requestCloseWindow(row.slug, item.win.windowId, item.win.name)"
                              />
                              <span
                                v-if="item.win.indicator"
                                class="window-status"
                                :class="item.win.indicator.color"
                                :title="item.win.indicator.label"
                                data-testid="terminal-window-status"
                                :data-status="tree.windowStatus(row, item.win.windowId)?.status"
                              >
                                <component
                                  :is="item.win.indicator.icon"
                                  class="size-3"
                                  :class="{ 'animate-spin': item.win.indicator.animated }"
                                  aria-hidden="true"
                                />
                                <span class="sr-only">{{ item.win.indicator.label }}</span>
                              </span>
                              <!-- Only once a configured action targets a window. -->
                              <IconButton
                                v-if="ops.rowHasWindowActions(row)"
                                :ref="(el) => menus.setWindowToggle(windowMenuKey(row, item.key), el)"
                                label="Window actions"
                                :icon="IconEllipsisVertical"
                                size="sm"
                                class="row-action row-lead"
                                aria-haspopup="menu"
                                :aria-expanded="menus.openWindow === windowMenuKey(row, item.win.windowId)"
                                data-testid="terminal-window-menu-toggle"
                                @click="menus.toggleWindow(row, item.win.windowId)"
                              />
                              <AppMenu
                                v-if="menus.openWindow === windowMenuKey(row, item.win.windowId)"
                                :entries="ops.windowActionEntries"
                                :flip="menus.windowFlip"
                                width="min(230px, 100%)"
                                :ignore="[menus.windowToggle(windowMenuKey(row, item.win.windowId))]"
                                testid="terminal-window-menu"
                                @select="runWindowAction(row, item.win.windowId, $event)"
                                @close="menus.openWindow = ''"
                              />
                            </div>
                          </div>
                          <div
                            v-else-if="item.view"
                            class="window-row has-swap"
                            :class="{
                              'window-row-flush': group.kind === 'scratch',
                              'window-row-last': index === tree.treeItemsFor(row).length - 1,
                              'window-row-active': viewRowActive(row, item.view.tab.id),
                            }"
                            role="button"
                            :tabindex="nav.tabStopKey === viewKey(row, item.view.tab.id) ? 0 : -1"
                            data-testid="terminal-view-row"
                            :data-tree-key="viewKey(row, item.view.tab.id)"
                            :data-active="viewRowActive(row, item.view.tab.id)"
                            :data-view-kind="item.view.tab.kind"
                            @click="nav.clickView(row, item.view.panel, item.view.tab.id)"
                            @keydown.enter.self.prevent="nav.clickView(row, item.view.panel, item.view.tab.id)"
                            @keydown.space.self.prevent="nav.clickView(row, item.view.panel, item.view.tab.id)"
                          >
                            <SessionTabIcon
                              :kind="item.view.tab.kind"
                              :applet="appletIdOf(item.view.tab)"
                              class="text-text-4"
                            />
                            <span class="min-w-0 flex-1 truncate text-small">{{ viewRowLabel(item.view.tab) }}</span>
                            <div class="window-trailing" @click.stop>
                              <IconButton
                                :label="`Close ${viewRowLabel(item.view.tab)}`"
                                :icon="IconX"
                                size="sm"
                                class="row-action row-swap"
                                data-testid="terminal-close-view"
                                @click="closeViewRow(row, item.view.panel, item.view.tab.id)"
                              />
                            </div>
                          </div>
                        </div>
                      </TransitionGroup>
                    </div>
                    <!-- An empty scratch section still gives the keyboard a row to land on. -->
                    <div v-else-if="group.kind === 'scratch' && view.expansion.expanded(group)" class="pb-1">
                      <div
                        class="window-row window-row-flush window-row-last text-text-4"
                        role="button"
                        :tabindex="nav.tabStopKey === `s:${row.id}` ? 0 : -1"
                        data-testid="terminal-start-scratch"
                        :data-tree-key="`s:${row.id}`"
                        @click="nav.enterSession(row)"
                        @keydown.enter.self.prevent="nav.enterSession(row)"
                        @keydown.space.self.prevent="nav.enterSession(row)"
                      >
                        <span class="min-w-0 flex-1 truncate font-mono text-small">Start a terminal</span>
                      </div>
                    </div>
                  </Transition>
                </div>
              </TransitionGroup>
            </div>
          </Transition>
        </div>
        <!-- Last, so they paint over the rows: every row and panel is
             positioned too, and among positioned boxes DOM order decides. -->
        <TreeRail :rail="rails[0]" data-testid="terminal-session-rail" />
        <TreeRail :rail="rails[1]" data-testid="terminal-window-rail" />
      </div>
      <EmptyState
        v-if="view.note === 'empty'"
        variant="inline"
        class="px-3 py-2"
        message="No active sessions. Start one from the hub and it will appear here."
        data-testid="terminal-sessions-empty"
      />
      <EmptyState
        v-else-if="view.note === 'no-matches'"
        variant="inline"
        class="px-3 py-2"
        :message="view.noMatchesNote"
        data-testid="terminal-sessions-no-matches"
      />
    </div>
    <!-- The tree's keys are not announced anywhere else. The focus chord is read off the
         live keymap because it is rebindable. -->
    <div v-if="tree.attachable.length" class="tree-hints" data-testid="terminal-tree-hints">
      <span><Kbd class="text-text-3">↑↓</Kbd> switch</span>
      <span><Kbd class="text-text-3">↵</Kbd> enter</span>
      <span v-if="focusHint"
        ><Kbd class="text-text-3">{{ focusHint.keys }}</Kbd> {{ focusHint.label }}</span
      >
    </div>
    <PanelResizeHandle edge="right" name="terminal-sidebar" :start="startResize" :step="step" />
  </aside>
</template>

<style scoped>
/* Pinned under the tree: a legend that scrolls away cannot be consulted when it is needed. */
.tree-hints {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  flex-shrink: 0;
  /* The status bar's height, so the two bars' top lines meet across the handle. */
  height: 1.75rem;
  /* The fonts sit lowercase letters about 1.4px below the middle of their box. */
  padding: 0 0.75rem 0.125rem;
  border-top: 1px solid var(--color-border);
  font-family: var(--font-mono);
  font-size: var(--text-caption);
  color: var(--color-text-4);
  user-select: none;
}

/* The headings hold controls, which a button cannot contain, so every row is a
   div wearing a button's role. */
.repo-group,
.group-row,
.session-row,
.window-row {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 0.5rem;
  padding: 0 0.75rem;
  text-align: left;
  cursor: pointer;
}
.group-row,
.session-row,
.window-row {
  position: relative;
}
.repo-group,
.group-row {
  height: 2.25rem;
}
.session-row {
  height: 1.875rem;
  padding-left: 1rem;
  color: var(--color-text);
}
.window-row {
  height: 1.75rem;
  padding-left: 2.125rem;
  color: var(--color-text-2);
}
:is(.repo-group, .group-row, .session-row, .window-row):is(:hover, .menu-open) {
  background: var(--color-chip);
}
/* No focus styling of their own: the walk activates the row it lands on, so
   the rail and the accent already follow the cursor. The UA outline has to be
   removed explicitly. */
:is(.repo-group, .group-row, .session-row, .window-row):focus-visible {
  outline: none;
}
/* No fill: the rail and the accent find the attached row, and the surface keeps its hover feedback. */
.session-row-offline {
  cursor: default;
  color: var(--color-text-4);
}
.session-row-offline > span:first-child {
  text-decoration: line-through;
}
.session-row-offline:hover {
  background: transparent;
}
.session-row-attached,
.window-row-active {
  font-weight: 500;
  color: var(--color-accent);
}

.window-row-on-screen:not(.window-row-active) {
  color: var(--color-text);
}

/* One cell, two occupants: the count is what the row says at rest, the add
   button what it offers under the pointer. */
.group-trailing {
  display: grid;
  margin-left: auto;
  min-width: 1.125rem;
  height: 1.125rem;
  flex: none;
  align-self: center;
}
.group-count,
.group-add {
  grid-area: 1 / 1;
}
.group-count {
  display: flex;
  align-items: center;
  justify-content: center;
  pointer-events: none;
}
.repo-group:hover .group-count,
.group-trailing:focus-within .group-count {
  opacity: 0;
}
.repo-group:hover .group-add,
.group-add:focus-visible {
  opacity: 1;
}

/* The tree connector is drawn, not typed: a box-drawing glyph is only as tall as
   its font size, so stacked rows would show gaps. ::before is the vertical,
   stopped at the elbow on the last row; ::after is the tick into the name. */
.window-row::before {
  content: '';
  position: absolute;
  left: 1.3125rem;
  top: 0;
  bottom: 0;
  border-left: 1px solid var(--color-strong);
}
.window-row::after {
  content: '';
  position: absolute;
  left: 1.3125rem;
  top: 50%;
  width: 0.5rem;
  border-top: 1px solid var(--color-strong);
}
.window-row-last::before {
  bottom: 50%;
}
/* The scratch section lists its tabs where a repository lists its sessions, so
   they take that row's box and drop the connector. */
.window-row-flush {
  height: 1.875rem;
  padding-left: 1rem;
}
.window-row-flush::before,
.window-row-flush::after {
  display: none;
}

/* On the slot because the row's own ::before and ::after are the connector. */
.window-slot {
  position: relative;
}
.window-slot.drop-before {
  box-shadow: inset 0 2px 0 0 var(--color-accent);
}
.window-slot.drop-after {
  box-shadow: inset 0 -2px 0 0 var(--color-accent);
}

/* Fast enough to read as instant. A leaving row drops out of flow so its
   neighbors glide up through .tree-move (FLIP) instead of snapping. */
.tree-enter-active,
.tree-leave-active,
.tree-move {
  transition:
    opacity 0.15s ease,
    transform 0.15s ease;
}
.tree-enter-from,
.tree-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}
.tree-leave-active {
  position: absolute;
  left: 0;
  right: 0;
}
/* Decelerating: ease-in-out spends its first frames barely moving and reads as lag. */
.tree-expand-enter-active,
.tree-expand-leave-active {
  overflow: hidden;
  transition: height 0.18s cubic-bezier(0.2, 0, 0, 1);
}

.tree-settling
  :is(.tree-enter-active, .tree-leave-active, .tree-move, .tree-expand-enter-active, .tree-expand-leave-active) {
  transition: none;
}

/* The badge sits over the trailing cells left empty at rest, 4px in from the
   edge, and gives way to the controls hover reveals. A flagged fold chevron
   stays visible at rest, so the badge steps left of its cell. */
.session-age {
  margin-right: -3.625rem;
  position: relative;
  z-index: 1;
  transition: opacity 0.15s ease;
}
.session-row:has(.row-fold-flagged) .session-age {
  margin-right: -2.5rem;
}
.session-row-offline .session-age {
  margin-right: 0;
}
.session-row:is(:hover, .menu-open, :has(.row-trailing:focus-within)) .session-age {
  opacity: 0;
  pointer-events: none;
}

@media (prefers-reduced-motion: reduce) {
  .tree-enter-active,
  .tree-leave-active,
  .tree-move,
  .tree-expand-enter-active,
  .tree-expand-leave-active,
  .session-age {
    transition: none;
  }
}

/* Two fixed columns keep session and window names aligned. The second holds the
   status glyph, and the control that replaces it on hover shares that cell.
   A listed window has no live client to close, so it keeps its status and
   tooltip there; .has-swap says otherwise. */
.row-trailing,
.window-trailing {
  display: grid;
  grid-template-columns: 18px 18px;
  width: 2.25rem;
  height: 1.125rem;
  flex: none;
  align-self: center;
}
/* A third cell on the right holds the fold chevron. It lines up with the
   window status column below and the group chevrons above. */
.row-trailing-fold {
  grid-template-columns: 18px 18px 18px;
  width: 3.375rem;
}
.row-fold {
  grid-area: 1 / 3;
}
.fold-cell {
  display: flex;
  width: 1.125rem;
  height: 1.125rem;
  flex: none;
  align-items: center;
  justify-content: center;
}
.row-lead {
  grid-area: 1 / 1;
}
.window-status,
.row-swap {
  grid-area: 1 / 2;
}
.window-status {
  display: flex;
  width: 1.125rem;
  height: 1.125rem;
  flex: none;
  align-items: center;
  justify-content: center;
}
.window-row.has-swap .window-status {
  pointer-events: none;
}
.row-action {
  opacity: 0;
}
.row-action:hover,
.row-action[aria-haspopup][aria-expanded='true'] {
  background: var(--color-app);
  color: var(--color-text);
}
:is(.session-row, .group-row, .window-row):is(:hover, .menu-open) .row-action,
.row-action:focus-visible {
  opacity: 1;
}
.row-fold-flagged {
  opacity: 1;
  color: var(--color-severity-warning);
}
.window-row.has-swap:hover .window-status,
.window-row.has-swap .window-trailing:focus-within .window-status {
  opacity: 0;
}
</style>
