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
    expect(views.basisView.value?.id).toBe('orch')

    views.setQuery(' tag:orchestrator ')
    expect(views.activeView.value?.id).toBe('orch')
  })

  it('does not call an edited All tasks query All tasks', async () => {
    const views = useTaskViews()
    await flushPromises()
    views.toggle('tag', 'orchestrator')
    expect(views.query.value).toBe('tag:orchestrator')
    expect(views.activeView.value).toBeNull()
    views.revert()
    expect(views.query.value).toBe('')
  })

  it('saves a query as a new view, and saves edits back to it', async () => {
    const views = useTaskViews()
    await flushPromises()
    views.setQuery('tag:orchestrator is:assigned  parser')
    views.saveAs('Orchestrator')
    await flushPromises()
    expect(mocks.SetTaskViews).toHaveBeenLastCalledWith([
      expect.objectContaining({ name: 'Orchestrator', query: 'tag:orchestrator is:assigned parser' }),
    ])
    expect(views.activeView.value?.name).toBe('Orchestrator')

    views.toggle('blocked', 'yes')
    views.save()
    expect(views.activeView.value?.query).toBe('tag:orchestrator is:assigned is:blocked parser')
  })

  it('falls back to All tasks as the basis when the basis view is deleted', async () => {
    mocks.TaskViews.mockResolvedValue([{ id: 'a', name: 'A', query: 'is:blocked' }])
    const views = useTaskViews()
    await flushPromises()
    views.select('a')
    views.replace([])
    await flushPromises()
    expect(views.basisView.value?.id).toBe(ALL_TASKS_VIEW_ID)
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
