<script setup lang="ts">
// The Chats area: AgentsSidebar's tree (workspaces, each holding its own
// chats) beside a pane the terminal owns under a slim status bar naming the
// open session's workspace. Focusing a workspace is neither a filter nor a
// container — it scopes what the strips below describe and what a new chat
// defaults to, and changing it never tears down a live pane nor hides another
// workspace's chats. The one pane the shell itself draws is the zero
// state: no PTY exists yet, so it says what a chat is and offers to start one,
// which the app's New session dialog then asks for. The open chat is a panel
// layout, the Code view's: its terminal is the one window tab and Drive is a
// view beside it. What is borrowed from TerminalMode.vue is narrower — the
// aside/main split, plus (since ADR agent-workspace-sessions-are-tmux-sessions)
// the pane's xterm wiring itself: a session is a tmux session, addressed and
// framed exactly like a hive one, just not discovered through hive.
import InlineError from '@hive/ui/components/ui/InlineError.vue'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useDocumentVisibility } from '@vueuse/core'
import type { IDisposable, Terminal } from '@xterm/xterm'
import IconArrowDown from '~icons/lucide/arrow-down'
import IconCode from '~icons/lucide/code'
import IconFolderOpen from '~icons/lucide/folder-open'
import IconMessagesSquare from '~icons/lucide/messages-square'
import AgentsSidebar from './AgentsSidebar.vue'
import AgentWorkspaceEditor from './AgentWorkspaceEditor.vue'
import ChatTabAdd from './agents/ChatTabAdd.vue'
import DrivePage from './drive/DrivePage.vue'
import TasksView from './tasks/TasksView.vue'
import PanelLayoutHost from './panels/PanelLayoutHost.vue'
import AppletTabsLayer from './applets/AppletTabsLayer.vue'
import { useAppletTabHost } from './applets/useAppletTabHost'
import { useSessionTabHost } from './panels/useSessionTabHost'
import SessionPanelPicker from './terminal/SessionPanelPicker.vue'
import SessionTabIcon from './terminal/SessionTabIcon.vue'
import ModeSkeleton from './ModeSkeleton.vue'
import BaseButton from '@hive/ui/components/ui/BaseButton.vue'
import RenameDialog from '@hive/ui/components/ui/RenameDialog.vue'
import IconButton from '@hive/ui/components/ui/IconButton.vue'
import { appletIdOf, appletTab, appletTabOfId } from '../lib/appletTabs'
import { useAgentWorkspaces } from '../stores/useAgentWorkspaces'
import { useAgentSessionsAll } from '../stores/useAgentSessionsAll'
import { useDriveRoute } from '../composables/useDriveRoute'
import { useWailsEvent } from '../composables/useWailsEvent'
import { useChatPanels } from './agents/useChatPanels'
import { useSessionTabLabel } from './panels/sessionTabRows'
import { useSessionLayout } from './panels/useSessionLayout'
import {
  closePanelRule,
  closeTabByIdRule,
  focusRule,
  moveRule,
  openViewRule,
  resizeRule,
  turnRule,
} from './panels/sessionTabRefs'
import { docsScopeOf, viewOfTab, viewTab, viewsFor, withDocsScope } from './terminal/panelViews'
import { useDriveActivity } from '../stores/useDriveActivity'
import { useViewKeys } from '../stores/useViewKeys'
import { useChatPanelLayouts } from '../stores/usePanelLayouts'
import { useNewSession } from '../composables/useNewSession'
import { usePaintedActive } from '../composables/usePaintedActive'
import { usePerf } from '../composables/usePerf'
import { loadTerminalFont, openLink, useXtermPane } from '../composables/useXtermPane'
import { workspaceSpaceKey, type DriveScope } from '../lib/drive'
import { agentIconID } from '../lib/agentIcon'
import {
  closePanel,
  closeTab,
  focusPanel,
  focusTab,
  openTab,
  panelWithTab,
  panelsOf,
  placeTab,
  type PanelTab,
} from '../lib/panelLayout'
import { WINDOW_TAB_KIND, windowIdOf } from '../lib/windowTabs'
import { decodeFrame, encodeInputFrames, encodePasteFrames } from '../lib/agentWorkspacesClient'
import { setAgentsTreeHandles } from '../lib/agentsTree'
import { isEditableTarget } from '../lib/isEditableTarget'
import { AGENTS_SIDEBAR } from '../lib/modeSidebars'
import { installTerminalImages } from '../lib/terminalImages'
import { installKittyGraphics } from '../lib/kitty/kittyGraphics'
import { pasteTerminalImage } from '../lib/terminalImagesClient'
import { silenceDeviceReports } from '../lib/terminalReports'
import { watchTailPin } from '../lib/terminalTail'
import { errorText } from '../lib/appError'
import { useToasts } from '../composables/useToasts'
import { ChooseDirectory } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/systemservice'
import type { AgentSession, AgentWorkspace, WorkspaceEditRequest } from '../lib/agentWorkspacesClient'
import Spinner from '@hive/ui/components/ui/Spinner.vue'
import '@xterm/xterm/css/xterm.css'

/** Poll period for the M2 approval indicator (hc-ou4o02zx §5), while active. */
const ACTIVITY_POLL_MS = 2000

const props = defineProps<{ active?: boolean; sidebarCollapsed?: boolean }>()

const {
  checking,
  available,
  reason,
  workspaces,
  root,
  editor,
  missingMCPs,
  missingPackages,
  client,
  ready,
  openWorkspaceInEditor,
  revealWorkspace,
  reloadWorkspaces,
  openWorkspace,
  regenerateWorkspace,
  deleteWorkspace,
  createWorkspace,
  addExternalWorkspace,
  updateWorkspace,
  startSession,
  resumeSession,
  closeSession,
  renameSession,
  deleteSession,
  resetOpenWorkspace,
  workspacesLoaded,
} = useAgentWorkspaces()
const { recents, recentsLoaded, recentsError, reload: reloadRecents } = useAgentSessionsAll()

// An enabled name skills.yml does not define has two causes that produce the
// same bare warning: a manifest written before packages were the enablement
// unit enumerates skill slugs, and a typo names nothing at all. Only the
// first has a fix on screen — a package that already selects that skill — so
// the two are reported as separate lines (hay-kot/hive-desktop#307).
const missingSkillNames = computed(() => missingPackages.value.filter((entry) => entry.skill))
const unknownPackageNames = computed(() =>
  missingPackages.value.filter((entry) => !entry.skill).map((entry) => entry.name),
)

const missingSkillsNotice = computed(() => {
  const entries = missingSkillNames.value
  if (!entries.length) return ''
  const names = entries.map((entry) => entry.name).join(', ')
  const subject = entries.length === 1 ? 'is a skill, not a package' : 'are skills, not packages'
  const packages = [...new Set(entries.flatMap((entry) => entry.selectedBy))].sort()
  if (!packages.length) {
    return `${names} ${subject}, and no package selects ${entries.length === 1 ? 'it' : 'them'} — define one in skills.yml, then enable it here.`
  }
  const carrier =
    packages.length === 1 ? `the ${packages[0]} package selects` : `the ${packages.join(' and ')} packages select`
  return `${names} ${subject} — ${carrier} ${entries.length === 1 ? 'it' : 'them'}. Enable that instead in the workspace editor.`
})

// The session pane's state lives here, ahead of the route watcher below: that
// watcher's immediate call reaches into teardownPane on first run, and a
// `let`/`const` referenced before its own declaration line has executed is a
// ReferenceError even though the function that closes over it is hoisted.
const paneHost = ref<HTMLElement | null>(null)
const pane = useXtermPane(paneHost, voteSize)
const perf = usePerf('terminal')
const { term } = pane
const openSessionId = ref<string | null>(null)
const paneStatus = ref<'idle' | 'opening' | 'live'>('idle')
const paneError = ref('')
const paneWorkspaceDir = ref('')
const paneActionError = ref('')
const paneScrolledUp = ref(false)

// The tmux wire is windowed (ADR agent-workspace-sessions-are-tmux-sessions): every frame in and out of the pane's
// socket names the window it belongs to, so the pane has to know which one is
// its own for the life of one attach.
const paneWindowId = ref('')
let panePaneId = ''

const paneLaidOut = computed(() => paneStatus.value === 'opening' || term.value !== null)
const paneHolding = ref(false)

// ── Route-driven workspace selection ────────────────────────────────────────
const route = useRoute()
const router = useRouter()
const { routeChatId } = useDriveRoute()
// A route naming a chat is a resume on its way. The pane says so from the first
// frame, or re-entry would pass through the zero state and shift when the status
// bar arrives. A resume that cannot happen clears ?chat, which ends this.
const paneResuming = computed(() => paneStatus.value === 'idle' && routeChatId.value !== null && !paneError.value)
const painted = usePaintedActive(() => props.active, { preloaded: workspacesLoaded.value })
const selectedWorkspace = computed(() =>
  route.name === 'agents' && typeof route.params.workspace === 'string' ? route.params.workspace : '',
)

// ── The open chat's panels ───────────────────────────────────────────────────
const driveActivity = useDriveActivity()
const panels = useChatPanels({
  status: paneStatus,
  chatId: openSessionId,
  resuming: paneResuming,
  routeChatId,
  windowId: paneWindowId,
  focus: () => term.value?.focus(),
})
const layout = panels.layout
const openChat = computed(() => recents.value.find((row) => row.id === openSessionId.value) ?? null)
const chatAgent = computed(() => (openChat.value ? agentIconID(openChat.value.agent) : undefined))
// A chat reads its workspace's space and has no checkout of its own.
const chatViews = viewsFor({ chat: true, checkout: false, localCheckout: false, drive: true })

function viewHasKeys(focused: boolean, shown: boolean): boolean {
  return props.active && focused && shown
}

const viewKeys = useViewKeys()
const frontViewHasKeys = computed(() => {
  const panel = panelsOf(layout.value).find((candidate) => candidate.id === layout.value.focusedPanel)
  const front = panel && !panel.picking ? panel.tabs.find((tab) => tab.id === panel.activeTab) : undefined
  return !!front && !!viewOfTab(front)?.ownsKeys && viewHasKeys(true, true)
})
watch(frontViewHasKeys, (owns) => viewKeys.setOwned('chats', owns), { immediate: true })
onBeforeUnmount(() => viewKeys.setOwned('chats', false))
const paneShown = computed(() => (paneWindowId.value ? !!panels.windowPanel.value : true))
const paneRegionPanel = computed(() => panels.windowPanel.value ?? panels.statusPanel.value)

const viewTabLabel = useSessionTabLabel()

function tabLabel(tab: PanelTab): string {
  if (windowIdOf(tab)) return openChat.value?.name || 'Chat'
  return viewTabLabel(tab)
}

const chatSlug = computed(() => openChat.value?.slug ?? '')

function openAppletIn(id: string, panelId: string): void {
  panels.apply((current) => openTab(current, appletTab(id), panelId))
}

useAppletTabHost({
  active: () => props.active && !!panels.key.value,
  apply: (rule) => panels.apply(rule),
  sessionSlug: () => chatSlug.value,
})

useSessionTabHost({
  active: () => props.active && !!panels.key.value,
  apply: (rule) => panels.apply(rule),
  sessionName: () => openChat.value?.name || 'Chat',
  views: () => chatViews,
})

function tabAttention(tab: PanelTab): boolean {
  return tab.kind === 'docs' && driveActivity.isUnseen(openSessionId.value)
}

// Stopping the chat is the one thing closing its window tab can mean.
function closePanelTab(panelId: string, tabId: string): void {
  const tab = panelsOf(layout.value)
    .find((panel) => panel.id === panelId)
    ?.tabs.find((candidate) => candidate.id === tabId)
  if (!tab) return
  if (windowIdOf(tab)) {
    if (openSessionId.value !== null) void closeRow({ id: openSessionId.value })
    return
  }
  panels.apply((current) => closeTab(current, panelId, tabId))
}

const driveTarget = computed(() =>
  paneStatus.value === 'live' && openSessionId.value !== null
    ? { space: workspaceSpaceKey(paneWorkspaceDir.value), session: openSessionId.value }
    : null,
)

// The tab's own scope wins once the user has moved; until then it follows the chat's workspace.
const driveScope = computed<DriveScope | null>(() => {
  const own = docsScopeOf(layout.value)
  if (own) return own
  if (!panels.key.value || !paneWorkspaceDir.value) return null
  return { space: workspaceSpaceKey(paneWorkspaceDir.value), session: panels.key.value, path: null }
})

function scopeAt(path: string | null): DriveScope | null {
  const base = docsScopeOf(layout.value) ?? (driveTarget.value ? { ...driveTarget.value, path: null } : null)
  return base && path ? { ...base, path } : base
}

useSessionLayout('agents', driveTarget, () => props.active, {
  ready: () => paneStatus.value === 'live' && openSessionId.value === routeChatId.value,
  reveal: (path) => panels.apply((current) => withDocsScope(openTab(current, viewTab('docs')), scopeAt(path))),
  open: (view, path, placement, anchor) => {
    if (!chatViews.includes(view)) return
    panels.apply((current) =>
      withDocsScope(openViewRule(current, viewTab('docs'), placement, anchor, paneWindowId.value), scopeAt(path)),
    )
  },
  openApplet: (tab, placement, anchor) =>
    panels.apply((current) => openViewRule(current, appletTabOfId(tab), placement, anchor, paneWindowId.value)),
  closeApplet: (tab) => panels.apply((current) => closeTabByIdRule(current, tab)),
  close: (view) =>
    panels.apply((current) => {
      const tab = viewTab(view)
      const panel = panelWithTab(current, tab.id)
      return panel ? closeTab(current, panel.id, tab.id) : current
    }),
  move: (tab, placement, anchor) =>
    panels.apply((current) => moveRule(current, tab, placement, anchor, paneWindowId.value)),
  focus: (tab) => panels.apply((current) => focusRule(current, tab, paneWindowId.value)),
  closePanel: (tab) => panels.apply((current) => closePanelRule(current, tab, paneWindowId.value)),
  resize: (tab, share) => panels.apply((current) => resizeRule(current, tab, share, paneWindowId.value)),
  turn: (tab) => panels.apply((current) => turnRule(current, tab, paneWindowId.value)),
})

const chatLayouts = useChatPanelLayouts()
watch([() => props.active, panels.key], ([active, key]) => chatLayouts.markOnScreen(active ? key : ''), {
  immediate: true,
})
onBeforeUnmount(() => chatLayouts.markOnScreen(''))

// A chat that ended outside this pane, or was pruned, says nothing to the
// layout watcher, so the listing is what lets its layout go. The open chat is
// kept while the listing that follows its launch is still on its way.
watch(
  [recents, recentsLoaded, recentsError],
  ([rows, loaded, error]) => {
    if (!loaded || error) return
    chatLayouts.retain((key) => key === panels.key.value || rows.some((row) => row.id === key))
  },
  { immediate: true },
)

function setupDrive(): void {
  const workspace = workspaces.value.find((candidate) => candidate.dir === paneWorkspaceDir.value)
  if (workspace) openEditWorkspace(workspace)
}

// A write is seen while the Drive tab is on screen, and unseen while another tab covers it.
const docsReader = computed(() => {
  const shown = panelsOf(layout.value).some((panel) => !panel.picking && panel.activeTab === 'docs')
  return shown && props.active ? (openSessionId.value ?? undefined) : undefined
})
watch(
  docsReader,
  (session, before) => {
    if (before !== undefined) driveActivity.unregisterVisible(before)
    if (session !== undefined) driveActivity.registerVisible(session)
  },
  { immediate: true },
)

function selectWorkspace(dir: string): Promise<unknown> {
  if (dir === selectedWorkspace.value) return Promise.resolve()
  // The query rides along: the focused workspace and the open chat (?chat) are
  // independent axes, and moving one must not drop the other.
  if (!dir) return router.push({ name: 'agents', query: route.query })
  return router.push({ name: 'agents', params: { workspace: dir }, query: route.query })
}

watch(
  painted,
  (shown) => {
    if (shown) void loadWorkspaces()
  },
  { immediate: true },
)

async function loadWorkspaces(): Promise<void> {
  await ready()
  if (available.value) void reloadWorkspaces()
}

// Focus is what regenerates a workspace's artifacts and swaps its missing-MCP
// state in. A live pane keeps running across a change — the open session need
// not belong to the focused workspace. The sidebar only ever moves the focus,
// so the empty case here comes from the route or from deleting the workspace
// that held it.
watch(
  selectedWorkspace,
  async (dir, previous) => {
    if (dir === previous) return
    resetOpenWorkspace()
    if (!dir) return
    await openWorkspace(dir)
  },
  { immediate: true },
)

// ── Activity indicators (hc-ou4o02zx) ────────────────────────────────────────
// Polled while the area is active, across every workspace — the sidebar shows
// every session at once, the way the Code view's status poll covers its whole
// tree. Off-screen, nothing polls: capture-pane is real tmux work per live
// session.
const sessionActivity = ref<Record<string, string>>({})
let activityTimer: ReturnType<typeof setTimeout> | undefined
let activityGeneration = 0

async function pollActivity(generation: number): Promise<void> {
  if (client.value) {
    try {
      const items = await client.value.activity('')
      if (generation !== activityGeneration) return
      sessionActivity.value = Object.fromEntries(items.map((item) => [item.id, item.status]))
    } catch {
      // A transient tmux probe failure must not erase the last dots shown.
    }
  }
  if (generation !== activityGeneration) return
  activityTimer = setTimeout(() => {
    void pollActivity(generation)
  }, ACTIVITY_POLL_MS)
}

function haltActivityPolling(): void {
  ++activityGeneration
  clearTimeout(activityTimer)
  activityTimer = undefined
}

function stopActivityPolling(): void {
  haltActivityPolling()
  sessionActivity.value = {}
}

// The titlebar or palette that brings Chats back keeps the keyboard, and a chat
// has no attach probe to take it back the way Code does. A field in Chats keeps
// it. The paint check repeats this: a clicked control can take the keyboard
// after the mode shows.
const modeRoot = ref<HTMLElement | null>(null)
function handKeyboardToChat(): void {
  if (!props.active || paneStatus.value !== 'live') return
  const focused = document.activeElement
  if (focused && modeRoot.value?.contains(focused) && (isEditableTarget(focused) || focused.closest('.xterm'))) return
  term.value?.focus()
}
watch(() => props.active, handKeyboardToChat, { flush: 'post' })
watch(painted, (shown) => {
  if (shown) handKeyboardToChat()
})

// A hidden window is off-screen too: the poll parks, and the dots it last drew
// stay up for the moment the window shows again.
const visibility = useDocumentVisibility()

watch(
  [painted, visibility],
  ([shown, state]) => {
    if (!shown) {
      stopActivityPolling()
      return
    }
    haltActivityPolling()
    if (state === 'visible') {
      const generation = ++activityGeneration
      void pollActivity(generation)
    }
  },
  { immediate: true },
)

// ── New chat ─────────────────────────────────────────────────────────────────
// The sidebar's + and the idle pane's button both open the app's New session
// dialog on its Chats target, prefilled with the focused workspace. Launching
// a chat stays the pane's: the dialog closes on submit and the opening
// overlay — then the zero state, if it fails — is what reports it.
const startingSession = ref(false)
const { openBlank: openNewSession, prefetch: prefetchNewSession } = useNewSession()
onMounted(prefetchNewSession)

const defaultWorkspaceDir = computed(
  () => selectedWorkspace.value || recents.value[0]?.workspace || workspaces.value[0]?.dir || '',
)

const DEFAULT_CHAT_NAME = 'New Chat'

function handleNewSessionRequest(): void {
  void openNewSession('', 'workspace', {
    workspace: defaultWorkspaceDir.value,
    launch: ({ workspace, name, prompt }) => startNewSession(workspace, name, prompt),
  })
}

// The sidebar's per-workspace +. It names the workspace, which is the only
// thing the dialog asks that has no sensible default, so there is nothing left
// to ask: the chat takes the default name and launches straight into the pane.
// Renaming it is one entry away on its own row menu.
function handleStartSessionIn(workspace: string): void {
  void startNewSession(workspace, DEFAULT_CHAT_NAME)
}

// Focus follows a new session, which also unfolds the workspace its row lands
// in (AgentsSidebar watches the prop).
async function startNewSession(workspace: string, name: string, prompt = ''): Promise<string | null> {
  if (startingSession.value) return null
  startingSession.value = true
  try {
    await selectWorkspace(workspace)
    const id = await launchIntoPane(workspace, (size) => startSession({ workspace, name, prompt, ...size }))
    void reloadRecents()
    return id
  } finally {
    startingSession.value = false
  }
}

async function resumeRow(session: AgentSession): Promise<void> {
  await launchIntoPane(session.workspace, (size) => resumeSession({ id: session.id, ...size }))
}

// ── The open chat rides the route (?chat, ADR the-open-chat-rides-the-route) ──────────────────────────
// A reload keeps the hash and the toggle's remembered path keeps the query,
// so the route names the pane's session the way /terminal names its surface,
// and coming back to the area reattaches it. Only a chat whose tmux session
// the listing reports live is auto-resumed: ResumeSession *relaunches* a dead
// one, and a relaunch must stay a deliberate click on the row, never a side
// effect of a reload. The beat between listing and resuming is an accepted
// race.
function syncChatQuery(id: string | null): void {
  if (route.name !== 'agents') return
  const next = id === null ? undefined : String(id)
  if ((typeof route.query.chat === 'string' ? route.query.chat : undefined) === next) return
  // A closed chat takes its document along: ?doc names a view of the open
  // chat, so it must not linger and reopen against whatever comes next.
  const doc = next === undefined ? undefined : route.query.doc
  void router.replace({ name: 'agents', params: route.params, query: { ...route.query, chat: next, doc } })
}

watch([paneStatus, openSessionId], ([status, id]) => {
  if (status === 'live' && id !== null) syncChatQuery(id)
  else if (status === 'idle') syncChatQuery(null)
})

// A route naming a chat other than the open one is a request to switch. A
// reload with a stale ?chat is the same shape, and so is a return to a chat that
// ended while another mode was showing, which off the route could not clear ?chat.
// Only an in-flight launch is left alone, so two attaches never race for the pane.
function paneHoldsChat(id: string): boolean {
  return openSessionId.value === id && paneStatus.value !== 'idle'
}

watch(
  [routeChatId, () => props.active],
  ([id, active]) => {
    if (id === null || !active) return
    if (paneHoldsChat(id) || paneStatus.value === 'opening') return
    if (paneStatus.value === 'idle') {
      paneWorkspaceDir.value = recents.value.find((row) => row.id === id)?.workspace ?? selectedWorkspace.value
    }
    void resumeChatFromRoute(id)
  },
  { immediate: true },
)

async function resumeChatFromRoute(id: string): Promise<void> {
  await ready()
  if (!available.value) return
  await reloadRecents()
  if (routeChatId.value !== id || paneHoldsChat(id) || paneStatus.value === 'opening') return
  const session = recents.value.find((row) => row.id === id || row.legacyId === id)
  if (!session?.terminalId) {
    // The route named a chat that cannot be attached, so the query goes back
    // to naming whatever the pane actually holds. Clearing it outright would
    // take a live chat's ?doc down with it.
    syncChatQuery(paneStatus.value === 'live' ? openSessionId.value : null)
    return
  }
  await resumeRow(session)
}

// ── Sidebar event wiring (AgentsSidebar.vue) ─────────────────────────────────
// The tree spans every workspace, so resuming from it can reach a chat outside
// whatever is currently focused; every mutation reloads the cross-workspace
// list afterward so its rows and dots stay live. Chats keep stable creation
// order inside their workspace — a resume touches last_opened_at without
// moving anything.
async function handleSidebarSelectSession(session: AgentSession): Promise<void> {
  // openSessionId alone would strand a failed attach (id set, pane idle) with no retry click.
  // Focus follows the picked chat, as it does a new one: the banners above the
  // pane and the new-chat default read the focused workspace.
  // Awaited: the attach rewrites ?chat over the params of the route it sees.
  await selectWorkspace(session.workspace)
  if (paneStatus.value === 'live' && openSessionId.value === session.id) return
  await resumeRow(session)
  void reloadRecents()
}

// A tab row writes to its chat's own layout, so it works on a chat that is not
// in the pane yet: the resume then opens on that tab.
async function handleSidebarSelectTab(session: AgentSession, tabId: string): Promise<void> {
  chatLayouts.apply(session.id, (current) => focusTab(current, tabId))
  await handleSidebarSelectSession(session)
}

function handleSidebarCloseTab(session: AgentSession, panelId: string, tabId: string): void {
  chatLayouts.apply(session.id, (current) => closeTab(current, panelId, tabId))
}

// A schedule that fires starts a chat nobody clicked for, so the tree only
// learns about it from this wake-up: every other reload here hangs off a user
// action. The workspace list is re-read with it because each workspace carries
// its schedules, and the header tooltip's next run has just moved.
useWailsEvent('schedules:updated', () => {
  void reloadRecents()
  void reloadWorkspaces()
})

// ── Workspace editor (DrawerSheet, like every other editor) ──────────────────
// Create, edit, and delete: the editor is the workspace's whole management
// surface, so the sidebar rows carry no menu of their own.
const workspaceEditorOpen = ref(false)
const editingWorkspace = ref<AgentWorkspace | null>(null)
const workspaceEditorBusy = ref(false)
const workspaceEditorError = ref('')

function openCreateWorkspace(): void {
  editingWorkspace.value = null
  workspaceEditorError.value = ''
  workspaceEditorOpen.value = true
}

function openEditWorkspace(workspace: AgentWorkspace): void {
  editingWorkspace.value = workspace
  workspaceEditorError.value = ''
  workspaceEditorOpen.value = true
}

async function saveWorkspace(request: WorkspaceEditRequest): Promise<void> {
  workspaceEditorBusy.value = true
  workspaceEditorError.value = ''
  try {
    if (editingWorkspace.value) {
      await updateWorkspace(request)
      // Saving re-syncs the workspace's generated files immediately — a
      // changed mcps list only reaches .mcp.json through a regenerate, and
      // neither the focus watcher (already selected) nor anything else
      // (not selected) would fire one. The selected path also refreshes the
      // missing-MCP banner; the unselected one must not touch it.
      if (request.dir === selectedWorkspace.value) void openWorkspace(request.dir)
      else void regenerateWorkspace(request.dir)
    } else {
      await createWorkspace(request)
      void selectWorkspace(request.dir)
    }
    workspaceEditorOpen.value = false
  } catch (failure) {
    workspaceEditorError.value = failure instanceof Error ? failure.message : 'The workspace could not be saved.'
  } finally {
    workspaceEditorBusy.value = false
  }
}

// An existing workspace is adopted, not created, so there is no form to fill:
// the directory's own agent-workspace.yaml says everything the row needs.
const { showToast } = useToasts()
async function addExistingWorkspace(): Promise<void> {
  try {
    const chosen = await ChooseDirectory('Choose a directory that holds an agent-workspace.yaml')
    if (!chosen) return
    const view = await addExternalWorkspace(chosen)
    void selectWorkspace(view.dir)
  } catch (failure) {
    showToast('The workspace could not be added', {
      severity: 'error',
      body: errorText(failure, 'The directory could not be added.'),
    })
  }
}

// The delete arrives from the editor's own confirm strip, so a failure
// reports back into that strip (the editor stays open) rather than vanishing
// with a closed sheet.
async function deleteWorkspaceFromEditor(dir: string): Promise<void> {
  workspaceEditorBusy.value = true
  workspaceEditorError.value = ''
  try {
    await deleteWorkspace(dir)
    workspaceEditorOpen.value = false
    if (dir === selectedWorkspace.value) void selectWorkspace('')
    void reloadRecents()
  } catch (failure) {
    workspaceEditorError.value = failure instanceof Error ? failure.message : 'The workspace could not be deleted.'
  } finally {
    workspaceEditorBusy.value = false
  }
}

// ── Chat rename ───────────────────────────────────────
const renamingSession = ref<AgentSession | null>(null)
const renameBusy = ref(false)
const renameError = ref('')

function openRenameSession(session: AgentSession): void {
  renameError.value = ''
  renamingSession.value = session
}

async function renameSessionTo(id: string, name: string): Promise<void> {
  await renameSession(id, name)
  void reloadRecents()
}

async function saveSessionRename(name: string): Promise<void> {
  if (!renamingSession.value || renameBusy.value) return
  renameBusy.value = true
  renameError.value = ''
  try {
    await renameSessionTo(renamingSession.value.id, name)
    renamingSession.value = null
  } catch (failure) {
    renameError.value = failure instanceof Error ? failure.message : 'The chat could not be renamed.'
  } finally {
    renameBusy.value = false
  }
}

// The sidebar's inline editor, not the dialog: by the time an edit commits,
// the row being renamed is the open chat, so a failure surfaces on the pane
// status bar rather than on the rename dialog, which is not open.
async function commitSessionRename(session: AgentSession, name: string): Promise<void> {
  paneActionError.value = ''
  try {
    await renameSessionTo(session.id, name)
  } catch (failure) {
    paneActionError.value = failure instanceof Error ? failure.message : 'The chat could not be renamed.'
  }
}

async function closeRow(session: Pick<AgentSession, 'id'>): Promise<void> {
  if (openSessionId.value === session.id) {
    teardownPane()
    paneStatus.value = 'idle'
    openSessionId.value = null
  }
  panels.forget(session.id)
  await closeSession(session.id)
  void reloadRecents()
}

async function removeRow(session: AgentSession): Promise<void> {
  if (openSessionId.value === session.id) {
    teardownPane()
    paneStatus.value = 'idle'
    openSessionId.value = null
  }
  panels.forget(session.id)
  await deleteSession(session.id)
  void reloadRecents()
}

// ── Pane status bar ──────────────────────────────────────────────────────────
// Names the workspace the pane's session belongs to — which the focused one
// need not match — and opens its directory outside the app, reusing the
// workspace editor's control-plane calls.
async function openPaneWorkspaceInEditor(): Promise<void> {
  paneActionError.value = ''
  try {
    await openWorkspaceInEditor(paneWorkspaceDir.value)
  } catch (failure) {
    paneActionError.value = failure instanceof Error ? failure.message : 'The editor could not be opened.'
  }
}

async function revealPaneWorkspace(): Promise<void> {
  paneActionError.value = ''
  try {
    await revealWorkspace(paneWorkspaceDir.value)
  } catch (failure) {
    paneActionError.value = failure instanceof Error ? failure.message : 'The directory could not be opened.'
  }
}

// ── The session pane ─────────────────────────────────────────────────────────
// The xterm pane is PopupTerminal.vue's (useXtermPane), over the same wire
// protocol (cmd/desktop/internal/adapter/httpapi/pty_stream.go); only the
// launch call and the control-plane base differ.

async function launchIntoPane(
  workspace: string,
  action: (size: { cols?: number; rows?: number }) => Promise<AgentSession>,
): Promise<string | null> {
  if (!client.value || paneStatus.value === 'opening') return null
  const endOpen = perf.start('chat:open')
  retirePane()
  openSessionId.value = null
  paneWorkspaceDir.value = workspace
  paneActionError.value = ''
  // The status bar mounts with the 'opening' flip, ahead of the nextTick that
  // precedes measurePane — so the grid is measured with the bar's height
  // already taken and the attach needs no corrective resize vote.
  paneStatus.value = 'opening'
  paneError.value = ''
  try {
    await loadTerminalFont()
    await nextTick()
    const created = pane.build()
    if (!created) {
      paneError.value = 'The session pane could not be rendered.'
      paneStatus.value = 'idle'
      return null
    }
    const size = pane.measure()
    const result = await action(size ?? {})
    openSessionId.value = result.id
    if (!result.terminalId || !result.windowId) {
      // The session died before it could be attached to. Nothing is left to
      // render, and the launch's own notice is the only account of why: the
      // listing this row is redrawn from reports no notice at all, so
      // dropping it here is what made an unlaunchable agent look like a click
      // that did nothing. teardownPane clears paneError, so it is set after.
      teardownPane()
      paneStatus.value = 'idle'
      paneError.value = result.notice || 'The session exited before it could be opened.'
      return result.id
    }
    // The grid opens at the size tmux granted at attach — not the size this
    // launch voted, which tmux's window-size option may have overruled — and
    // from here window 'layout-changed' frames are what change it (the Code view's
    // rule: the pane renders tmux's grid, never its own fit). Opening at any
    // other size tears the TUI's cursor-addressed redraws.
    if (result.cols && result.rows) created.resize(result.cols, result.rows)
    else if (size) created.resize(size.cols, size.rows)
    // The launch already voted this measurement; seeding the dedup keeps the
    // observer's first fire from re-casting it.
    lastVote = size
    attachStream(created, result.terminalId, result.windowId, result.paneId)
    paneStatus.value = 'live'
    endOpen()
    // A launch that lands while the user is typing elsewhere must not steal
    // that focus -- the sidebar's inline rename can be one keystroke into a
    // field opened by the same double click that started this launch.
    if (!isEditableTarget(document.activeElement)) created.focus()
    return result.id
  } catch (failure) {
    teardownPane()
    paneStatus.value = 'idle'
    paneError.value = failure instanceof Error ? failure.message : 'The session could not be opened.'
    return null
  }
}

// The pane renders tmux's grid, never its own fit — the Code view's rule
// (useTerminalWindows.ts): a host resize is a size *vote* posted to
// sessions/resize, and the window 'layout-changed' frame tmux answers with is what
// actually resizes xterm. The fit addon is kept only for proposeDimensions.
function attachStream(created: Terminal, terminalId: string, windowId: string, paneId: string): void {
  if (!client.value || !paneHost.value) return

  paneWindowId.value = windowId
  panePaneId = paneId
  let firstDraw: IDisposable | undefined
  pane.track(silenceDeviceReports(created))
  const graphics = installKittyGraphics(created)
  pane.track(graphics)
  // A retired terminal is still listening, and send targets the current pane.
  pane.track(
    created.onData((data) => {
      if (term.value === created) send(data)
    }),
  )
  pane.track({
    dispose: installTerminalImages(paneHost.value, {
      pasteText: sendPaste,
      capture: () => {
        const capturedSocket = pane.socket()
        const capturedPane = panePaneId
        return {
          current: () =>
            pane.socket() === capturedSocket &&
            capturedSocket?.readyState === WebSocket.OPEN &&
            panePaneId === capturedPane &&
            props.active !== false,
          paste: (text, signal) => pasteTerminalImage(terminalId, capturedPane, text, signal),
          focus: () => created.focus(),
        }
      },
    }),
  })
  pane.track(
    watchTailPin(created, (scrolledUp) => {
      paneScrolledUp.value = scrolledUp
    }),
  )

  const opened = client.value.openStream(terminalId)
  opened.onmessage = (event: MessageEvent<ArrayBuffer>) => {
    const frame = decodeFrame(event.data)
    if (!frame) return
    if (frame.type === 'window') {
      // Every window-event kind carries tmux's own size, and the payload doc
      // is explicit about why: the renderer must draw at that size or
      // cursor-addressed output lands wrong. Applying it from any kind also
      // covers a 'layout-changed' that fired before this socket subscribed.
      if (
        frame.kind !== 'closed' &&
        frame.state.windowId === paneWindowId.value &&
        frame.state.width &&
        frame.state.height
      ) {
        created.resize(frame.state.width, frame.state.height)
      }
      // Full window events supply the input target when attach returned no
      // pane ID.
      if (frame.kind !== 'closed' && frame.state.windowId === paneWindowId.value && frame.state.activePane) {
        panePaneId = frame.state.activePane
      }
      return
    }
    // Degraded names no window: the client lost output for all of them, and
    // the repaint that follows replaces the stream the images were placed from.
    if (frame.type === 'lifecycle' && frame.kind === 'degraded') {
      graphics.filter.reset()
      graphics.clear()
      return
    }
    if (frame.windowId !== paneWindowId.value) return
    if (frame.type === 'output') {
      created.write(graphics.filter.rewrite(frame.data))
      if (pane.holding() && !firstDraw) {
        // Its own draw is what clears the outgoing one: both land in one frame.
        firstDraw = created.onRender(() => {
          firstDraw?.dispose()
          releaseRetiredPane()
        })
        pane.track(firstDraw)
      }
    } else if (frame.kind === 'exited' || frame.kind === 'error') exited()
  }
  opened.onerror = () => fail('The session connection dropped.')
  opened.onclose = () => {
    if (paneStatus.value === 'live') fail('The session connection closed.')
  }
  pane.attach(opened)
}

function send(data: string): void {
  if (!panePaneId) return
  pane.send(encodeInputFrames(panePaneId, data))
}

function sendPaste(text: string): void {
  if (!panePaneId) return
  pane.send(encodePasteFrames(panePaneId, text))
}

let lastVote: { cols: number; rows: number } | null = null

function voteSize(): void {
  if (paneStatus.value !== 'live' || openSessionId.value === null) return
  const proposed = pane.measure()
  if (!proposed) return
  if (lastVote && proposed.cols === lastVote.cols && proposed.rows === lastVote.rows) return
  lastVote = proposed
  void client.value?.resizeSession(openSessionId.value, proposed.cols, proposed.rows).catch(() => {
    // A vote against a just-closed session is not an error worth surfacing.
  })
}

// The agent exited, so the pane clears to the zero state; the session list is
// refreshed so its row drops the stale terminalId.
function exited(): void {
  teardownPane()
  paneStatus.value = 'idle'
  void reloadRecents()
}

// Any other end of the stream clears the pane the same way — a dead screen is
// not worth keeping — but says why in the zero state.
function fail(why: string): void {
  teardownPane()
  paneStatus.value = 'idle'
  paneError.value = why
  void reloadRecents()
}

// The outgoing chat stays on screen until the incoming one has drawn. The cap is
// for a chat with an empty screen, which sends no first paint at all.
const RETIRED_HOLD_MS = 300
let retiredHoldTimer: ReturnType<typeof setTimeout> | undefined

function retirePane(): void {
  pane.retire()
  paneHolding.value = pane.holding()
  clearTimeout(retiredHoldTimer)
  retiredHoldTimer = setTimeout(releaseRetiredPane, RETIRED_HOLD_MS)
  resetPaneState()
}

function releaseRetiredPane(): void {
  clearTimeout(retiredHoldTimer)
  pane.releaseRetired()
  paneHolding.value = false
}

function teardownPane(): void {
  pane.teardown()
  clearTimeout(retiredHoldTimer)
  paneHolding.value = false
  resetPaneState()
}

function resetPaneState(): void {
  paneWindowId.value = ''
  lastVote = null
  paneError.value = ''
  paneScrolledUp.value = false
}

function scrollPaneToBottom(): void {
  term.value?.scrollToBottom()
  term.value?.focus()
}

// ── Focus handles for the global keymap (agents.focus-sidebar/-pane) ─────────
const sidebarEl = ref<InstanceType<typeof AgentsSidebar> | null>(null)

onMounted(() => {
  setAgentsTreeHandles({
    focusList: () => sidebarEl.value?.focus(),
    focusFilter: () => sidebarEl.value?.focusFilter(),
    focusPane: () => term.value?.focus(),
  })
})
onBeforeUnmount(() => {
  if (docsReader.value !== undefined) driveActivity.unregisterVisible(docsReader.value)
  clearTimeout(retiredHoldTimer)
  setAgentsTreeHandles(null)
  teardownPane()
  stopActivityPolling()
})
</script>

<template>
  <div ref="modeRoot" class="flex min-h-0 min-w-0 flex-1 flex-col bg-app" data-testid="agents-mode">
    <ModeSkeleton v-if="checking" :sidebar="AGENTS_SIDEBAR" />

    <div
      v-else-if="!available"
      class="flex flex-1 flex-col items-center justify-center gap-3 px-10 text-center"
      data-testid="agents-unavailable"
    >
      <IconMessagesSquare class="size-6 text-text-4" />
      <div class="text-body font-semibold">Chats area unavailable</div>
      <p class="max-w-105 text-xs leading-relaxed text-text-3" data-testid="agents-unavailable-reason">
        {{ reason || 'The Chats area is not available in this build.' }}
      </p>
      <button
        type="button"
        class="mt-1 cursor-pointer rounded border border-strong px-3 py-1.5 text-xs text-text-2 hover:text-text"
        data-testid="agents-retry"
        @click="loadWorkspaces"
      >
        Try again
      </button>
    </div>

    <div v-else class="flex min-h-0 min-w-0 flex-1">
      <AgentsSidebar
        v-if="!sidebarCollapsed"
        ref="sidebarEl"
        :painted-active="painted"
        :selected-workspace="selectedWorkspace"
        :open-session-id="openSessionId"
        :starting-session="startingSession"
        :session-activity="sessionActivity"
        @select-session="handleSidebarSelectSession"
        @select-tab="handleSidebarSelectTab"
        @close-tab="handleSidebarCloseTab"
        @request-new-session="handleNewSessionRequest"
        @start-session="handleStartSessionIn"
        @select-workspace="selectWorkspace"
        @create-workspace="openCreateWorkspace"
        @add-external-workspace="addExistingWorkspace"
        @edit-workspace="openEditWorkspace"
        @close-session="closeRow"
        @rename-session="openRenameSession"
        @commit-rename="commitSessionRename"
        @delete-session="removeRow"
      />

      <!-- The pane's chrome is the missing-capability warnings, as strips over
           the panels. The open chat's workspace actions sit in the lead
           panel's tab row. -->
      <div class="flex min-h-0 min-w-0 flex-1 flex-col">
        <div
          v-if="selectedWorkspace && missingMCPs.length"
          class="shrink-0 border-b border-border bg-severity-warning-tint px-3 py-1.5 text-caption text-severity-warning"
          data-testid="agents-missing-mcps"
        >
          Missing MCP servers: {{ missingMCPs.join(', ') }}
        </div>

        <div
          v-if="selectedWorkspace && missingSkillsNotice"
          class="shrink-0 border-b border-border bg-severity-warning-tint px-3 py-1.5 text-caption text-severity-warning"
          data-testid="agents-missing-skills"
        >
          {{ missingSkillsNotice }}
        </div>

        <div
          v-if="selectedWorkspace && unknownPackageNames.length"
          class="shrink-0 border-b border-border bg-severity-warning-tint px-3 py-1.5 text-caption text-severity-warning"
          data-testid="agents-missing-packages"
        >
          Missing skill packages: {{ unknownPackageNames.join(', ') }}
        </div>

        <div class="relative flex min-h-0 min-w-0 flex-1 flex-col bg-app">
          <PanelLayoutHost
            :layout="layout"
            :apply="panels.apply"
            :move-tab="panels.moveTabTo"
            :tab-label="tabLabel"
            :tab-attention="tabAttention"
            :has-content="(tab) => !!viewOfTab(tab)"
            :content-key="panels.key.value"
            :hidden="paneStatus === 'idle' && !paneResuming"
            @close-tab="closePanelTab"
          >
            <template #icon="{ tab }">
              <SessionTabIcon
                :kind="tab.kind"
                :agent="tab.kind === WINDOW_TAB_KIND ? chatAgent : undefined"
                :applet="appletIdOf(tab)"
              />
            </template>
            <template #actions="{ lead }">
              <div
                v-if="lead && (paneStatus !== 'idle' || paneResuming)"
                class="flex min-w-0 items-center gap-px"
                data-testid="agents-pane-statusbar"
              >
                <span
                  v-if="paneActionError"
                  class="max-w-40 truncate px-1.5 text-caption text-severity-error"
                  data-testid="agents-pane-statusbar-error"
                  >{{ paneActionError }}</span
                >
                <IconButton
                  v-if="editor.command"
                  :label="`Open in ${editor.title}`"
                  :icon="IconCode"
                  data-testid="agents-pane-statusbar-open-editor"
                  @click="openPaneWorkspaceInEditor"
                />
                <IconButton
                  label="Show in Finder"
                  :icon="IconFolderOpen"
                  data-testid="agents-pane-statusbar-reveal"
                  @click="revealPaneWorkspace"
                />
                <span class="mx-1 h-3.5 w-px bg-strong" aria-hidden="true" />
              </div>
            </template>
            <template #add="{ panel }">
              <ChatTabAdd
                :panel="panel.id"
                :views="chatViews"
                @view="(kind) => panels.apply((current) => openTab(current, viewTab(kind), panel.id))"
                @applet="openAppletIn($event, panel.id)"
              />
            </template>
            <template #picker="{ panel }">
              <SessionPanelPicker
                :windows="[]"
                :agents="[]"
                :views="chatViews"
                :can-add-terminal="false"
                @view="(kind) => panels.apply((current) => placeTab(current, viewTab(kind), panel.id))"
                @applet="(id) => panels.apply((current) => placeTab(current, appletTab(id), panel.id))"
                @cancel="panels.apply((current) => closePanel(current, panel.id))"
              />
            </template>
            <template #tab="{ tab, shown, focused }">
              <DrivePage
                v-if="tab.kind === 'docs' && driveScope"
                embedded
                :scope="driveScope"
                @update:scope="(scope) => panels.apply((current) => withDocsScope(current, scope))"
                @setup="setupDrive"
                @open-url="openLink"
              />
              <TasksView v-else-if="tab.kind === 'tasks'" embedded :keys-active="viewHasKeys(focused, shown)" />
            </template>
            <template #floating="{ region }">
              <!-- Live only: the layout key changes twice while a saved chat resumes, which
                   would load each page, and run what it starts, twice over. -->
              <AppletTabsLayer
                v-if="paneStatus === 'live'"
                :layout="layout"
                :region="region"
                :session-slug="chatSlug"
                :content-key="panels.key.value"
                :active="active"
                :keys-active="active"
                @focus-panel="(panelId) => panels.apply((current) => focusPanel(current, panelId))"
                @close-tab="closePanelTab"
              />
              <!-- TerminalTab.vue's shape, for the same reasons: xterm opens in the
                   unpadded inner host so the fit measurement reads the content box
                   — measuring the padded wrapper over-proposes the grid by a row
                   under border-box — and overflow-auto scrolls a grid tmux sized
                   larger than this box instead of painting over the UI below. The
                   element is placed by position, never moved, so a tab switch
                   keeps xterm's screen. -->
              <div
                v-show="paneLaidOut && paneShown"
                class="absolute overflow-auto px-2 py-1.5"
                :style="region(paneRegionPanel)"
                data-terminal-input-scope
                data-scale-surface="terminal"
                data-testid="agents-session-pane"
                @mousedown="term?.focus()"
                @pointerdown.capture="
                  panels.windowPanel.value && panels.apply((current) => focusPanel(current, panels.windowPanel.value!))
                "
              >
                <div ref="paneHost" class="relative size-full" />
              </div>

              <div v-show="paneShown" class="pointer-events-none absolute" :style="region(paneRegionPanel)">
                <!-- The Code view's pill, placed and worded identically: new output
                     keeps landing below the fold while the viewport is scrolled up,
                     and this is the way back to the live tail. -->
                <Transition name="tail-pill">
                  <button
                    v-if="paneScrolledUp && paneStatus === 'live'"
                    type="button"
                    class="pointer-events-auto absolute bottom-3 right-5 z-10 flex cursor-pointer items-center gap-1.5 rounded-full border border-strong bg-raised/95 px-3 py-1.5 text-caption text-text-2 shadow-lg hover:text-text"
                    data-testid="agents-scroll-to-bottom"
                    @click="scrollPaneToBottom"
                  >
                    <IconArrowDown class="size-3" />Scroll to bottom
                  </button>
                </Transition>
              </div>

              <!-- Covers the whole launch, not just the beat before xterm exists:
                   most of a start is spent waiting on tmux after the grid is
                   built, and a bare dark pane there reads as nothing happening. -->
              <div
                v-if="(paneStatus === 'opening' && !paneHolding) || paneResuming"
                class="absolute z-10 flex items-center justify-center bg-app"
                :style="region(panels.statusPanel.value)"
                data-testid="agents-pane-opening"
              >
                <p class="flex items-center gap-2 font-mono text-xs text-text-4"><Spinner />Opening…</p>
              </div>
            </template>
          </PanelLayoutHost>

          <!-- The zero state: no PTY exists, so the pane says what a chat is,
               carries whatever ended the last one, and offers the same new-chat
               gesture the sidebar's + does. -->
          <div
            v-if="paneStatus === 'idle' && !paneResuming"
            class="hive-scroll absolute inset-0 z-10 overflow-y-auto bg-app"
            data-testid="agents-pane-empty"
          >
            <div class="flex min-h-full items-center justify-center px-8 py-10">
              <div class="flex w-full max-w-95 flex-col items-center gap-3 text-center">
                <IconMessagesSquare class="size-6 text-text-4" />
                <h2 class="text-body font-semibold text-text">No chat open</h2>
                <p class="text-xs leading-relaxed text-text-3">
                  A chat is an agent attached to a workspace's directory. It launches with the workspace's command and
                  MCP servers.
                </p>
                <p v-if="!workspaces.length" class="text-xs leading-relaxed text-text-3">
                  No workspaces yet. Author one under {{ root }}.
                </p>
                <InlineError
                  v-if="paneError"
                  testid="agents-pane-error"
                  variant="line"
                  class="leading-relaxed"
                  :message="paneError"
                />
                <BaseButton
                  size="sm"
                  :disabled="!workspaces.length"
                  data-testid="agents-new-session-open"
                  @click="handleNewSessionRequest"
                  >New chat</BaseButton
                >
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <AgentWorkspaceEditor
      v-if="workspaceEditorOpen"
      :workspace="editingWorkspace"
      :busy="workspaceEditorBusy"
      :error="workspaceEditorError"
      @close="workspaceEditorOpen = false"
      @save="saveWorkspace"
      @delete="deleteWorkspaceFromEditor"
    />

    <RenameDialog
      v-if="renamingSession"
      title="Rename chat"
      label="Chat name"
      testid="chat-rename"
      :name="renamingSession.name"
      :busy="renameBusy"
      :error="renameError"
      @close="renamingSession = null"
      @save="saveSessionRename"
    />
  </div>
</template>
