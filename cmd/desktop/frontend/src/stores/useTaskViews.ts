import { useStorage } from '@vueuse/core'
import { computed, readonly, watch } from 'vue'
import {
  SetTaskViews as PersistTaskViews,
  TaskViews as GetTaskViews,
} from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/settingsservice'
import type { TaskView as WireTaskView } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import {
  ALL_TASKS_VIEW_ID,
  BUILT_IN_TASK_VIEWS,
  isBuiltInTaskView,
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
 * exactly its query. `basis` is the view the query last came from, which is
 * what Save and Revert act on once the query moves away from it.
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
  const basisId = useStorage('hive.tasks.active-view', ALL_TASKS_VIEW_ID)

  const allViews = computed<readonly SavedTaskView[]>(() => [...BUILT_IN_TASK_VIEWS, ...views.value])
  const parsed = computed(() => parseTaskQuery(query.value))
  const activeView = computed<SavedTaskView | null>(() => {
    const current = normalizeTaskQuery(query.value)
    return allViews.value.find((view) => normalizeTaskQuery(view.query) === current) ?? null
  })
  const basisView = computed<SavedTaskView | null>(
    () => allViews.value.find((view) => view.id === basisId.value) ?? null,
  )
  /** The query no saved view holds: what the switcher offers to save. */
  const edited = computed(() => activeView.value === null)

  watch(activeView, (view) => {
    if (view) basisId.value = view.id
  })
  // Only once hydrated: before then every stored id looks dangling.
  watch(
    [views, setting.hydrated],
    () => {
      if (setting.hydrated.value && !basisView.value) basisId.value = ALL_TASKS_VIEW_ID
    },
    { immediate: true },
  )

  function select(id: string): void {
    const view = allViews.value.find((candidate) => candidate.id === id)
    if (!view) return
    basisId.value = view.id
    query.value = view.query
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

  function revert(): void {
    query.value = basisView.value?.query ?? ''
  }

  /** Writes the query into the basis view; a built-in basis cannot change. */
  function save(): void {
    const basis = basisView.value
    if (!basis || isBuiltInTaskView(basis.id)) return
    const next = normalizeTaskQuery(query.value)
    setting.set(views.value.map((view) => (view.id === basis.id ? { ...view, query: next } : view)))
  }

  function saveAs(name: string): void {
    const view: SavedTaskView = { id: crypto.randomUUID(), name, query: normalizeTaskQuery(query.value) }
    setting.set([...views.value, view])
    basisId.value = view.id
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
    basisView,
    edited,
    select,
    setQuery,
    toggle,
    setRepo,
    revert,
    save,
    saveAs,
    replace,
  }
})
