import { describe, expect, it } from 'vitest'
import type { TaskItem } from '../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import { buildTaskTree } from '../tasksPresentation'
import {
  emptyTaskViewFilter,
  matchesTaskView,
  parseTaskQuery,
  taskConditionQualifier,
  type TaskCondition,
  type TaskViewFilter,
} from '../taskViews'

function task(partial: Partial<TaskItem> & { id: string }): TaskItem {
  return {
    repoKey: 'acme/site',
    epicId: '',
    parentId: '',
    sessionId: '',
    title: partial.id,
    type: 'task',
    status: 'open',
    tags: [],
    blocked: false,
    depth: 0,
    createdAt: '2026-08-01T00:00:00.000Z',
    updatedAt: '2026-08-01T00:00:00.000Z',
    ...partial,
  }
}

function filter(conditions: TaskCondition[], extra: Partial<TaskViewFilter> = {}): TaskViewFilter {
  return { ...emptyTaskViewFilter(), conditions, ...extra }
}

describe('matchesTaskView', () => {
  const orchestrator = task({ id: 'a', tags: ['Orchestrator'], sessionId: 's1', status: 'in_progress' })
  const plain = task({ id: 'b', title: 'Fix parser', blocked: true })

  it('passes everything with an empty filter', () => {
    expect(matchesTaskView(orchestrator, emptyTaskViewFilter())).toBe(true)
    expect(matchesTaskView(plain, emptyTaskViewFilter())).toBe(true)
  })

  it('matches tags without regard to case', () => {
    const view = filter([{ field: 'tag', op: 'any', values: ['orchestrator'] }])
    expect(matchesTaskView(orchestrator, view)).toBe(true)
    expect(matchesTaskView(plain, view)).toBe(false)
    const none = filter([{ field: 'tag', op: 'none', values: ['orchestrator'] }])
    expect(matchesTaskView(plain, none)).toBe(true)
  })

  it('matches on an assigned agent session', () => {
    const assigned = filter([{ field: 'assignee', op: 'is', value: 'assigned' }])
    expect(matchesTaskView(orchestrator, assigned)).toBe(true)
    expect(matchesTaskView(plain, assigned)).toBe(false)
    const unassigned = filter([{ field: 'assignee', op: 'is', value: 'unassigned' }])
    expect(matchesTaskView(plain, unassigned)).toBe(true)
  })

  it('matches status, type, and blocked', () => {
    expect(matchesTaskView(orchestrator, filter([{ field: 'status', op: 'any', values: ['in_progress'] }]))).toBe(true)
    expect(matchesTaskView(orchestrator, filter([{ field: 'status', op: 'none', values: ['in_progress'] }]))).toBe(
      false,
    )
    expect(matchesTaskView(plain, filter([{ field: 'type', op: 'is', value: 'epic' }]))).toBe(false)
    expect(matchesTaskView(plain, filter([{ field: 'blocked', op: 'is', value: 'yes' }]))).toBe(true)
  })

  it('combines conditions by match, and the search narrows either way', () => {
    const conditions: TaskCondition[] = [
      { field: 'tag', op: 'any', values: ['orchestrator'] },
      { field: 'blocked', op: 'is', value: 'yes' },
    ]
    expect(matchesTaskView(plain, filter(conditions))).toBe(false)
    expect(matchesTaskView(plain, filter(conditions, { match: 'any' }))).toBe(true)
    expect(matchesTaskView(plain, filter(conditions, { match: 'any', search: 'nothing' }))).toBe(false)
    expect(matchesTaskView(plain, filter([], { search: 'PARSER' }))).toBe(true)
  })

  it('passes a condition field this build does not know', () => {
    const unknown = { field: 'priority', op: 'is', value: 'high' } as unknown as TaskCondition
    expect(matchesTaskView(plain, filter([unknown]))).toBe(true)
  })

  it('keeps the epic of a matching task visible in the tree', () => {
    const items = [
      task({ id: 'e1', type: 'epic' }),
      task({ id: 't1', parentId: 'e1', epicId: 'e1', tags: ['orchestrator'] }),
      task({ id: 't2', parentId: 'e1', epicId: 'e1' }),
    ]
    const view = filter([{ field: 'tag', op: 'any', values: ['orchestrator'] }])
    const [epic] = buildTaskTree(items, 'all', '', (item) => matchesTaskView(item, view))
    expect(epic.visible).toBe(true)
    expect(epic.children.map((child) => [child.item.id, child.visible])).toEqual([
      ['t1', true],
      ['t2', false],
    ])
  })
})

describe('parseTaskQuery', () => {
  it('turns qualifiers into conditions and keeps the other words as the search', () => {
    expect(parseTaskQuery('tag:orchestrator  is:assigned fix parser')).toEqual({
      conditions: [
        { field: 'tag', op: 'any', values: ['orchestrator'] },
        { field: 'assignee', op: 'is', value: 'assigned' },
      ],
      search: 'fix parser',
    })
  })

  it('reads negation, lists, and all-of tags', () => {
    expect(
      parseTaskQuery('-tag:wip tag:a+b status:open,in_progress -status:done -is:blocked type:epic').conditions,
    ).toEqual([
      { field: 'tag', op: 'none', values: ['wip'] },
      { field: 'tag', op: 'all', values: ['a', 'b'] },
      { field: 'status', op: 'any', values: ['open', 'in_progress'] },
      { field: 'status', op: 'none', values: ['done'] },
      { field: 'blocked', op: 'is', value: 'no' },
      { field: 'type', op: 'is', value: 'epic' },
    ])
    expect(parseTaskQuery('-is:assigned').conditions).toEqual([{ field: 'assignee', op: 'is', value: 'unassigned' }])
  })

  it('leaves a token it cannot read in the search', () => {
    expect(parseTaskQuery('status:later owner:me http://x')).toEqual({
      conditions: [],
      search: 'status:later owner:me http://x',
    })
  })

  it('reads back every qualifier a chip shows', () => {
    const conditions: TaskCondition[] = [
      { field: 'tag', op: 'any', values: ['a', 'b'] },
      { field: 'tag', op: 'all', values: ['a', 'b'] },
      { field: 'tag', op: 'none', values: ['a'] },
      { field: 'status', op: 'none', values: ['done', 'cancelled'] },
      { field: 'assignee', op: 'is', value: 'unassigned' },
      { field: 'type', op: 'is', value: 'task' },
      { field: 'blocked', op: 'is', value: 'yes' },
    ]
    for (const condition of conditions) {
      expect(parseTaskQuery(taskConditionQualifier(condition)).conditions).toEqual([condition])
    }
  })
})
