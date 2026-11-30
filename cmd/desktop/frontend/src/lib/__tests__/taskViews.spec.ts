import { describe, expect, it } from 'vitest'
import type { TaskItem } from '../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import { buildTaskTree } from '../tasksPresentation'
import {
  highlightTaskQuery,
  matchesTaskQuery,
  parseTaskQuery,
  queryHasValue,
  setQueryRepo,
  taskConditionQualifier,
  toggleQueryValue,
  type TaskCondition,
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

function matches(item: TaskItem, query: string): boolean {
  return matchesTaskQuery(item, parseTaskQuery(query))
}

describe('parseTaskQuery', () => {
  it('splits qualifiers from the words, and reads repo: apart from the conditions', () => {
    expect(parseTaskQuery('tag:orchestrator  is:assigned fix repo:acme/api parser')).toEqual({
      conditions: [
        { field: 'tag', op: 'any', values: ['orchestrator'] },
        { field: 'assignee', op: 'is', value: 'assigned' },
      ],
      search: 'fix parser',
      repo: 'acme/api',
    })
  })

  it('reads negation, lists, and all-of tags', () => {
    expect(
      parseTaskQuery('-tag:wip tag:a+b status:open,in_progress -status:done -is:blocked type:epic -is:assigned')
        .conditions,
    ).toEqual([
      { field: 'tag', op: 'none', values: ['wip'] },
      { field: 'tag', op: 'all', values: ['a', 'b'] },
      { field: 'status', op: 'any', values: ['open', 'in_progress'] },
      { field: 'status', op: 'none', values: ['done'] },
      { field: 'blocked', op: 'is', value: 'no' },
      { field: 'type', op: 'is', value: 'epic' },
      { field: 'assignee', op: 'is', value: 'unassigned' },
    ])
  })

  it('keeps a token it cannot read as a word', () => {
    expect(parseTaskQuery('status:later owner:me -repo:x http://x')).toEqual({
      conditions: [],
      search: 'status:later owner:me -repo:x http://x',
      repo: null,
    })
  })

  it('reads back every qualifier it writes', () => {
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

describe('matchesTaskQuery', () => {
  const orchestrator = task({ id: 'a', tags: ['Orchestrator'], sessionId: 's1', status: 'in_progress' })
  const plain = task({ id: 'b', title: 'Fix parser', blocked: true })

  it('passes everything with an empty query', () => {
    expect(matches(orchestrator, '')).toBe(true)
    expect(matches(plain, '  ')).toBe(true)
  })

  it('matches tags without regard to case, and their negation', () => {
    expect(matches(orchestrator, 'tag:orchestrator')).toBe(true)
    expect(matches(plain, 'tag:orchestrator')).toBe(false)
    expect(matches(plain, '-tag:orchestrator')).toBe(true)
  })

  it('matches an assigned agent session', () => {
    expect(matches(orchestrator, 'is:assigned')).toBe(true)
    expect(matches(plain, 'is:assigned')).toBe(false)
    expect(matches(plain, 'is:unassigned')).toBe(true)
  })

  it('matches status, type, and blocked', () => {
    expect(matches(orchestrator, 'status:in_progress')).toBe(true)
    expect(matches(orchestrator, '-status:in_progress')).toBe(false)
    expect(matches(plain, 'type:epic')).toBe(false)
    expect(matches(plain, 'is:blocked')).toBe(true)
  })

  it('needs every qualifier and the words', () => {
    expect(matches(plain, 'is:blocked tag:orchestrator')).toBe(false)
    expect(matches(plain, 'is:blocked PARSER')).toBe(true)
    expect(matches(plain, 'is:blocked nothing')).toBe(false)
  })

  it('keeps the epic of a matching task visible in the tree', () => {
    const items = [
      task({ id: 'e1', type: 'epic' }),
      task({ id: 't1', parentId: 'e1', epicId: 'e1', tags: ['orchestrator'] }),
      task({ id: 't2', parentId: 'e1', epicId: 'e1' }),
    ]
    const query = parseTaskQuery('tag:orchestrator')
    const [epic] = buildTaskTree(items, 'all', '', (item) => matchesTaskQuery(item, query))
    expect(epic.visible).toBe(true)
    expect(epic.children.map((child) => [child.item.id, child.visible])).toEqual([
      ['t1', true],
      ['t2', false],
    ])
  })
})

describe('toggleQueryValue', () => {
  it('adds a qualifier after the last one, ahead of the typed words', () => {
    expect(toggleQueryValue('is:blocked parser', 'tag', 'api')).toBe('is:blocked tag:api parser')
    expect(toggleQueryValue('parser', 'tag', 'api')).toBe('tag:api parser')
  })

  it('adds a second value to an any-of qualifier and takes a checked one out', () => {
    expect(toggleQueryValue('tag:api', 'tag', 'web')).toBe('tag:api,web')
    expect(toggleQueryValue('tag:api,web', 'tag', 'API')).toBe('tag:web')
    expect(toggleQueryValue('tag:api parser', 'tag', 'api')).toBe('parser')
    expect(toggleQueryValue('status:open', 'status', 'done')).toBe('status:open,done')
  })

  it('replaces the value of a one-value field, and clears it when picked again', () => {
    expect(toggleQueryValue('is:assigned', 'assignee', 'unassigned')).toBe('is:unassigned')
    expect(toggleQueryValue('is:assigned', 'assignee', 'assigned')).toBe('')
    expect(toggleQueryValue('type:epic x', 'type', 'task')).toBe('type:task x')
    expect(toggleQueryValue('is:blocked', 'blocked', 'no')).toBe('-is:blocked')
  })

  it('sets, replaces, and clears the repository', () => {
    expect(toggleQueryValue('tag:a', 'repo', 'acme/api')).toBe('tag:a repo:acme/api')
    expect(toggleQueryValue('repo:acme/api tag:a', 'repo', 'acme/web')).toBe('tag:a repo:acme/web')
    expect(toggleQueryValue('repo:acme/api tag:a', 'repo', 'acme/api')).toBe('tag:a')
    expect(toggleQueryValue('repo:acme/api', 'repo', '')).toBe('')
    expect(setQueryRepo('tag:a x', 'acme/api')).toBe('tag:a repo:acme/api x')
    expect(setQueryRepo('repo:acme/api x', '')).toBe('x')
  })

  it('reports checked values for the menu', () => {
    const query = parseTaskQuery('tag:orchestrator,api -tag:wip status:open is:assigned repo:acme/api')
    expect(queryHasValue(query, 'tag', 'Orchestrator')).toBe(true)
    expect(queryHasValue(query, 'tag', 'wip')).toBe(false)
    expect(queryHasValue(query, 'status', 'open')).toBe(true)
    expect(queryHasValue(query, 'assignee', 'assigned')).toBe(true)
    expect(queryHasValue(query, 'repo', 'acme/api')).toBe(true)
    expect(queryHasValue(parseTaskQuery(''), 'repo', '')).toBe(true)
  })
})

describe('highlightTaskQuery', () => {
  it('cuts a query into runs that join back to the input', () => {
    const text = ' -tag:wip  owner:me parser '
    const segments = highlightTaskQuery(text)
    expect(segments.map((s) => s.text).join('')).toBe(text)
    expect(segments.filter((s) => s.kind !== 'space')).toEqual([
      { text: '-tag:', kind: 'key' },
      { text: 'wip', kind: 'value' },
      { text: 'owner:me', kind: 'unknown' },
      { text: 'parser', kind: 'word' },
    ])
  })
})
