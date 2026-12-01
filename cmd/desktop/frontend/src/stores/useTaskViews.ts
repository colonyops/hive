import { useStorage } from '@vueuse/core'
import { computed, readonly } from 'vue'
import {
  SetTaskViews as PersistTaskViews,
  TaskViews as GetTaskViews,
} from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/settingsservice'
import type { TaskView as WireTaskView } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import {
  BUILT_IN_TASK_VIEWS,
  normalizeTaskQuery,
  parseTaskQuery,
  setQueryRepo,
  toggleQueryValue,
  type SavedTaskView,
  type TaskFilterField,
} from '../lib/taskViews'
import { defineStore } from './defineStore'
import { usePersistedSetting } from './usePersistedSetting'

function fromWire(views: WireTaskView[] | null): SavedTaskView[] {
  return (views ?? []).map((view) => ({ id: view.id, name: view.name, query: view.query ?? '' }))
}

/**
 * The Tasks search box and its saved views. The query is the state; a view is
 * a name for one query, and it is the active view only while the query is
 * exactly its query.
 */
export const useTaskViews = defineStore('taskViews', () => {
  const setting = usePersistedSetting<SavedTaskView[]>({
    initial: [],
    read: async () => fromWire(await GetTaskViews()),
    write: (next) => PersistTaskViews(next.map((view) => ({ ...view }))),
    label: 'the task views',
  })
  const views = setting.value
  // Device-local, unlike the views: what a window is searching is a fact about this machine.
  const query = useStorage('hive.tasks.query', '')

  const allViews = computed<readonly SavedTaskView[]>(() => [...BUILT_IN_TASK_VIEWS, ...views.value])
  const parsed = computed(() => parseTaskQuery(query.value))
  const activeView = computed<SavedTaskView | null>(() => {
    const current = normalizeTaskQuery(query.value)
    return allViews.value.find((view) => normalizeTaskQuery(view.query) === current) ?? null
  })
  /** The query no saved view holds: what the switcher offers to save. */
  const edited = computed(() => activeView.value === null)

  function select(id: string): void {
    const view = allViews.value.find((candidate) => candidate.id === id)
    if (view) query.value = view.query
  }

  function setQuery(text: string): void {
    query.value = text
  }

  function toggle(field: TaskFilterField, value: string): void {
    query.value = toggleQueryValue(query.value, field, value)
  }

  function setRepo(repo: string): void {
    query.value = setQueryRepo(query.value, repo)
  }

  function saveAs(name: string): void {
    const view: SavedTaskView = { id: crypto.randomUUID(), name, query: normalizeTaskQuery(query.value) }
    setting.set([...views.value, view])
  }

  /** Replaces the saved views, as the manage drawer's Save does. */
  function replace(next: readonly SavedTaskView[]): void {
    setting.set(next.map((view) => ({ ...view })))
  }

  return {
    views,
    allViews,
    hydrated: setting.hydrated,
    query: readonly(query),
    parsed,
    activeView,
    edited,
    select,
    setQuery,
    toggle,
    setRepo,
    saveAs,
    replace,
  }
})
