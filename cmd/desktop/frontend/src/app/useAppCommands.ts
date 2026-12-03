import { Open as openDiagnostics } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/diagnosticsservice'
import { nextTick, onMounted, ref, watch, type Ref } from 'vue'
import { useCommandPalette, useCommands } from '../composables/useCommands'
import { useLaunchers } from '../composables/useLaunchers'
import { useNewSession } from '../composables/useNewSession'
import { useReportDialog } from '../composables/useReportDialog'
import { useWailsEvent } from '../composables/useWailsEvent'
import {
  commandById,
  appletDeclaredCommand,
  appletID,
  launcherActionID,
  launcherCommandID,
  sessionViewCommandID,
  terminalWindowPosition,
  type CommandContext,
} from '../keybindings/catalog'
import { focusAgentsFilter, focusAgentsList, focusAgentsPane } from '../lib/agentsTree'
import {
  closeTerminalPane,
  closeTerminalWindow,
  codePaneFocused,
  findInTerminal,
  focusTerminalFilter,
  focusTerminalPane,
  focusTerminalPaneDirection,
  focusTerminalTree,
  newTerminalWindow,
  selectTerminalWindow,
  splitTerminalPane,
  stepTerminalWindow,
  zoomTerminalPane,
} from '../lib/terminalTree'
import { SESSION_VIEWS } from '../components/terminal/panelViews'
import { appletTabId } from '../lib/appletTabs'
import { useApplets } from '../stores/useApplets'
import { useAppTabs } from '../stores/useAppTabs'
import { useTasks } from '../stores/useTasks'
import { useDriveReview } from '../stores/useDriveReview'
import { usePopupTerminal } from '../stores/usePopupTerminal'
import { useSessionTabHost } from '../stores/useSessionTabHost'
import { useScaleTarget } from '../composables/useScaleTarget'
import { surfaces, useSurfaceScale } from '../stores/useSurfaceScale'
import { useTerminalSessions } from '../stores/useTerminalSessions'
import type { AppNavigation, FeedState } from './useAppNavigation'
import type { useAppMode } from './useAppMode'
import { useAppPaletteRows } from './useAppPaletteRows'
import type { useFeedCommands } from './useFeedCommands'
import type { useHubOverlays } from './useHubOverlays'

export interface AppCommandDeps {
  feed: FeedState
  nav: AppNavigation
  appMode: ReturnType<typeof useAppMode>
  overlays: ReturnType<typeof useHubOverlays>
  feedCommands: ReturnType<typeof useFeedCommands>
  onboardingActive: Ref<boolean>
  shellLoaded: Ref<boolean>
  openNewProfile: () => void
  focusFeedSearch: () => void
}

/**
 * One handler per bindable command id. The global keymap and the command
 * palette both dispatch through runCommand, so each command has one
 * implementation and the palette can show its live shortcut.
 */
export function useAppCommands(deps: AppCommandDeps) {
  const { feed, nav, appMode, overlays, feedCommands } = deps
  const { terminalActive, agentsActive, onScreenSessionSlug, terminalSidebarCollapsed, agentsSidebarCollapsed } =
    appMode
  const palette = useCommandPalette()
  const report = useReportDialog()
  const newSession = useNewSession()
  const surfaceScale = useSurfaceScale()
  const { scaleTarget } = useScaleTarget()
  const { sessionRepository, sessionServer } = useTerminalSessions()

  // Mounted on first use and then only hidden, because hiding it must not end
  // the shell inside it. It opens where the terminal on screen is, else in the
  // user's home (ADR ephemeral-popup-terminals).
  const popupTerminal = usePopupTerminal()
  const review = useDriveReview()
  const sessionTabs = useSessionTabHost()
  const popupTerminalMounted = ref(false)

  function togglePopupTerminal(): void {
    popupTerminal.toggle({ sessionSlug: onScreenSessionSlug.value || undefined })
  }

  // A launcher is the pop-up opened straight into a program, where the terminal
  // on screen is. Outside its context the core refuses the launch anyway, and a
  // pop-up that only reports that is worse than none (ADR
  // quick-terminal-launchers-are-session-scoped).
  function toggleLauncher(actionID: string): void {
    const command = commandById.value.get(launcherCommandID(actionID))
    if (command && !contextActive(command.context)) return
    popupTerminal.toggle({ launcher: actionID, sessionSlug: onScreenSessionSlug.value || undefined })
  }

  // On the store, because an applet's hive.terminal asks it directly.
  watch(popupTerminal.visible, (visible) => {
    if (visible) popupTerminalMounted.value = true
  })

  const applets = useApplets()
  const appTabs = useAppTabs()

  // Launchers are palette and keymap commands before any pop-up has opened.
  const launchers = useLaunchers()
  onMounted(() => {
    void launchers.refresh()
  })
  useWailsEvent('actions:updated', () => {
    void launchers.refresh()
  })

  // Reaching for a list or its filter also brings a collapsed sidebar back:
  // a hidden panel is not an answer to the chord.
  function revealSidebar(collapsed: Ref<boolean>, focus: () => void): void {
    collapsed.value = false
    void nextTick(focus)
  }

  const runMap: Record<string, () => void | Promise<void>> = {
    'feed.next': feed.selectNext,
    'feed.prev': feed.selectPrev,
    'feed.open-in-browser': feed.openSelectedInBrowser,
    'feed.toggle-unread': () => nav.navigateUnreadFilter(!feed.unreadOnly.value),
    'feed.toggle-preview': appMode.togglePreview,
    'feed.refresh': feed.refreshSources,
    'feed.toggle-selection': () => {
      if (feed.itemSelectionActive.value) feed.cancelItemSelection()
      else feed.enterItemSelection()
    },
    'feed.toggle-archive': async () => {
      if (feed.selectedItem.value) await feed.toggleArchive(feed.selectedItem.value)
    },
    'feed.mark-unread': async () => {
      if (feed.selectedItem.value) await feed.markItemUnread(feed.selectedItem.value, true)
    },
    'feed.mark-all-read': feedCommands.markSelectedFeedRead,
    'feed.mark-workspace-read': feedCommands.requestMarkWorkspaceRead,
    'palette.toggle': () => palette.toggle(),
    'report.open': () => {
      void report.reportProblem()
    },
    'report.bundle': report.openBundleDialog,
    'tasks.toggle': () => {
      // Only opening re-resolves the scope, and no resolved repo leaves the
      // persisted last-picked scope alone.
      if (!appMode.tasksActive.value && terminalActive.value && appMode.codeSessionRepoKey.value) {
        useTasks(appMode.targetOf('tasks')).setRepoKey(appMode.codeSessionRepoKey.value)
      }
      appMode.toggleTab('tasks')
    },
    'canvas.toggle': appMode.toggleDrive,
    'action-runs.toggle': () => appMode.toggleTab('runs'),
    'messages.toggle': () => appMode.toggleTab('messages'),
    'terminal.popup.toggle': togglePopupTerminal,
    'terminal.toggle-sidebar': appMode.toggleSidebar,
    'view.toggle-panel': appMode.togglePreview,
    'drive.toggle-comments': review.togglePageComments,
    'terminal.focus-sidebar': () => revealSidebar(terminalSidebarCollapsed, focusTerminalTree),
    'terminal.focus-pane': focusTerminalPane,
    // One combo, dispatched on whichever surface is on screen.
    'view.focus-search': () => {
      if (appMode.feedNavActive.value) void nextTick(deps.focusFeedSearch)
      else if (terminalActive.value) revealSidebar(terminalSidebarCollapsed, focusTerminalFilter)
      else if (agentsActive.value) revealSidebar(agentsSidebarCollapsed, focusAgentsFilter)
    },
    'terminal.new-window': newTerminalWindow,
    'terminal.close-window': closeTerminalWindow,
    'terminal.next-window': () => stepTerminalWindow(1),
    'terminal.prev-window': () => stepTerminalWindow(-1),
    'terminal.split-right': () => splitTerminalPane('horizontal'),
    'terminal.split-down': () => splitTerminalPane('vertical'),
    'terminal.close-pane': closeTerminalPane,
    'terminal.zoom-pane': zoomTerminalPane,
    'terminal.find': findInTerminal,
    'view.text-size-increase': () => surfaceScale.stepScale(scaleTarget(), 1),
    'view.text-size-decrease': () => surfaceScale.stepScale(scaleTarget(), -1),
    'view.text-size-reset': () => surfaceScale.resetScale(scaleTarget()),
    ...Object.fromEntries(
      surfaces.flatMap((surface) => [
        [`${surface}.text-size-increase`, () => surfaceScale.stepScale(surface, 1)],
        [`${surface}.text-size-decrease`, () => surfaceScale.stepScale(surface, -1)],
        [`${surface}.text-size-reset`, () => surfaceScale.resetScale(surface)],
      ]),
    ),
    'terminal.focus-pane-left': () => focusTerminalPaneDirection('left'),
    'terminal.focus-pane-right': () => focusTerminalPaneDirection('right'),
    'terminal.focus-pane-up': () => focusTerminalPaneDirection('up'),
    'terminal.focus-pane-down': () => focusTerminalPaneDirection('down'),
    'agents.focus-sidebar': () => revealSidebar(agentsSidebarCollapsed, focusAgentsList),
    'agents.focus-pane': focusAgentsPane,
    'session.new': () =>
      newSession.openBlank(
        sessionRepository(onScreenSessionSlug.value),
        'repository',
        undefined,
        sessionServer(onScreenSessionSlug.value),
      ),
    'window.hide': feed.hideWindow,
    'page.close': appMode.closeFront,
    'view.go-inbox': () => appMode.setMode('hub'),
    'view.go-code': () => appMode.setMode('terminal'),
    'view.go-chats': () => appMode.setMode('agents'),
    'diagnostics.open': () => void openDiagnostics(),
    'settings.open': () => nav.openSettings('application'),
    'history.back': () => nav.router.back(),
    'history.forward': () => nav.router.forward(),
    'palette.keys': () => palette.openWithScope('keys'),
    'palette.drive': () => palette.openWithScope('drive'),
    ...Object.fromEntries(
      SESSION_VIEWS.map((view) => [sessionViewCommandID(view.wire), () => sessionTabs.open(view.kind)]),
    ),
  }

  // Launchers and the numbered window jumps are one implementation each,
  // parameterised by what the id names, rather than an entry per command.
  function runCommand(id: string): void {
    const launcher = launcherActionID(id)
    if (launcher !== null) {
      toggleLauncher(launcher)
      return
    }
    const applet = appletID(id)
    if (applet !== null) {
      const command = commandById.value.get(id)
      if (!command || !contextActive(command.context)) return
      const declared = appletDeclaredCommand(id)
      // A page on screen takes it. Otherwise it needs a page to run in, so the applet opens.
      if (declared !== null && applets.deliverCommand(applet, declared)) return
      // The palette can open an applet over a hub view, whose own keys would keep
      // acting on rows under it.
      overlays.activityOpen.value = false
      if (declared !== null) applets.openForCommand(applet, declared)
      else applets.toggle(applet)
      return
    }
    const window = terminalWindowPosition(id)
    if (window !== null) {
      selectTerminalWindow(window)
      return
    }
    void runMap[id]?.()
  }

  function contextActive(context: CommandContext): boolean {
    switch (context) {
      case 'feed':
        return appMode.feedNavActive.value
      case 'terminal':
        return terminalActive.value
      // Terminal mode with nothing attached is the session picker, which has
      // no more terminal to work with than the feed does.
      case 'terminal-session':
        return terminalActive.value && !!onScreenSessionSlug.value
      case 'terminal-pane':
        return terminalActive.value && !!onScreenSessionSlug.value && codePaneFocused()
      case 'agents':
        return agentsActive.value
      case 'sidebar':
        return appMode.canToggleSidebar.value
      case 'panel':
        return appMode.canTogglePreview.value
      case 'review':
        return appMode.driveActive.value && review.pageReviewed.value
      // Excludes the session picker for terminal-session's reason: with no
      // emulator drawn, the chord would change a size nobody can see.
      case 'any-terminal':
        return (
          (terminalActive.value && !!onScreenSessionSlug.value) || agentsActive.value || popupTerminal.visible.value
        )
      case 'session':
        return sessionTabs.views.value.length > 0
      case 'global':
        return true
    }
  }

  useAppPaletteRows(deps, runCommand, contextActive)
  useCommands(applets.pageRows)
  applets.setCommandRunner(runCommand)
  // An applet's tab in the title bar strip. `add` puts it in the strip when it is not there.
  applets.setPageTabOpener((id, add) => {
    if (!add && !appTabs.has(appletTabId(id))) return false
    appMode.activateTab(appletTabId(id))
    return true
  })
  watch(onScreenSessionSlug, applets.setRouteSession, { immediate: true })

  return { runCommand, contextActive, popupTerminalMounted }
}
