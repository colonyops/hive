<script setup lang="ts">
import { computed, defineAsyncComponent, h, useTemplateRef, type Component } from 'vue'
import TitleBar from './components/TitleBar.vue'
import ModeSkeleton from './components/ModeSkeleton.vue'
import ProfileRail from './components/ProfileRail.vue'
import OnboardingScreen from './components/OnboardingScreen.vue'
import ProfileSettingsView from './components/ProfileSettingsView.vue'
import SettingsView from './components/SettingsView.vue'
import SequenceHint from './components/SequenceHint.vue'
import DrivePage from './components/drive/DrivePage.vue'
import AppletPageTabs from './components/applets/AppletPageTabs.vue'
import TasksView from './components/tasks/TasksView.vue'
import ActionRunsView from './components/ActionRunsView.vue'
import MessagesView from './components/messages/MessagesView.vue'
import FlowsView from './pipeline/components/FlowsView.vue'
import FeedHub from './app/FeedHub.vue'
import AppDialogs from './app/AppDialogs.vue'
import { useAppCommands } from './app/useAppCommands'
import { useAppMode } from './app/useAppMode'
import { useAppNavigation } from './app/useAppNavigation'
import { useFeedCommands } from './app/useFeedCommands'
import { useGlobalKeymap } from './app/useGlobalKeymap'
import { useHubOverlays } from './app/useHubOverlays'
import { loadAgentsMode, loadTerminalMode, useModePreload } from './app/useModePreload'
import { useOnboarding } from './app/useOnboarding'
import { useProfileActions } from './app/useProfileActions'
import { useHiveLinkClicks } from './app/useHiveLinkClicks'
import { useReveal } from './app/useReveal'
import { useSelectedItemDetail } from './app/useSelectedItemDetail'
import { useSelfUpdate } from './app/useSelfUpdate'
import { useCommandPalette } from './composables/useCommands'
import { useConfirmation } from '@hive/ui/composables/useConfirmation'
import { useFeedState } from './composables/useFeedState'
import { useGitHubConnection } from './composables/useGitHubConnection'
import { useWailsEvent } from './composables/useWailsEvent'
import { useFlowsSession } from './pipeline/composables/useFlowsSession'
import { useActivity } from './stores/useActivity'
import { useApplets } from './stores/useApplets'
import { useAppTabs } from './stores/useAppTabs'
import { useJobs } from './stores/useJobs'
import { kind } from './lib/itemPresentation'
import { AGENTS_SIDEBAR, TERMINAL_SIDEBAR, type ModeSidebar } from './lib/modeSidebars'

// The dev strip is a Vite dev build's own chrome and never ships. The developer
// tools behind it can be turned on in a shipped build (ADR
// developer-tools-are-reachable-in-a-shipped-build-behind-a-setting), so their
// chunk is always defined and fetched only when the pane opens.
const devMode = import.meta.env.DEV
const DevBar = devMode ? defineAsyncComponent(() => import('./components/DevBar.vue')) : null
const DevView = defineAsyncComponent(() => import('./components/DevView.vue'))
// Async so xterm.js stays out of the initial bundle: the hub must not pay for
// a terminal at startup. useModePreload fetches both once the hub is up.
const lazyMode = (loader: () => Promise<Component>, sidebar: ModeSidebar) =>
  defineAsyncComponent({ loader, delay: 0, loadingComponent: () => h(ModeSkeleton, { sidebar }) })
const TerminalMode = lazyMode(loadTerminalMode, TERMINAL_SIDEBAR)
const AgentsMode = lazyMode(loadAgentsMode, AGENTS_SIDEBAR)
const PopupTerminal = defineAsyncComponent(() => import('./components/PopupTerminal.vue'))

const feed = useFeedState()
const { profiles, profilesLoaded, profilesError, activeProfile, activeProfileId, items } = feed
// The flows session is app-lived: the Go engine keeps every flow running with
// the canvas closed, and the sidebar reads the flow listing either way.
const session = useFlowsSession()
const github = useGitHubConnection()
const confirmation = useConfirmation()

const nav = useAppNavigation(feed, session)
const { router, flowsActive, devActive, profileSettingsActive } = nav
const profileActions = useProfileActions(feed, nav, confirmation, github)
const onboarding = useOnboarding(feed, github, router)
const { active: onboardingActive, screen: onboardingScreen } = onboarding
const shellLoaded = computed(() => (profilesLoaded.value || !!profilesError.value) && onboarding.loaded.value)
const appMode = useAppMode(feed, nav, onboardingActive, shellLoaded)
const { mode, terminalActive, agentsActive, hubActive, settingsActive, driveActive, tasksActive, appletActive } =
  appMode
const { terminalMounted, agentsMounted } = appMode
const { terminalSidebarCollapsed, agentsSidebarCollapsed, feedSidebarCollapsed, previewCollapsed } = appMode
useModePreload(() => shellLoaded.value && !onboardingActive.value, appMode.prepareTerminal)
const overlays = useHubOverlays()
const { activityOpen } = overlays
const update = useSelfUpdate(confirmation, feed.showToast)
const reveal = useReveal(nav, session, feed.showToast, appMode.openDrive)
useHiveLinkClicks((message) => feed.showToast(message, { severity: 'error' }))
const feedCommands = useFeedCommands(feed, confirmation)
const itemDetail = useSelectedItemDetail(feed)

const feedHub = useTemplateRef<{ focusSearch: () => void }>('feedHub')
const { runCommand, contextActive, popupTerminalMounted } = useAppCommands({
  feed,
  nav,
  appMode,
  overlays,
  feedCommands,
  onboardingActive,
  shellLoaded,
  openNewProfile: profileActions.openNewProfile,
  focusFeedSearch: () => feedHub.value?.focusSearch(),
})
const palette = useCommandPalette()
useGlobalKeymap({
  runCommand,
  contextActive,
  paletteOpen: palette.open,
  activityOpen,
})

const { unseenCount: unseenActivity } = useActivity()
const { activeJobs, hasActive: jobsActive } = useJobs()

// What the actions editor autocompletes "applies to" against. kind() never
// returns empty, so untyped items are offered as a target like any other.
const knownFeedTypes = computed(() =>
  [...new Set(items.value.map((item) => kind(item)))].sort((a, b) => a.localeCompare(b)),
)

// The engine commits before it announces, so this is when inbox items are
// readable; log:appended may route nowhere at all.
useWailsEvent('inbox:updated', () => {
  void feed.refresh()
})
// The session keeps an unsaved editor draft private while refreshing the rest.
useWailsEvent('flows:updated', () => {
  void session.reloadFlows()
})

const applets = useApplets()
const appTabs = useAppTabs()
</script>

<template>
  <main class="h-screen w-screen overflow-hidden bg-app text-text">
    <div class="flex h-full min-h-0 flex-col overflow-hidden">
      <TitleBar
        :profile-name="onboardingActive ? undefined : (activeProfile?.name ?? 'Loading')"
        :mode="mode"
        :active-tab="appMode.activeTab.value"
        :tabs="appTabs.tabs.value"
        :tab-names="appTabs.names.value"
        :activity-active="activityOpen"
        :error-count="reveal.errorCount.value"
        :unseen-activity="unseenActivity"
        :jobs-active="jobsActive"
        :active-jobs="activeJobs"
        :update-available="update.available.value"
        :update-installing="update.installing.value"
        :latest-version="update.latestVersion.value"
        :can-go-back="nav.canGoBack.value"
        :can-go-forward="nav.canGoForward.value"
        :sidebar-collapsed="appMode.sidebarCollapsed.value"
        :can-toggle-sidebar="appMode.canToggleSidebar.value"
        :preview-collapsed="appMode.previewToggleCollapsed.value"
        :can-toggle-preview="appMode.canTogglePreview.value"
        @activate-tab="appMode.activateTab"
        @close-tab="appMode.closeTab"
        @move-tab="appTabs.move"
        @open-new-tab="appMode.openNewInstance"
        @rename-tab="appTabs.rename"
        @manage-applets="nav.selectApplicationSettingsSection('applets')"
        @back="router.back()"
        @forward="router.forward()"
        @open-error-node="reveal.openErrorNode"
        @open-activity="overlays.toggleActivity"
        @open-job-run="nav.openJobRun"
        @open-job-log="appMode.openActionRuns"
        @open-update="update.openUpdate"
        @toggle-sidebar="appMode.toggleSidebar"
        @toggle-preview="appMode.togglePreview"
        @open-palette="palette.toggle()"
        @toggle-maximise="appMode.toggleMaximise"
      />
      <!-- Always fills the frame, so the chrome below holds its place whatever a
           page is doing, including an async page that has not arrived. -->
      <div class="flex min-h-0 min-w-0 flex-1 flex-col">
        <!-- An empty frame until the profiles resolve, so a returning user never
             sees onboarding flash by. A load failure falls through to the shell,
             which renders the error with a retry. -->
        <div v-if="!shellLoaded" class="flex min-h-0 flex-1 items-center justify-center font-mono text-xs text-text-4">
          Loading…
        </div>
        <OnboardingScreen v-else-if="onboardingActive" v-bind="onboardingScreen" v-on="onboarding.screenEvents" />
        <!-- v-show, not a branch of the chain above: leaving a mode hides it and
             never unmounts it (see useAppMode). -->
        <TerminalMode
          v-if="terminalMounted"
          v-show="terminalActive"
          :active="terminalActive"
          :sidebar-collapsed="terminalSidebarCollapsed"
          :drive="appMode.codeDrive.value"
          :overlay-open="activityOpen || !!applets.open.value"
          @session-repo-key="appMode.codeSessionRepoKey.value = $event"
        />
        <AgentsMode
          v-if="agentsMounted"
          v-show="agentsActive"
          :active="agentsActive"
          :sidebar-collapsed="agentsSidebarCollapsed"
        />
        <SettingsView
          v-if="settingsActive"
          :active-category="nav.applicationSettingsSection.value"
          :known-feed-types="knownFeedTypes"
          @close="appMode.closeTab('settings')"
          @select-category="nav.selectApplicationSettingsSection"
        />
        <!-- Keyed by the tab, so a second Drive or Tasks tab is its own page
             with its own state rather than this one re-rendered. -->
        <DrivePage
          v-if="driveActive"
          :key="appMode.activeInstance.value ?? 'drive'"
          :scope="appMode.driveScope.value"
          :sidebar-collapsed="appMode.driveSidebarCollapsed.value"
          @update:scope="appMode.updateDriveScope"
          @close="appMode.closeTab(appMode.activeInstance.value ?? 'drive')"
          @open-url="feed.openUrl"
          @setup="nav.selectApplicationSettingsSection('mcp')"
        />
        <TasksView
          v-if="tasksActive"
          :key="appMode.activeInstance.value ?? 'tasks'"
          :instance="appMode.activeInstance.value ?? 'tasks'"
          embedded
          :keys-active="!palette.open.value && !activityOpen && !applets.open.value"
        />
        <MessagesView v-if="appMode.messagesActive.value" />
        <ActionRunsView
          v-if="appMode.runsActive.value"
          :initial-run-id="appMode.runsRunId.value"
          @select="appMode.selectActionRun"
          @open-item="nav.openActionRunItem"
        />
        <div v-show="appletActive" class="flex min-h-0 min-w-0 flex-1 flex-col">
          <AppletPageTabs
            :tabs="appTabs.tabs.value"
            :tab-names="appTabs.names.value"
            :active-id="appMode.openAppletId.value"
            :on-screen="appletActive && !palette.open.value && !activityOpen"
            @close="appMode.closeTab"
          />
        </div>
        <!-- The profile rail stays mounted across the feed, flows, and profile
             settings pages, so the flows canvas never strands the user. -->
        <div v-if="hubActive" class="flex min-h-0 flex-1">
          <ProfileRail
            :profiles="profiles"
            :active-profile-id="activeProfileId"
            @select="nav.requestSelectProfile"
            @add="profileActions.openNewProfile"
            @reorder="feed.reorderProfiles"
          />
          <DevView v-if="devActive" @close="nav.openFeed()" />
          <ProfileSettingsView
            v-else-if="profileSettingsActive && activeProfile"
            :profile="activeProfile"
            :active-section="nav.profileSettingsSection.value"
            :renaming="feed.renamingProfile.value"
            :rename-error="feed.renameProfileError.value"
            :toggling="feed.togglingProfileId.value !== null"
            :toggle-error="feed.toggleProfileError.value"
            :setting-image="feed.settingProfileImage.value"
            :image-error="feed.profileImageError.value"
            @close="nav.openFeed()"
            @rename="profileActions.renameProfile"
            @toggle-enabled="profileActions.setProfileEnabled"
            @set-image="profileActions.setProfileImage"
            @clear-image="profileActions.clearProfileImage"
            @delete="profileActions.openDeleteProfile"
            @select-section="nav.selectProfileSettingsSection"
          />
          <FlowsView v-else-if="flowsActive" />
          <FeedHub
            v-else
            ref="feedHub"
            v-model:preview-collapsed="previewCollapsed"
            :feed="feed"
            :nav="nav"
            :feed-commands="feedCommands"
            :detail="itemDetail"
            :sidebar-collapsed="feedSidebarCollapsed"
            :github-connected="github.connected.value"
            @open-run-log="appMode.openActionRuns"
          />
        </div>
      </div>
      <DevBar v-if="devMode" />
      <SequenceHint />
    </div>
    <AppDialogs
      :feed="feed"
      :nav="nav"
      :confirmation="confirmation"
      :overlays="overlays"
      :profile-actions="profileActions"
      :feed-commands="feedCommands"
      :open-activity-item="reveal.openActivityItem"
    />
    <PopupTerminal v-if="popupTerminalMounted" />
  </main>
</template>
