import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TerminalSettingsView from '../TerminalSettingsView.vue'
import { defaultTerminalFontWeight, defaultTerminalFontWeightBold } from '../../stores/useTerminalFont'
import { TERMINAL_FONT } from '../../lib/terminalFaces'
import { resetInstalledFontsForTests } from '../../composables/useInstalledFonts'

const mocks = vi.hoisted(() => ({
  SetTerminalShowScrollbars: vi.fn().mockResolvedValue(undefined),
  SetTerminalMonochromeAgentIcons: vi.fn().mockResolvedValue(undefined),
  SetTerminalScale: vi.fn(),
  SetTerminalShowWindows: vi.fn(),
  SetTerminalPoolSize: vi.fn(),
  SetTerminalSessionAge: vi.fn(),
  SetTerminalFontFamily: vi.fn(),
  SetTerminalFontWeights: vi.fn(),
  Fonts: vi.fn().mockResolvedValue({ all: ['Fira Code', 'Menlo'], monospace: ['Fira Code', 'Menlo'] }),
  ReviewKeepSent: vi.fn().mockResolvedValue('90d'),
  SetReviewKeepSent: vi.fn().mockResolvedValue(undefined),
}))
vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/settingsservice', () => ({
  AppearanceSettings: vi.fn().mockResolvedValue({
    theme: '',
    terminalScale: 100,
    terminalFontFamily: '',
    terminalFontWeight: 0,
    terminalFontWeightBold: 0,
    terminalShowWindows: true,
    terminalPoolSize: 3,
    terminalShowSessionAge: true,
    terminalSessionAgeThresholdDays: 5,
  }),
  Fonts: mocks.Fonts,
  SetTheme: vi.fn(),
  SetTerminalScale: mocks.SetTerminalScale,
  SetTerminalFontFamily: mocks.SetTerminalFontFamily,
  SetTerminalFontWeights: mocks.SetTerminalFontWeights,
  SetTerminalShowScrollbars: mocks.SetTerminalShowScrollbars,
  SetTerminalMonochromeAgentIcons: mocks.SetTerminalMonochromeAgentIcons,
  SetTerminalShowWindows: mocks.SetTerminalShowWindows,
  SetTerminalPoolSize: mocks.SetTerminalPoolSize,
  SetTerminalSessionAge: mocks.SetTerminalSessionAge,
  ReviewKeepSent: mocks.ReviewKeepSent,
  SetReviewKeepSent: mocks.SetReviewKeepSent,
}))

beforeEach(() => {
  vi.clearAllMocks()
  localStorage.clear()
  // The scan is a module singleton that runs once, so without this the second
  // mount in this file would keep the first test's list.
  resetInstalledFontsForTests()
  mocks.Fonts.mockResolvedValue({ all: ['Fira Code', 'Menlo'], monospace: ['Fira Code', 'Menlo'] })
  document.body.innerHTML = ''
})

describe('TerminalSettingsView', () => {
  it('toggles terminal scrollbars and persists the choice', async () => {
    const wrapper = mount(TerminalSettingsView)
    await flushPromises()
    const toggle = wrapper.get('[data-testid="settings-terminal-show-scrollbars"]')
    expect(toggle.attributes('aria-checked')).toBe('false')
    await toggle.trigger('click')
    await flushPromises()
    expect(toggle.attributes('aria-checked')).toBe('true')
    expect(mocks.SetTerminalShowScrollbars).toHaveBeenLastCalledWith(true)
    await toggle.trigger('click')
    await flushPromises()
    expect(mocks.SetTerminalShowScrollbars).toHaveBeenLastCalledWith(false)
    wrapper.unmount()
  })

  it('toggles monochrome agent icons and persists the choice', async () => {
    const wrapper = mount(TerminalSettingsView)
    await flushPromises()
    const toggle = wrapper.get('[data-testid="settings-terminal-monochrome-agent-icons"]')
    expect(toggle.attributes('aria-checked')).toBe('false')
    await toggle.trigger('click')
    await flushPromises()
    expect(toggle.attributes('aria-checked')).toBe('true')
    expect(mocks.SetTerminalMonochromeAgentIcons).toHaveBeenLastCalledWith(true)
    wrapper.unmount()
  })

  it('edits the same terminal scale Settings ▸ Appearance does', async () => {
    const wrapper = mount(TerminalSettingsView)
    const value = (): string => wrapper.get('[data-testid="settings-terminal-scale-stepper-value"]').text()
    expect(value()).toBe('100%')

    await wrapper.get('[data-testid="settings-terminal-scale-stepper-increase"]').trigger('click')

    expect(value()).toBe('110%')
    expect(mocks.SetTerminalScale).toHaveBeenLastCalledWith(110)
  })

  // #181: the terminal shipped with no weight control at all, so normal cells
  // rendered at whatever the atlas drew.
  it('reflects and changes the terminal font weight', async () => {
    const wrapper = mount(TerminalSettingsView)

    expect(
      wrapper
        .find(`[data-testid="settings-terminal-font-weight-${defaultTerminalFontWeight}"]`)
        .attributes('aria-pressed'),
    ).toBe('true')

    await wrapper.find('[data-testid="settings-terminal-font-weight-400"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-testid="settings-terminal-font-weight-400"]').attributes('aria-pressed')).toBe('true')
    expect(mocks.SetTerminalFontWeights).toHaveBeenCalledWith(400, defaultTerminalFontWeightBold)
  })

  // Both weights go through one setter: written separately, a caller could land
  // a normal weight above the bold one.
  it('persists both weights when only the bold one changes', async () => {
    const wrapper = mount(TerminalSettingsView)
    mocks.SetTerminalFontWeights.mockClear()

    await wrapper.find('[data-testid="settings-terminal-font-weight-bold-600"]').trigger('click')
    await flushPromises()

    expect(mocks.SetTerminalFontWeights).toHaveBeenCalledWith(defaultTerminalFontWeight, 600)
  })

  // The scan is what the webview cannot do for itself, and the bundled face
  // leads the list whether or not it is also installed system-wide.
  it('offers the installed monospace families with the bundled face first', async () => {
    const wrapper = mount(TerminalSettingsView)
    await flushPromises()

    await wrapper.get('[data-testid="settings-terminal-font-family-select"]').trigger('click')
    await flushPromises()

    // The families can only have come from the binding — the scan is what the
    // webview cannot do for itself, and its result is cached for the process.
    const labels = Array.from(document.querySelectorAll('[role="option"]'))
    expect(labels.map((el) => el.textContent?.trim())).toEqual([`${TERMINAL_FONT} · bundled`, 'Fira Code', 'Menlo'])
    wrapper.unmount()
  })

  it('sets how long sent reviews are kept', async () => {
    mocks.ReviewKeepSent.mockResolvedValue('90d')
    const wrapper = mount(TerminalSettingsView)
    await flushPromises()

    await wrapper.get('[data-testid="settings-review-keep-sent-select"]').trigger('click')
    await flushPromises()
    document.querySelector<HTMLElement>('[data-testid="settings-review-keep-sent-select-option-off"]')?.click()
    await flushPromises()

    expect(mocks.SetReviewKeepSent).toHaveBeenCalledWith('off')
    wrapper.unmount()
  })

  it('reflects and toggles the terminal window listing', async () => {
    const wrapper = mount(TerminalSettingsView)

    const toggle = wrapper.get('[data-testid="settings-terminal-show-windows"]')
    expect(toggle.attributes('aria-checked')).toBe('true')

    await toggle.trigger('click')
    await flushPromises()

    expect(toggle.attributes('aria-checked')).toBe('false')
    expect(mocks.SetTerminalShowWindows).toHaveBeenCalledWith(false)
  })

  it('disables session age badges and changes their threshold', async () => {
    const wrapper = mount(TerminalSettingsView)
    await flushPromises()

    const toggle = wrapper.get('[data-testid="settings-terminal-session-age"]')
    expect(toggle.attributes('aria-checked')).toBe('true')

    await toggle.trigger('click')
    await wrapper.get('[data-testid="settings-terminal-session-age-threshold-increase"]').trigger('click')
    await flushPromises()

    expect(toggle.attributes('aria-checked')).toBe('false')
    expect(wrapper.get('[data-testid="settings-terminal-session-age-threshold-value"]').text()).toBe('6 days')
    expect(mocks.SetTerminalSessionAge.mock.calls).toEqual([
      [false, 5],
      [false, 6],
    ])
  })

  it('reflects and changes the terminal warm-session count', async () => {
    const wrapper = mount(TerminalSettingsView)

    expect(wrapper.find('[data-testid="settings-terminal-pool-size-3"]').attributes('aria-pressed')).toBe('true')

    await wrapper.find('[data-testid="settings-terminal-pool-size-5"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-testid="settings-terminal-pool-size-5"]').attributes('aria-pressed')).toBe('true')
    expect(mocks.SetTerminalPoolSize).toHaveBeenCalledWith(5)
  })
})
