import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ALL_TASKS_VIEW_ID } from '../../lib/taskViews'
import { useTaskViews } from '../useTaskViews'

const mocks = vi.hoisted(() => ({
  TaskViews: vi.fn(),
  SetTaskViews: vi.fn(),
}))

vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/settingsservice', () => ({
  TaskViews: mocks.TaskViews,
  SetTaskViews: mocks.SetTaskViews,
}))

beforeEach(() => {
  mocks.TaskViews.mockResolvedValue([])
  mocks.SetTaskViews.mockResolvedValue(undefined)
})

afterEach(() => {
  localStorage.clear()
  vi.clearAllMocks()
})

describe('useTaskViews', () => {
  it('hydrates a saved view, its search included, and keeps the restored view', async () => {
    localStorage.setItem('hive.tasks.active-view', 'orch')
    mocks.TaskViews.mockResolvedValue([
      {
        id: 'orch',
        name: 'Orchestrator',
        filter: { match: 'all', search: 'auth', conditions: [{ field: 'tag', op: 'any' }] },
      },
    ])
    const views = useTaskViews()
    await flushPromises()
    expect(views.activeViewId.value).toBe('orch')
    expect(views.draft.value).toEqual({
      match: 'all',
      search: 'auth',
      conditions: [{ field: 'tag', op: 'any', values: [] }],
    })
    expect(views.dirty.value).toBe(false)
  })

  it('starts on All tasks, and a search alone makes the view dirty', async () => {
    const views = useTaskViews()
    await flushPromises()
    expect(views.activeViewId.value).toBe(ALL_TASKS_VIEW_ID)
    expect(views.dirty.value).toBe(false)
    views.setSearch('parser')
    expect(views.dirty.value).toBe(true)
  })

  it('saves a search with its conditions and writes it to settings', async () => {
    const views = useTaskViews()
    await flushPromises()
    views.applyQuery('tag:orchestrator is:assigned parser')
    expect(views.draft.value.search).toBe('parser')

    views.saveAs('Orchestrator')
    await flushPromises()
    expect(views.activeView.value?.name).toBe('Orchestrator')
    expect(views.dirty.value).toBe(false)
    expect(mocks.SetTaskViews).toHaveBeenLastCalledWith([
      expect.objectContaining({
        name: 'Orchestrator',
        filter: {
          match: 'all',
          search: 'parser',
          conditions: [
            { field: 'tag', op: 'any', values: ['orchestrator'] },
            { field: 'assignee', op: 'is', value: 'assigned' },
          ],
        },
      }),
    ])
  })

  it('adds typed qualifiers to the chips already there', async () => {
    const views = useTaskViews()
    await flushPromises()
    views.addCondition({ field: 'type', op: 'is', value: 'task' })
    views.applyQuery('-is:blocked')
    expect(views.draft.value.conditions).toEqual([
      { field: 'type', op: 'is', value: 'task' },
      { field: 'blocked', op: 'is', value: 'no' },
    ])
  })

  it('resets, saves in place, and falls back to All when the active view is deleted', async () => {
    const views = useTaskViews()
    await flushPromises()
    views.setSearch('a')
    views.saveAs('A')
    const id = views.activeViewId.value

    views.setSearch('b')
    views.reset()
    expect(views.draft.value.search).toBe('a')

    views.setSearch('b')
    views.save()
    expect(views.activeView.value?.filter.search).toBe('b')

    views.remove(id)
    await flushPromises()
    expect(views.activeViewId.value).toBe(ALL_TASKS_VIEW_ID)
    expect(views.draft.value.search).toBe('')
  })
})
