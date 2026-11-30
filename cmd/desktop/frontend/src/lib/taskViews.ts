import type { TaskItem } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import { TASK_STATUSES, type TaskStatus } from './tasksPresentation'

export type TaskCondition =
  | { field: 'tag'; op: 'any' | 'all' | 'none'; values: readonly string[] }
  | { field: 'status'; op: 'any' | 'none'; values: readonly TaskStatus[] }
  | { field: 'assignee'; op: 'is'; value: 'assigned' | 'unassigned' }
  | { field: 'type'; op: 'is'; value: 'epic' | 'task' }
  | { field: 'blocked'; op: 'is'; value: 'yes' | 'no' }

export interface TaskViewFilter {
  match: 'all' | 'any'
  /** Free text matched against title and ID. It narrows the conditions whatever `match` is. */
  search: string
  conditions: readonly TaskCondition[]
}

export interface SavedTaskView {
  id: string
  name: string
  filter: TaskViewFilter
}

export const ALL_TASKS_VIEW_ID = 'all'

export function emptyTaskViewFilter(): TaskViewFilter {
  return { match: 'all', search: '', conditions: [] }
}

/** The views every install has. They lead the switcher and cannot be edited in place, renamed, or deleted. */
export const BUILT_IN_TASK_VIEWS: readonly SavedTaskView[] = [
  { id: ALL_TASKS_VIEW_ID, name: 'All tasks', filter: emptyTaskViewFilter() },
]

export function isBuiltInTaskView(id: string): boolean {
  return BUILT_IN_TASK_VIEWS.some((view) => view.id === id)
}

function matchesCondition(item: TaskItem, condition: TaskCondition): boolean {
  switch (condition.field) {
    case 'tag': {
      if (!condition.values.length) return true
      const tags = new Set((item.tags ?? []).map((tag) => tag.toLowerCase()))
      const wanted = condition.values.map((tag) => tag.toLowerCase())
      if (condition.op === 'all') return wanted.every((tag) => tags.has(tag))
      const hit = wanted.some((tag) => tags.has(tag))
      return condition.op === 'any' ? hit : !hit
    }
    case 'status': {
      if (!condition.values.length) return true
      const hit = (condition.values as readonly string[]).includes(item.status)
      return condition.op === 'any' ? hit : !hit
    }
    case 'assignee':
      return (item.sessionId !== '') === (condition.value === 'assigned')
    case 'type':
      return item.type === condition.value
    case 'blocked':
      return item.blocked === (condition.value === 'yes')
    default:
      // A field a newer build wrote: pass it rather than hide tasks for a rule this build cannot read.
      return true
  }
}

export function matchesTaskSearch(item: TaskItem, search: string): boolean {
  const query = search.trim().toLowerCase()
  return query === '' || item.title.toLowerCase().includes(query) || item.id.toLowerCase().includes(query)
}

/** Whether a task passes the view's conditions and search. An empty filter passes everything. */
export function matchesTaskView(item: TaskItem, filter: TaskViewFilter): boolean {
  if (!matchesTaskSearch(item, filter.search)) return false
  if (!filter.conditions.length) return true
  const test = (condition: TaskCondition) => matchesCondition(item, condition)
  return filter.match === 'all' ? filter.conditions.every(test) : filter.conditions.some(test)
}

// structuredClone throws on the reactive proxies a stored filter arrives in.
export function cloneTaskViewFilter(filter: TaskViewFilter): TaskViewFilter {
  return JSON.parse(JSON.stringify(filter)) as TaskViewFilter
}

export function sameTaskViewFilter(a: TaskViewFilter, b: TaskViewFilter): boolean {
  return JSON.stringify(a) === JSON.stringify(b)
}

/**
 * A condition as a GitHub-style search qualifier (`tag:orchestrator`,
 * `is:assigned`, `-status:done`), which is what a chip shows and what
 * parseTaskQuery reads back.
 */
export function taskConditionQualifier(condition: TaskCondition): string {
  switch (condition.field) {
    case 'tag': {
      const values = condition.values.join(condition.op === 'all' ? '+' : ',') || '…'
      return `${condition.op === 'none' ? '-' : ''}tag:${values}`
    }
    case 'status':
      return `${condition.op === 'none' ? '-' : ''}status:${condition.values.join(',') || '…'}`
    case 'assignee':
      return `is:${condition.value}`
    case 'type':
      return `type:${condition.value}`
    case 'blocked':
      return `${condition.value === 'no' ? '-' : ''}is:blocked`
    default: {
      const unknown = condition as { field: string; op: string }
      return `${unknown.field}:${unknown.op}?`
    }
  }
}

const STATUS_LABELS: Record<TaskStatus, string> = {
  open: 'Open',
  in_progress: 'In progress',
  done: 'Done',
  cancelled: 'Cancelled',
}

export function taskStatusLabel(status: TaskStatus): string {
  return STATUS_LABELS[status]
}

/** A plain-words reading of a condition, for a chip's tooltip. */
export function describeTaskCondition(condition: TaskCondition): string {
  switch (condition.field) {
    case 'tag': {
      const op = { any: 'is any of', all: 'has all of', none: 'is none of' }[condition.op]
      return `Tag ${op} ${condition.values.join(', ') || '…'}`
    }
    case 'status': {
      const values = condition.values.map(taskStatusLabel).join(', ') || '…'
      return `Status ${condition.op === 'any' ? 'is' : 'is not'} ${values}`
    }
    case 'assignee':
      return condition.value === 'assigned' ? 'Assigned to an agent' : 'Not assigned to an agent'
    case 'type':
      return `Type is ${condition.value}`
    case 'blocked':
      return condition.value === 'yes' ? 'Blocked' : 'Not blocked'
    default: {
      const unknown = condition as { field: string; op: string }
      return `${unknown.field} ${unknown.op} (unsupported)`
    }
  }
}

function isTaskStatus(value: string): value is TaskStatus {
  return (TASK_STATUSES as readonly string[]).includes(value)
}

function parseQualifier(negated: boolean, key: string, value: string): TaskCondition | null {
  switch (key) {
    case 'tag': {
      const all = !negated && value.includes('+')
      const values = value.split(all ? '+' : /[,+]/).filter(Boolean)
      if (!values.length) return null
      return { field: 'tag', op: negated ? 'none' : all ? 'all' : 'any', values }
    }
    case 'status': {
      const values = value.split(',').filter(Boolean)
      if (!values.length || !values.every(isTaskStatus)) return null
      return { field: 'status', op: negated ? 'none' : 'any', values }
    }
    case 'type':
      if (negated || (value !== 'epic' && value !== 'task')) return null
      return { field: 'type', op: 'is', value }
    case 'is':
      if (value === 'blocked') return { field: 'blocked', op: 'is', value: negated ? 'no' : 'yes' }
      if (value === 'assigned' || value === 'unassigned') {
        const assigned = (value === 'assigned') !== negated
        return { field: 'assignee', op: 'is', value: assigned ? 'assigned' : 'unassigned' }
      }
      return null
    default:
      return null
  }
}

const QUALIFIER = /^(-?)([a-z]+):(\S+)$/i

/**
 * Splits typed text into the qualifiers it names and the words left over. A
 * token that looks like a qualifier but is not one this build reads stays in
 * the text, so nothing typed is lost.
 */
export function parseTaskQuery(text: string): { conditions: TaskCondition[]; search: string } {
  const conditions: TaskCondition[] = []
  const words: string[] = []
  for (const token of text.trim().split(/\s+/).filter(Boolean)) {
    const match = QUALIFIER.exec(token)
    const condition = match ? parseQualifier(match[1] === '-', match[2].toLowerCase(), match[3]) : null
    if (condition) conditions.push(condition)
    else words.push(token)
  }
  return { conditions, search: words.join(' ') }
}
