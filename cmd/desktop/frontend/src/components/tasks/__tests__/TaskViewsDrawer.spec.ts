import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useTaskViews } from '../../../stores/useTaskViews'
import TaskViewsDrawer from '../TaskViewsDrawer.vue'

const mocks = vi.hoisted(() => ({
  TaskViews: vi.fn(),
  SetTaskViews: vi.fn(),
}))

vi.mock('../../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/settingsservice', () => ({
  TaskViews: mocks.TaskViews,
  SetTaskViews: mocks.SetTaskViews,
}))

beforeEach(() => {
  mocks.TaskViews.mockResolvedValue([
    { id: 'a', name: 'Orchestrator', query: 'tag:orchestrator' },
    { id: 'b', name: 'Blocked', query: 'is:blocked' },
  ])
  mocks.SetTaskViews.mockResolvedValue(undefined)
})

afterEach(() => {
  localStorage.clear()
  vi.clearAllMocks()
})

async function mountDrawer() {
  useTaskViews()
  await flushPromises()
  const wrapper = mount(TaskViewsDrawer, { attachTo: document.body, global: { stubs: { teleport: true } } })
  await flushPromises()
  return wrapper
}

describe('TaskViewsDrawer', () => {
  it('keeps renames and deletes in a draft until Save', async () => {
    const wrapper = await mountDrawer()
    expect(wrapper.get('[data-testid="tasks-views-drawer-save"]').attributes('disabled')).toBeDefined()

    await wrapper.findAll('[data-testid="tasks-views-drawer-name"]')[0].setValue('Orch')
    await wrapper.findAll('[data-testid="tasks-views-drawer-delete"]')[1].trigger('click')
    expect(mocks.SetTaskViews).not.toHaveBeenCalled()

    await wrapper.get('[data-testid="tasks-views-drawer-save"]').trigger('click')
    await flushPromises()
    expect(mocks.SetTaskViews).toHaveBeenLastCalledWith([{ id: 'a', name: 'Orch', query: 'tag:orchestrator' }])
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('drops the draft on Cancel', async () => {
    const wrapper = await mountDrawer()
    await wrapper.findAll('[data-testid="tasks-views-drawer-name"]')[0].setValue('Orch')
    await wrapper.get('[data-testid="tasks-views-drawer-cancel"]').trigger('click')
    expect(mocks.SetTaskViews).not.toHaveBeenCalled()
    expect(useTaskViews().views.value[0].name).toBe('Orchestrator')
    wrapper.unmount()
  })

  it('refuses a view with no name', async () => {
    const wrapper = await mountDrawer()
    await wrapper.findAll('[data-testid="tasks-views-drawer-name"]')[0].setValue('  ')
    await wrapper.get('[data-testid="tasks-views-drawer-save"]').trigger('click')
    expect(mocks.SetTaskViews).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('Every view needs a name.')
    wrapper.unmount()
  })
})
