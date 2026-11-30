import type { TaskItem } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import { TASK_STATUSES, type TaskStatus } from './tasksPresentation'

// The Tasks search box holds the whole filter as text, GitHub style:
// `tag:orchestrator -is:blocked status:open,in_progress parser`. Qualifiers
// narrow by field, the other words match a title or ID, and everything must
// match. A saved view is a name for one such query.

export type TaskCondition =
  | { field: 'tag'; op: 'any' | 'all' | 'none'; values: readonly string[] }
  | { field: 'status'; op: 'any' | 'none'; values: readonly TaskStatus[] }
  | { field: 'assignee'; op: 'is'; value: 'assigned' | 'unassigned' }
  | { field: 'type'; op: 'is'; value: 'epic' | 'task' }
  | { field: 'blocked'; op: 'is'; value: 'yes' | 'no' }

export type TaskFilterField = TaskCondition['field'] | 'repo'

export interface ParsedTaskQuery {
  conditions: TaskCondition[]
  /** The words that are not qualifiers, matched against title and ID. */
  search: string
  /** The `repo:` qualifier's value, or null without one. The list's repository scope follows it. */
  repo: string | null
}

export interface SavedTaskView {
  id: string
  name: string
  query: string
}

export const ALL_TASKS_VIEW_ID = 'all'

/** The views every install has. They lead the switcher and cannot be edited in place, renamed, or deleted. */
export const BUILT_IN_TASK_VIEWS: readonly SavedTaskView[] = [{ id: ALL_TASKS_VIEW_ID, name: 'All tasks', query: '' }]

export function isBuiltInTaskView(id: string): boolean {
  return BUILT_IN_TASK_VIEWS.some((view) => view.id === id)
}

/** The query with its words separated by single spaces, which is how two queries compare. */
export function normalizeTaskQuery(query: string): string {
  return query.trim().split(/\s+/).filter(Boolean).join(' ')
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

function isTaskStatus(value: string): value is TaskStatus {
  return (TASK_STATUSES as readonly string[]).includes(value)
}

/** A condition as the qualifier that parseQualifier reads back. */
export function taskConditionQualifier(condition: TaskCondition): string {
  switch (condition.field) {
    case 'tag':
      return `${condition.op === 'none' ? '-' : ''}tag:${condition.values.join(condition.op === 'all' ? '+' : ',')}`
    case 'status':
      return `${condition.op === 'none' ? '-' : ''}status:${condition.values.join(',')}`
    case 'assignee':
      return `is:${condition.value}`
    case 'type':
      return `type:${condition.value}`
    case 'blocked':
      return `${condition.value === 'no' ? '-' : ''}is:blocked`
  }
}

type Qualifier = { kind: 'condition'; condition: TaskCondition } | { kind: 'repo'; repo: string }

function parseQualifier(negated: boolean, key: string, value: string): Qualifier | null {
  const condition = (c: TaskCondition): Qualifier => ({ kind: 'condition', condition: c })
  switch (key) {
    case 'repo':
      return negated ? null : { kind: 'repo', repo: value }
    case 'tag': {
      const all = !negated && value.includes('+')
      const values = value.split(all ? '+' : /[,+]/).filter(Boolean)
      if (!values.length) return null
      return condition({ field: 'tag', op: negated ? 'none' : all ? 'all' : 'any', values })
    }
    case 'status': {
      const values = value.split(',').filter(Boolean)
      if (!values.length || !values.every(isTaskStatus)) return null
      return condition({ field: 'status', op: negated ? 'none' : 'any', values })
    }
    case 'type':
      if (negated || (value !== 'epic' && value !== 'task')) return null
      return condition({ field: 'type', op: 'is', value })
    case 'is':
      if (value === 'blocked') return condition({ field: 'blocked', op: 'is', value: negated ? 'no' : 'yes' })
      if (value === 'assigned' || value === 'unassigned') {
        const assigned = (value === 'assigned') !== negated
        return condition({ field: 'assignee', op: 'is', value: assigned ? 'assigned' : 'unassigned' })
      }
      return null
    default:
      return null
  }
}

const QUALIFIER = /^(-?)([a-z]+):(\S+)$/i

function readToken(token: string): Qualifier | null {
  const match = QUALIFIER.exec(token)
  return match ? parseQualifier(match[1] === '-', match[2].toLowerCase(), match[3]) : null
}

/**
 * Splits a query into its qualifiers and the words left over. A token that
 * looks like a qualifier but is not one this build reads is a plain word, so
 * nothing typed is lost.
 */
export function parseTaskQuery(text: string): ParsedTaskQuery {
  const parsed: ParsedTaskQuery = { conditions: [], search: '', repo: null }
  const words: string[] = []
  for (const token of text.trim().split(/\s+/).filter(Boolean)) {
    const qualifier = readToken(token)
    if (qualifier?.kind === 'condition') parsed.conditions.push(qualifier.condition)
    else if (qualifier?.kind === 'repo') parsed.repo = qualifier.repo
    else words.push(token)
  }
  parsed.search = words.join(' ')
  return parsed
}

function matchesCondition(item: TaskItem, condition: TaskCondition): boolean {
  switch (condition.field) {
    case 'tag': {
      const tags = new Set((item.tags ?? []).map((tag) => tag.toLowerCase()))
      const wanted = condition.values.map((tag) => tag.toLowerCase())
      if (condition.op === 'all') return wanted.every((tag) => tags.has(tag))
      const hit = wanted.some((tag) => tags.has(tag))
      return condition.op === 'any' ? hit : !hit
    }
    case 'status': {
      const hit = (condition.values as readonly string[]).includes(item.status)
      return condition.op === 'any' ? hit : !hit
    }
    case 'assignee':
      return (item.sessionId !== '') === (condition.value === 'assigned')
    case 'type':
      return item.type === condition.value
    case 'blocked':
      return item.blocked === (condition.value === 'yes')
  }
}

/** Whether a task passes every qualifier and the search words. The repository is the list's scope, not checked here. */
export function matchesTaskQuery(item: TaskItem, query: ParsedTaskQuery): boolean {
  const words = query.search.toLowerCase()
  if (words && !item.title.toLowerCase().includes(words) && !item.id.toLowerCase().includes(words)) return false
  return query.conditions.every((condition) => matchesCondition(item, condition))
}

/** How many qualifiers the query applies, the repository included. */
export function activeFilterCount(query: ParsedTaskQuery): number {
  return query.conditions.length + (query.repo === null ? 0 : 1)
}

// ── Highlighting ─────────────────────────────────────────────────────────

export interface TaskQuerySegment {
  text: string
  kind: 'space' | 'word' | 'key' | 'value' | 'unknown'
}

/**
 * The query cut into the runs the search box colours: a qualifier's key
 * (`-tag:`) and value, a token shaped like a qualifier that this build does
 * not read, and plain words. The segments join back to the input exactly.
 */
export function highlightTaskQuery(text: string): TaskQuerySegment[] {
  const segments: TaskQuerySegment[] = []
  for (const part of text.split(/(\s+)/)) {
    if (!part) continue
    if (/^\s+$/.test(part)) {
      segments.push({ text: part, kind: 'space' })
      continue
    }
    const match = QUALIFIER.exec(part)
    if (!match) segments.push({ text: part, kind: 'word' })
    else if (!readToken(part)) segments.push({ text: part, kind: 'unknown' })
    else {
      const key = `${match[1]}${match[2]}:`
      segments.push({ text: key, kind: 'key' }, { text: part.slice(key.length), kind: 'value' })
    }
  }
  return segments
}

// ── Editing the query from the filter menu ───────────────────────────────

/** Whether the filter menu should show `value` of `field` as checked: a positive qualifier names it. */
export function queryHasValue(query: ParsedTaskQuery, field: TaskFilterField, value: string): boolean {
  if (field === 'repo') return (query.repo ?? '') === value
  return query.conditions.some((condition) => {
    if (condition.field !== field) return false
    switch (condition.field) {
      case 'tag':
        return condition.op !== 'none' && condition.values.some((tag) => tag.toLowerCase() === value.toLowerCase())
      case 'status':
        return condition.op === 'any' && (condition.values as readonly string[]).includes(value)
      default:
        return condition.value === value
    }
  })
}

function conditionFor(field: Exclude<TaskFilterField, 'repo'>, value: string): TaskCondition {
  switch (field) {
    case 'tag':
      return { field, op: 'any', values: [value] }
    case 'status':
      return { field, op: 'any', values: [value as TaskStatus] }
    case 'assignee':
      return { field, op: 'is', value: value as 'assigned' | 'unassigned' }
    case 'type':
      return { field, op: 'is', value: value as 'epic' | 'task' }
    case 'blocked':
      return { field, op: 'is', value: value as 'yes' | 'no' }
  }
}

// A qualifier the menu adds goes after the last qualifier already there, so
// the words someone typed stay at the end where the caret is.
function insertQualifier(tokens: string[], qualifier: string): string[] {
  let at = 0
  tokens.forEach((token, index) => {
    if (readToken(token)) at = index + 1
  })
  return [...tokens.slice(0, at), qualifier, ...tokens.slice(at)]
}

/** The query scoped to `repo`, or to no repository when `repo` is empty. */
export function setQueryRepo(text: string, repo: string): string {
  const tokens = text
    .trim()
    .split(/\s+/)
    .filter((token) => token && readToken(token)?.kind !== 'repo')
  return (repo ? insertQualifier(tokens, `repo:${repo}`) : tokens).join(' ')
}

/**
 * The query with `value` of `field` switched: a checked value comes out (and
 * its qualifier with it when that was its last value), an unchecked one goes
 * in. A one-value field (assignee, type, blocked, repo) holds one qualifier,
 * which a new value replaces. Picking the repository `''` removes `repo:`.
 */
export function toggleQueryValue(text: string, field: TaskFilterField, value: string): string {
  let tokens = text.trim().split(/\s+/).filter(Boolean)
  const parsed = parseTaskQuery(text)

  if (field === 'repo') {
    const wasChecked = parsed.repo === value
    tokens = tokens.filter((token) => readToken(token)?.kind !== 'repo')
    if (value && !wasChecked) tokens = insertQualifier(tokens, `repo:${value}`)
    return tokens.join(' ')
  }

  const checked = queryHasValue(parsed, field, value)
  if (field === 'tag' || field === 'status') {
    let added = false
    tokens = tokens.flatMap((token) => {
      const qualifier = readToken(token)
      if (qualifier?.kind !== 'condition' || qualifier.condition.field !== field) return [token]
      const condition = qualifier.condition
      if (checked && condition.op !== 'none') {
        const values = condition.values.filter((v) => v.toLowerCase() !== value.toLowerCase())
        return values.length ? [taskConditionQualifier({ ...condition, values } as TaskCondition)] : []
      }
      if (!checked && !added && condition.op === 'any') {
        added = true
        return [taskConditionQualifier({ ...condition, values: [...condition.values, value] } as TaskCondition)]
      }
      return [token]
    })
    if (!checked && !added) tokens = insertQualifier(tokens, taskConditionQualifier(conditionFor(field, value)))
    return tokens.join(' ')
  }

  tokens = tokens.filter((token) => {
    const qualifier = readToken(token)
    return qualifier?.kind !== 'condition' || qualifier.condition.field !== field
  })
  if (!checked) tokens = insertQualifier(tokens, taskConditionQualifier(conditionFor(field, value)))
  return tokens.join(' ')
}
