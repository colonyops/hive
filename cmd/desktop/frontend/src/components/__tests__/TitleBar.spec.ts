import { describe, expect, it } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TitleBar from '../TitleBar.vue'

describe('TitleBar', () => {
  it('renders no profile controls during onboarding (no profile)', () => {
    const wrapper = mount(TitleBar, { props: {} })
    expect(wrapper.find('[data-testid="titlebar-toggle-sidebar"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="titlebar-activity"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="titlebar-command-palette"]').exists()).toBe(false)
  })

  it('shows the Activity icon once a profile is loaded and emits open-activity on click', async () => {
    const onboarding = mount(TitleBar, { props: {} })
    expect(onboarding.find('[data-testid="titlebar-activity"]').exists()).toBe(false)

    const wrapper = mount(TitleBar, { props: { profileName: 'Triage' } })
    const link = wrapper.find('[data-testid="titlebar-activity"]')
    expect(link.exists()).toBe(true)
    expect(link.attributes('aria-label')).toBe('Open activity')

    await link.trigger('click')
    expect(wrapper.emitted('open-activity')).toHaveLength(1)
  })

  it('shows the unseen-activity dot only with unseen events and not while on the Activity page', () => {
    const unseen = mount(TitleBar, { props: { profileName: 'Triage', unseenActivity: 3 } })
    expect(unseen.find('[data-testid="titlebar-activity-unseen"]').exists()).toBe(true)

    const none = mount(TitleBar, { props: { profileName: 'Triage', unseenActivity: 0 } })
    expect(none.find('[data-testid="titlebar-activity-unseen"]').exists()).toBe(false)

    const active = mount(TitleBar, { props: { profileName: 'Triage', unseenActivity: 3, activityActive: true } })
    expect(active.find('[data-testid="titlebar-activity-unseen"]').exists()).toBe(false)
  })

  it('shows live jobs, opens the popover, and emits the selected command', async () => {
    const job = {
      id: 7,
      createdAt: 1,
      updatedAt: 2,
      status: 'done',
      label: 'Review PR',
      step: 'Completed',
      actionId: 'review',
      target: 'pr-1',
      commandId: 42,
    }
    const wrapper = mount(TitleBar, { props: { profileName: 'Triage', jobsActive: true, activeJobs: [job] } })
    const chip = wrapper.find('[data-testid="titlebar-jobs"]')
    expect(chip.exists()).toBe(true)
    expect(chip.text()).toContain('1 job')
    await chip.trigger('click')
    expect(wrapper.find('[data-testid="jobs-popover"]').exists()).toBe(true)
    await wrapper.find('[data-testid="job-open-run-7"]').trigger('click')
    expect(wrapper.emitted('open-job-run')).toEqual([[42]])

    await wrapper.setProps({ jobsActive: false })
    expect(wrapper.find('[data-testid="titlebar-jobs"]').exists()).toBe(false)
  })

  it('exposes enabled back and forward history controls', async () => {
    const wrapper = mount(TitleBar, { props: { profileName: 'Triage', canGoBack: true, canGoForward: true } })

    await wrapper.find('[data-testid="titlebar-back"]').trigger('click')
    await wrapper.find('[data-testid="titlebar-forward"]').trigger('click')

    expect(wrapper.emitted('back')).toHaveLength(1)
    expect(wrapper.emitted('forward')).toHaveLength(1)
  })

  it('hides the history and command-palette controls during onboarding', () => {
    const onboarding = mount(TitleBar, { props: {} })
    expect(onboarding.find('[data-testid="titlebar-back"]').exists()).toBe(false)
    expect(onboarding.find('[data-testid="titlebar-command-palette"]').exists()).toBe(false)

    const loaded = mount(TitleBar, { props: { profileName: 'Triage' } })
    expect(loaded.find('[data-testid="titlebar-command-palette"]').exists()).toBe(true)
  })

  it('opens the command palette from the launcher in the right cluster', async () => {
    const wrapper = mount(TitleBar, { props: { profileName: 'Triage' } })
    await wrapper.find('[data-testid="titlebar-command-palette"]').trigger('click')
    expect(wrapper.emitted('open-palette')).toHaveLength(1)
  })

  it('keeps the sidebar toggle mounted with a profile, disabling it when no sidebar is available', async () => {
    const disabled = mount(TitleBar, { props: { profileName: 'Triage' } })
    const disabledToggle = disabled.find('[data-testid="titlebar-toggle-sidebar"]')
    expect(disabledToggle.exists()).toBe(true)
    expect(disabledToggle.attributes('disabled')).toBeDefined()

    const expanded = mount(TitleBar, { props: { profileName: 'Triage', canToggleSidebar: true } })
    const toggle = expanded.find('[data-testid="titlebar-toggle-sidebar"]')
    expect(toggle.attributes('disabled')).toBeUndefined()
    expect(toggle.attributes('aria-label')).toBe('Hide sidebar')

    await toggle.trigger('click')
    expect(expanded.emitted('toggle-sidebar')).toHaveLength(1)

    const collapsed = mount(TitleBar, {
      props: { profileName: 'Triage', canToggleSidebar: true, sidebarCollapsed: true },
    })
    expect(collapsed.find('[data-testid="titlebar-toggle-sidebar"]').attributes('aria-label')).toBe('Show sidebar')
  })

  it('keeps the preview toggle mounted with a profile, disabling it outside the feed view', async () => {
    const disabled = mount(TitleBar, { props: { profileName: 'Triage' } })
    const disabledToggle = disabled.find('[data-testid="titlebar-toggle-preview"]')
    expect(disabledToggle.exists()).toBe(true)
    expect(disabledToggle.attributes('disabled')).toBeDefined()

    const expanded = mount(TitleBar, { props: { profileName: 'Triage', canTogglePreview: true } })
    const toggle = expanded.find('[data-testid="titlebar-toggle-preview"]')
    expect(toggle.attributes('disabled')).toBeUndefined()
    expect(toggle.attributes('aria-label')).toBe('Hide preview')

    await toggle.trigger('click')
    expect(expanded.emitted('toggle-preview')).toHaveLength(1)

    const collapsed = mount(TitleBar, {
      props: { profileName: 'Triage', canTogglePreview: true, previewCollapsed: true },
    })
    expect(collapsed.find('[data-testid="titlebar-toggle-preview"]').attributes('aria-label')).toBe('Show preview')
  })

  it('zooms on a double-click of the bar itself, but not on its controls', async () => {
    const wrapper = mount(TitleBar, { props: { profileName: 'Triage', canToggleSidebar: true } })

    await wrapper.find('header').trigger('dblclick')
    expect(wrapper.emitted('toggle-maximise')).toHaveLength(1)

    await wrapper.find('[data-testid="titlebar-command-palette"]').trigger('dblclick')
    expect(wrapper.emitted('toggle-maximise')).toHaveLength(1)
  })

  it('renders the update chip only when updateAvailable and emits open-update on click', async () => {
    const none = mount(TitleBar, { props: { profileName: 'Triage' } })
    expect(none.find('[data-testid="titlebar-update-chip"]').exists()).toBe(false)

    const wrapper = mount(TitleBar, { props: { profileName: 'Triage', updateAvailable: true, latestVersion: '1.5.0' } })
    const chip = wrapper.find('[data-testid="titlebar-update-chip"]')
    expect(chip.exists()).toBe(true)
    expect(chip.text()).toContain('1.5.0')

    await chip.trigger('click')
    expect(wrapper.emitted('open-update')).toHaveLength(1)
  })

  it('shows install progress and disables repeated update clicks', async () => {
    const wrapper = mount(TitleBar, {
      props: { updateAvailable: true, updateInstalling: true, latestVersion: '1.5.0' },
    })
    const chip = wrapper.get('[data-testid="titlebar-update-chip"]')

    expect(chip.attributes('disabled')).toBeDefined()
    expect(chip.text()).toContain('Installing…')
    await chip.trigger('click')
    expect(wrapper.emitted('open-update')).toBeUndefined()
  })

  it('shows the update chip during onboarding (no profile)', () => {
    const wrapper = mount(TitleBar, { props: { updateAvailable: true, latestVersion: '2.0.0' } })
    expect(wrapper.find('[data-testid="titlebar-update-chip"]').exists()).toBe(true)
  })

  it('renders the error chip only when errorCount > 0 and emits open-error-node on click', async () => {
    const none = mount(TitleBar, { props: { profileName: 'Triage', errorCount: 0 } })
    expect(none.find('[data-testid="titlebar-error-chip"]').exists()).toBe(false)

    const wrapper = mount(TitleBar, { props: { profileName: 'Triage', errorCount: 2 } })
    const chip = wrapper.find('[data-testid="titlebar-error-chip"]')
    expect(chip.exists()).toBe(true)
    expect(chip.text()).toContain('2 errors')

    await chip.trigger('click')
    expect(wrapper.emitted('open-error-node')).toHaveLength(1)
  })

  it('hides the tab strip during onboarding, when there is no profile', () => {
    const wrapper = mount(TitleBar, { props: { activeTab: 'inbox' } })
    expect(wrapper.find('[data-testid="titlebar-tabs"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="titlebar-mode-hub"]').exists()).toBe(false)
  })

  it('keeps the pinned tabs live and reports the selected one', async () => {
    const wrapper = mount(TitleBar, { props: { profileName: 'Triage', activeTab: 'inbox' } })
    const hub = wrapper.get('[data-testid="titlebar-mode-hub"]')
    const terminal = wrapper.get('[data-testid="titlebar-mode-terminal"]')

    expect(hub.attributes('aria-selected')).toBe('true')
    expect(terminal.attributes('aria-selected')).toBe('false')
    // Always clickable: an unavailable terminal explains itself inside the mode.
    expect(terminal.attributes('disabled')).toBeUndefined()
    // Pinned tabs never close.
    expect(wrapper.find('[data-testid="titlebar-mode-hub-close"]').exists()).toBe(false)

    await terminal.trigger('click')
    await wrapper.get('[data-testid="titlebar-mode-agents"]').trigger('click')
    expect(wrapper.emitted('activate-tab')).toEqual([['code'], ['chats']])

    await wrapper.setProps({ activeTab: 'chats' })
    expect(wrapper.get('[data-testid="titlebar-mode-agents"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-testid="titlebar-mode-hub"]').attributes('aria-selected')).toBe('false')
  })

  it('renders the global tabs after the pinned ones, selects, and closes them', async () => {
    const wrapper = mount(TitleBar, {
      props: { profileName: 'Triage', activeTab: 'tasks', tabs: ['drive', 'tasks'] },
    })
    expect(wrapper.get('[data-testid="titlebar-tab-tasks"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-testid="titlebar-mode-hub"]').attributes('aria-selected')).toBe('false')

    await wrapper.get('[data-testid="titlebar-tab-drive"]').trigger('click')
    expect(wrapper.emitted('activate-tab')).toEqual([['drive']])

    await wrapper.get('[data-testid="titlebar-tab-tasks-close"]').trigger('click')
    expect(wrapper.emitted('close-tab')).toEqual([['tasks']])
    // Closing must not also select the tab it sits on.
    expect(wrapper.emitted('activate-tab')).toHaveLength(1)
  })

  it('names a second copy of a page by its number', () => {
    const wrapper = mount(TitleBar, {
      props: { profileName: 'Triage', activeTab: 'tasks:2', tabs: ['tasks', 'tasks:2'] },
    })
    expect(wrapper.get('[data-testid="titlebar-tab-tasks"]').attributes('aria-label')).toBe('Tasks')
    expect(wrapper.get('[data-testid="titlebar-tab-tasks-2"]').attributes('aria-label')).toBe('Tasks 2')
    expect(wrapper.get('[data-testid="titlebar-tab-tasks-2"]').attributes('aria-selected')).toBe('true')
  })

  it('renames a Drive or Tasks tab from its menu, and resets a custom name', async () => {
    const wrapper = mount(TitleBar, {
      props: {
        profileName: 'Triage',
        activeTab: 'tasks:2',
        tabs: ['settings', 'tasks:2'],
        tabNames: { 'tasks:2': 'Release triage' },
      },
      attachTo: document.body,
    })
    const el = (id: string) => document.querySelector<HTMLElement>(`[data-testid="${id}"]`)
    const openMenu = async (tab: string) => {
      await wrapper.get(`[data-testid="${tab}-wrap"]`).trigger('contextmenu')
      await flushPromises()
    }
    const rename = async (name: string) => {
      await openMenu('titlebar-tab-tasks-2')
      el('titlebar-tab-menu-rename')!.click()
      await flushPromises()
      const input = el('titlebar-tab-rename-input') as HTMLInputElement
      input.value = name
      input.dispatchEvent(new Event('input'))
      await flushPromises()
      el('titlebar-tab-rename-save')!.click()
      await flushPromises()
    }
    expect(wrapper.get('[data-testid="titlebar-tab-tasks-2"]').attributes('aria-label')).toBe('Release triage')

    await openMenu('titlebar-tab-settings')
    expect(el('titlebar-tab-menu-close')).not.toBeNull()
    expect(el('titlebar-tab-menu-rename')).toBeNull()

    await openMenu('titlebar-tab-tasks-2')
    el('titlebar-tab-menu-reset-name')!.click()
    expect(wrapper.emitted('rename-tab')).toEqual([['tasks:2', '']])

    await openMenu('titlebar-tab-tasks-2')
    el('titlebar-tab-menu-rename')!.click()
    await flushPromises()
    expect((el('titlebar-tab-rename-input') as HTMLInputElement).value).toBe('Release triage')
    el('titlebar-tab-rename-cancel')!.click()
    await flushPromises()

    await rename('Bugs')
    expect(wrapper.emitted('rename-tab')?.at(-1)).toEqual(['tasks:2', 'Bugs'])
    await rename('Tasks 2')
    expect(wrapper.emitted('rename-tab')?.at(-1)).toEqual(['tasks:2', ''])
    wrapper.unmount()
  })

  it('closes a global tab on a middle click', async () => {
    const wrapper = mount(TitleBar, { props: { profileName: 'Triage', activeTab: 'inbox', tabs: ['drive'] } })
    await wrapper.get('[data-testid="titlebar-tab-drive-wrap"]').trigger('auxclick', { button: 1 })
    expect(wrapper.emitted('close-tab')).toEqual([['drive']])
  })

  it('adds a page from the + menu, marking the single pages already open', async () => {
    const wrapper = mount(TitleBar, {
      props: { profileName: 'Triage', activeTab: 'inbox', tabs: ['settings', 'drive'] },
      attachTo: document.body,
    })
    await wrapper.get('[data-testid="titlebar-add-tab"]').trigger('click')
    expect(wrapper.get('[data-testid="titlebar-add-tab-menu"]').text()).toContain('No applets yet')
    expect(wrapper.get('[data-testid="titlebar-add-tab-settings"]').attributes('aria-checked')).toBe('true')
    expect(wrapper.get('[data-testid="titlebar-add-tab-drive"]').attributes('aria-checked')).not.toBe('true')

    await wrapper.get('[data-testid="titlebar-add-tab-runs"]').trigger('click')
    expect(wrapper.emitted('activate-tab')).toEqual([['runs']])
    expect(wrapper.find('[data-testid="titlebar-add-tab-menu"]').exists()).toBe(false)

    await wrapper.get('[data-testid="titlebar-add-tab"]').trigger('click')
    await wrapper.get('[data-testid="titlebar-add-tab-drive"]').trigger('click')
    expect(wrapper.emitted('open-new-tab')).toEqual([['drive']])

    await wrapper.get('[data-testid="titlebar-add-tab"]').trigger('click')
    await wrapper.get('[data-testid="titlebar-add-tab-manage-applets"]').trigger('click')
    expect(wrapper.emitted('manage-applets')).toHaveLength(1)
    wrapper.unmount()
  })

  it('previews a dragged tab in its new place and commits that order on drop', async () => {
    const wrapper = mount(TitleBar, {
      props: { profileName: 'Triage', activeTab: 'inbox', tabs: ['drive', 'tasks', 'settings'] },
    })
    const tab = (id: string) => wrapper.get(`[data-testid="titlebar-tab-${id}-wrap"]`)
    const order = () =>
      wrapper
        .findAll('[data-testid$="-wrap"]')
        .map((el) => el.attributes('data-testid')?.replace(/^titlebar-tab-|-wrap$/g, ''))

    await tab('drive').trigger('dragstart', { dataTransfer: { setData: () => {} } })
    // jsdom rects are zero-sized, so any pointer lands on the after half.
    await tab('tasks').trigger('dragover', { clientX: 1 })
    expect(order()).toEqual(['tasks', 'drive', 'settings'])
    expect(wrapper.emitted('move-tab')).toBeUndefined()

    await wrapper.get('[data-testid="titlebar-global-tabs"]').trigger('drop')
    expect(wrapper.emitted('move-tab')).toEqual([['drive', 'settings']])
  })

  it('emits nothing for a drop that leaves the order as it was', async () => {
    const wrapper = mount(TitleBar, { props: { profileName: 'Triage', activeTab: 'inbox', tabs: ['drive', 'tasks'] } })
    await wrapper
      .get('[data-testid="titlebar-tab-drive-wrap"]')
      .trigger('dragstart', { dataTransfer: { setData: () => {} } })
    await wrapper.get('[data-testid="titlebar-tab-drive-wrap"]').trigger('dragover', { clientX: 1 })
    await wrapper.get('[data-testid="titlebar-global-tabs"]').trigger('drop')
    expect(wrapper.emitted('move-tab')).toBeUndefined()
  })

  it('closes a tab, or every other tab, from its context menu', async () => {
    const wrapper = mount(TitleBar, {
      props: { profileName: 'Triage', activeTab: 'inbox', tabs: ['drive', 'tasks', 'settings'] },
      attachTo: document.body,
    })
    const menu = () => document.querySelector('[data-testid="titlebar-tab-menu"]')
    await wrapper.get('[data-testid="titlebar-tab-tasks-wrap"]').trigger('contextmenu')
    ;(document.querySelector('[data-testid="titlebar-tab-menu-close"]') as HTMLElement).click()
    await wrapper.vm.$nextTick()
    expect(wrapper.emitted('close-tab')).toEqual([['tasks']])
    expect(menu()).toBeNull()

    await wrapper.get('[data-testid="titlebar-tab-tasks-wrap"]').trigger('contextmenu')
    ;(document.querySelector('[data-testid="titlebar-tab-menu-close-others"]') as HTMLElement).click()
    expect(wrapper.emitted('close-tab')?.slice(1)).toEqual([['drive'], ['settings']])
    wrapper.unmount()
  })
})
