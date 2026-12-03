import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useAssignedTasks } from '../useAssignedTasks'

const mocks = vi.hoisted(() => ({ AssignedTasks: vi.fn(), On: vi.fn() }))
vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/tasksservice', () => ({
  AssignedTasks: mocks.AssignedTasks,
}))
vi.mock('@wailsio/runtime', () => ({ Events: { On: mocks.On } }))

function task(id: string, sessionId: string) {
  return { id, sessionId, repoKey: 'acme/repo', title: id, status: 'open' }
}

describe('useAssignedTasks', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.On.mockReturnValue(() => {})
    mocks.AssignedTasks.mockResolvedValue([])
  })

  it("groups each session's tasks in the order they were listed", async () => {
    mocks.AssignedTasks.mockResolvedValue([task('a', 's1'), task('b', 's2'), task('c', 's1')])
    const store = useAssignedTasks()
    await flushPromises()

    expect(store.tasksOf('s1').map((item) => item.id)).toEqual(['a', 'c'])
    expect(store.tasksOf('s2').map((item) => item.id)).toEqual(['b'])
    expect(store.tasksOf('nobody')).toEqual([])
  })

  it('reloads on tasks:updated', async () => {
    const store = useAssignedTasks()
    await flushPromises()
    expect(store.tasksOf('s1')).toEqual([])

    mocks.AssignedTasks.mockResolvedValue([task('a', 's1')])
    const [, handler] = mocks.On.mock.calls.find(([name]) => name === 'tasks:updated') as [string, () => void]
    handler()
    await flushPromises()

    expect(store.tasksOf('s1').map((item) => item.id)).toEqual(['a'])
  })

  it('keeps the last list and reports an error when a reload fails', async () => {
    mocks.AssignedTasks.mockResolvedValue([task('a', 's1')])
    const store = useAssignedTasks()
    await flushPromises()

    mocks.AssignedTasks.mockRejectedValue(new Error('db locked'))
    await store.reload()

    expect(store.tasksOf('s1')).toHaveLength(1)
    expect(store.error.value).toBe('db locked')
  })
})
