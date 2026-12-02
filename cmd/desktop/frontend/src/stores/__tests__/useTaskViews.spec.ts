import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ALL_TASKS_VIEW_ID } from '../../lib/taskViews'
import { forgetTaskViews, useTaskViews } from '../useTaskViews'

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
  it('starts on All tasks with an empty query', async () => {
    const views = useTaskViews()
    await flushPromises()
    expect(views.activeView.value?.id).toBe(ALL_TASKS_VIEW_ID)
    expect(views.edited.value).toBe(false)
  })

  it('names a view active only while the query is exactly its query', async () => {
    mocks.TaskViews.mockResolvedValue([{ id: 'orch', name: 'Orchestrator', query: 'tag:orchestrator' }])
    const views = useTaskViews()
    await flushPromises()

    views.select('orch')
    expect(views.query.value).toBe('tag:orchestrator')
    expect(views.activeView.value?.id).toBe('orch')

    views.setQuery('tag:orchestrator  is:assigned')
    expect(views.activeView.value).toBeNull()
    expect(views.edited.value).toBe(true)

    views.setQuery(' tag:orchestrator ')
    expect(views.activeView.value?.id).toBe('orch')
  })

  it('does not call an edited All tasks query All tasks', async () => {
    const views = useTaskViews()
    await flushPromises()
    views.toggle('tag', 'orchestrator')
    expect(views.query.value).toBe('tag:orchestrator')
    expect(views.activeView.value).toBeNull()
    views.select(ALL_TASKS_VIEW_ID)
    expect(views.query.value).toBe('')
  })

  it('saves a query as a new view, which is then the active view', async () => {
    const views = useTaskViews()
    await flushPromises()
    views.setQuery('tag:orchestrator is:assigned  parser')
    views.saveAs('Orchestrator')
    await flushPromises()
    expect(mocks.SetTaskViews).toHaveBeenLastCalledWith([
      expect.objectContaining({ name: 'Orchestrator', query: 'tag:orchestrator is:assigned parser' }),
    ])
    expect(views.activeView.value?.name).toBe('Orchestrator')
    expect(views.edited.value).toBe(false)
  })
})

describe('useTaskViews.replace', () => {
  it('writes renames, order, and deletes in one save', async () => {
    mocks.TaskViews.mockResolvedValue([
      { id: 'a', name: 'A', query: 'is:blocked' },
      { id: 'b', name: 'B', query: 'tag:x' },
    ])
    const views = useTaskViews()
    await flushPromises()
    views.replace([{ id: 'b', name: 'Bee', query: 'tag:x' }])
    await flushPromises()
    expect(mocks.SetTaskViews).toHaveBeenLastCalledWith([{ id: 'b', name: 'Bee', query: 'tag:x' }])
    expect(views.views.value.map((view) => view.name)).toEqual(['Bee'])
  })
})

describe('useTaskViews per Tasks tab', () => {
  it('keeps a query per tab and shares the saved views', async () => {
    mocks.TaskViews.mockResolvedValue([{ id: 'a', name: 'A', query: 'is:blocked' }])
    const first = useTaskViews()
    const second = useTaskViews('tasks:2')
    await flushPromises()

    first.setQuery('tag:x')
    second.select('a')
    await flushPromises()
    expect(first.query.value).toBe('tag:x')
    expect(second.query.value).toBe('is:blocked')
    expect(localStorage.getItem('hive.tasks.query')).toBe('tag:x')
    expect(localStorage.getItem('hive.tasks.query@2')).toBe('is:blocked')

    second.saveAs('Mine')
    expect(first.views.value.map((view) => view.name)).toEqual(['A', 'Mine'])
    expect(mocks.TaskViews).toHaveBeenCalledOnce()
  })

  it('forgets a closed tab and its stored query', async () => {
    useTaskViews('tasks:2').setQuery('tag:x')
    await flushPromises()
    expect(localStorage.getItem('hive.tasks.query@2')).toBe('tag:x')
    forgetTaskViews('tasks:2')
    expect(localStorage.getItem('hive.tasks.query@2')).toBeNull()
    expect(useTaskViews('tasks:2').query.value).toBe('')
  })
})
