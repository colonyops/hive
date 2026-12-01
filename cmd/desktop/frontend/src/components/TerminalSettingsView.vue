<script setup lang="ts">
// Terminal settings: everything that governs a terminal wherever one is drawn
// — the Code tab, the pop-up panel, and the Agents area's chats.
import { computed, defineAsyncComponent, onMounted } from 'vue'
import AppSelect from '@hive/ui/components/ui/AppSelect.vue'
import AppSwitch from '@hive/ui/components/ui/AppSwitch.vue'
import SettingsPage from './settings/SettingsPage.vue'
import SettingsRow from './settings/SettingsRow.vue'
import SettingsSection from './settings/SettingsSection.vue'
import SegmentedControl from '@hive/ui/components/ui/SegmentedControl.vue'
import SettingsStepper from './settings/SettingsStepper.vue'
import SurfaceScaleRow from './settings/SurfaceScaleRow.vue'
import {
  terminalFontWeightLabels,
  terminalFontWeights,
  terminalLetterSpacings,
  terminalLineHeights,
  useTerminalFont,
  type TerminalFontWeight,
  type TerminalLetterSpacing,
  type TerminalLineHeight,
} from '../stores/useTerminalFont'
import { TERMINAL_FONT } from '../lib/terminalFaces'
import { loadInstalledFonts, useInstalledFonts } from '../composables/useInstalledFonts'
import { terminalPoolSizes, useTerminalPoolSize } from '../stores/useTerminalPoolSize'
import {
  maxTerminalSessionAgeThresholdDays,
  minTerminalSessionAgeThresholdDays,
  useTerminalSessionAge,
} from '../stores/useTerminalSessionAge'
import { useTerminalStatusBar } from '../stores/useTerminalStatusBar'
import { useTerminalScrollbars } from '../stores/useTerminalScrollbars'
import { useTerminalAgentIcons } from '../stores/useTerminalAgentIcons'
import { useTerminalShowWindows } from '../stores/useTerminalShowWindows'
import { reviewKeepSentOptions, useReviewKeepSent } from '../stores/useReviewKeepSent'

// Async so xterm and its addons stay on the terminal chunk rather than joining
// the bundle everyone who opens any settings pane pays for.
const TerminalPreview = defineAsyncComponent(() => import('./settings/TerminalPreview.vue'))

const {
  selectedFamily: fontFamily,
  weight: fontWeight,
  weightBold: fontWeightBold,
  lineHeight,
  letterSpacing,
  setFontFamily,
  setFontWeight,
  setFontWeightBold,
  setLineHeight,
  setLetterSpacing,
} = useTerminalFont()
const { monospace: fontFamilies } = useInstalledFonts()
const { showScrollbars, setShowScrollbars } = useTerminalScrollbars()
const { monochrome: monochromeAgentIcons, setMonochrome: setMonochromeAgentIcons } = useTerminalAgentIcons()
const { showWindows, setShowWindows } = useTerminalShowWindows()
const { showStatusBar, setShowStatusBar } = useTerminalStatusBar()
const { poolSize, setPoolSize } = useTerminalPoolSize()
const { keepSent, setKeepSent } = useReviewKeepSent()
const keepSentOptions = reviewKeepSentOptions.map((option) => ({ ...option }))
const {
  enabled: showSessionAge,
  thresholdDays: sessionAgeThresholdDays,
  setEnabled: setShowSessionAge,
  setThresholdDays: setSessionAgeThresholdDays,
} = useTerminalSessionAge()
const sessionAgeThresholdLabel = computed(
  () => `${sessionAgeThresholdDays.value} ${sessionAgeThresholdDays.value === 1 ? 'day' : 'days'}`,
)

// The bundled face leads the list whether or not it is also installed
// system-wide, so the shipped default is always the first thing offered.
const fontFamilyOptions = computed(() => [
  { value: TERMINAL_FONT, label: `${TERMINAL_FONT} · bundled` },
  ...fontFamilies.value
    .filter((family) => family !== TERMINAL_FONT)
    .map((family) => ({ value: family, label: family })),
])
const fontWeightOptions = terminalFontWeights.map((value) => ({
  value: String(value),
  label: terminalFontWeightLabels[value],
}))
const lineHeightOptions = terminalLineHeights.map((value) => ({
  value: String(value),
  label: value.toFixed(1),
}))
const letterSpacingOptions = terminalLetterSpacings.map((value) => ({
  value: String(value),
  label: value === 0 ? 'None' : `+${value}`,
}))
const poolSizeOptions = terminalPoolSizes.map((value) => ({ value: String(value), label: String(value) }))

function onFontWeightChange(value: string): void {
  setFontWeight(Number(value) as TerminalFontWeight)
}

function onFontWeightBoldChange(value: string): void {
  setFontWeightBold(Number(value) as TerminalFontWeight)
}

function onLineHeightChange(value: string): void {
  setLineHeight(Number(value) as TerminalLineHeight)
}

function onLetterSpacingChange(value: string): void {
  setLetterSpacing(Number(value) as TerminalLetterSpacing)
}

function onPoolSizeChange(value: string): void {
  setPoolSize(Number(value))
}

// Scanning every font on the machine is not worth doing until this pane is the
// one on screen.
onMounted(() => {
  loadInstalledFonts()
})
</script>

<template>
  <SettingsPage testid="settings-terminal">
    <SettingsSection
      title="Typography"
      description="How terminal text is drawn, everywhere one appears. Changes apply to open terminals immediately."
      boxed
    >
      <SettingsRow
        label="Font"
        hint="Monospace families installed on this machine. The powerline and devicon glyphs agent TUIs draw with come from a bundled symbol face, so a family that lacks them still renders them."
        testid="settings-terminal-font-family"
      >
        <AppSelect
          class="w-55"
          :model-value="fontFamily"
          :options="fontFamilyOptions"
          searchable
          search-placeholder="Search fonts"
          aria-label="Terminal font"
          testid="settings-terminal-font-family-select"
          @update:model-value="setFontFamily"
        />
      </SettingsRow>
      <SurfaceScaleRow
        surface="terminal"
        label="Text size"
        hint="Applies immediately to open terminals; tmux re-fits their grid."
        testid="settings-terminal-scale"
      />
      <SettingsRow
        label="Font weight"
        hint="The weight normal text draws at. A family that ships fewer weights renders the nearest one it has."
      >
        <SegmentedControl
          :model-value="String(fontWeight)"
          :options="fontWeightOptions"
          aria-label="Font weight"
          testid="settings-terminal-font-weight"
          @update:model-value="onFontWeightChange"
        />
      </SettingsRow>
      <SettingsRow label="Bold weight" hint="The weight bold text draws at.">
        <SegmentedControl
          :model-value="String(fontWeightBold)"
          :options="fontWeightOptions"
          aria-label="Bold weight"
          testid="settings-terminal-font-weight-bold"
          @update:model-value="onFontWeightBoldChange"
        />
      </SettingsRow>
      <SettingsRow
        label="Line height"
        hint="Multiplies the row height. Taller rows are easier to scan; each one costs a row of grid in the same pane."
      >
        <SegmentedControl
          :model-value="String(lineHeight)"
          :options="lineHeightOptions"
          aria-label="Line height"
          testid="settings-terminal-line-height"
          @update:model-value="onLineHeightChange"
        />
      </SettingsRow>
      <SettingsRow
        label="Letter spacing"
        hint="Extra tracking in device pixels — half a point per step on a Retina display. Wider cells fit fewer columns."
      >
        <SegmentedControl
          :model-value="String(letterSpacing)"
          :options="letterSpacingOptions"
          aria-label="Letter spacing"
          testid="settings-terminal-letter-spacing"
          @update:model-value="onLetterSpacingChange"
        />
      </SettingsRow>
      <div class="px-4 py-3.5"><TerminalPreview /></div>
    </SettingsSection>

    <SettingsSection title="Appearance" boxed>
      <SettingsRow
        label="Show scrollbars"
        hint="Show a draggable scrollbar in single-pane and zoomed Code terminals. Scrollbars stay hidden while split panes are visible."
      >
        <AppSwitch
          :model-value="showScrollbars"
          aria-label="Show scrollbars"
          testid="settings-terminal-show-scrollbars"
          @update:model-value="setShowScrollbars"
        />
      </SettingsRow>
      <SettingsRow
        label="Monochrome agent icons"
        hint="Draw agent icons in the color of the other icons in the session tree and tabs, rather than in full color."
      >
        <AppSwitch
          :model-value="monochromeAgentIcons"
          aria-label="Monochrome agent icons"
          testid="settings-terminal-monochrome-agent-icons"
          @update:model-value="setMonochromeAgentIcons"
        />
      </SettingsRow>
    </SettingsSection>

    <SettingsSection title="Behaviour" description="What the terminal keeps on hand while you work." boxed>
      <SettingsRow
        label="Always show windows"
        hint="List every active session's windows in the session tree, not just the attached one's."
      >
        <AppSwitch
          :model-value="showWindows"
          aria-label="Always show windows"
          testid="settings-terminal-show-windows"
          @update:model-value="setShowWindows"
        />
      </SettingsRow>
      <SettingsRow
        label="Session status bar"
        hint="Show the attached session's directory, branch and pull request above the terminal, with buttons to open its checkout."
      >
        <AppSwitch
          :model-value="showStatusBar"
          aria-label="Session status bar"
          testid="settings-terminal-show-status-bar"
          @update:model-value="setShowStatusBar"
        />
      </SettingsRow>
      <SettingsRow
        label="Session age badges"
        hint="Mark Hive sessions in the Code sidebar once they reach the configured age. Scratch terminals and pinned chats are not marked."
      >
        <AppSwitch
          :model-value="showSessionAge"
          aria-label="Session age badges"
          testid="settings-terminal-session-age"
          @update:model-value="setShowSessionAge"
        />
      </SettingsRow>
      <SettingsRow label="Show after" hint="Age is measured in whole days from when the session was created.">
        <SettingsStepper
          :model-value="sessionAgeThresholdDays"
          :display="sessionAgeThresholdLabel"
          :min="minTerminalSessionAgeThresholdDays"
          :max="maxTerminalSessionAgeThresholdDays"
          :step="1"
          aria-label="Session age threshold"
          testid="settings-terminal-session-age-threshold"
          @update:model-value="setSessionAgeThresholdDays"
        />
      </SettingsRow>
      <SettingsRow
        label="Warm sessions"
        hint="Sessions kept attached in the background so switching back is instant. Each holds a tmux client, its stream, and its terminals."
      >
        <SegmentedControl
          :model-value="String(poolSize)"
          :options="poolSizeOptions"
          aria-label="Warm sessions"
          testid="settings-terminal-pool-size"
          @update:model-value="onPoolSizeChange"
        />
      </SettingsRow>
    </SettingsSection>

    <SettingsSection
      title="Reviews"
      description="What Hive keeps of the reviews you send from a session's Diff view."
      boxed
    >
      <SettingsRow
        label="Keep sent reviews"
        hint="Your comments, the agent comments you send on or dismiss, and the diffs they were about. They are JSON files in the reviews folder of hive's data directory, which agents read to turn repeated feedback into lint rules and tests. Off stops keeping them and deletes what is kept."
        testid="settings-review-keep-sent"
      >
        <AppSelect
          class="w-40"
          :model-value="keepSent"
          :options="keepSentOptions"
          aria-label="Keep sent reviews"
          testid="settings-review-keep-sent-select"
          @update:model-value="setKeepSent"
        />
      </SettingsRow>
    </SettingsSection>
  </SettingsPage>
</template>
