import { useStorage } from '@vueuse/core'
import { computed, readonly, ref, watch } from 'vue'
import {
  SetTaskViews as PersistTaskViews,
  TaskViews as GetTaskViews,
} from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/settingsservice'
import type { TaskView as WireTaskView } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import {
  ALL_TASKS_VIEW_ID,
  BUILT_IN_TASK_VIEWS,
  cloneTaskViewFilter,
  emptyTaskViewFilter,
  isBuiltInTaskView,
  parseTaskQuery,
  sameTaskViewFilter,
  type SavedTaskView,
  type TaskCondition,
  type TaskViewFilter,
} from '../lib/taskViews'
import { defineStore } from './defineStore'
import { usePersistedSetting } from './usePersistedSetting'

type WireTaskCondition = NonNullable<WireTaskView['filter']['conditions']>[number]

// Go omits empty values, and settings.yaml can be edited by hand, so a
// condition can arrive without the keys its field needs. A field this build
// does not know passes through; the predicate lets it through too.
function conditionFromWire(condition: WireTaskCondition): TaskCondition {
  switch (condition.field) {
    case 'tag':
    case 'status':
      return { ...condition, values: condition.values ?? [] } as TaskCondition
    default:
      return condition as unknown as TaskCondition
  }
}

function fromWire(views: WireTaskView[] | null): SavedTaskView[] {
  return (views ?? []).map((view) => ({
    id: view.id,
    name: view.name,
    filter: {
      match: view.filter.match === 'any' ? 'any' : 'all',
      search: view.filter.search ?? '',
      conditions: (view.filter.conditions ?? []).map(conditionFromWire),
    },
  }))
}

function toWire(views: readonly SavedTaskView[]): WireTaskView[] {
  return views.map((view) => ({
    id: view.id,
    name: view.name,
    filter: cloneTaskViewFilter(view.filter) as unknown as WireTaskView['filter'],
  }))
}

/**
 * The Tasks view's saved views and the filter on screen, search text included.
 * The filter is a draft over the active view: editing it does not touch the
 * saved view until `save`, the same contract as useCodeViews.
 */
export const useTaskViews = defineStore('taskViews', () => {
  const setting = usePersistedSetting<SavedTaskView[]>({
    initial: [],
    read: async () => fromWire(await GetTaskViews()),
    write: (next) => PersistTaskViews(toWire(next)),
    label: 'the task views',
  })
  const views = setting.value
  const activeViewId = useStorage('hive.tasks.active-view', ALL_TASKS_VIEW_ID)

  const allViews = computed<readonly SavedTaskView[]>(() => [...BUILT_IN_TASK_VIEWS, ...views.value])
  const activeView = computed<SavedTaskView | null>(
    () => allViews.value.find((view) => view.id === activeViewId.value) ?? null,
  )
  const activeIsBuiltIn = computed(() => isBuiltInTaskView(activeViewId.value))
  const savedFilter = computed<TaskViewFilter>(() => activeView.value?.filter ?? emptyTaskViewFilter())

  const draft = ref<TaskViewFilter>(emptyTaskViewFilter())
  // Sync, so an edit made right after a switch is not overwritten by a reset
  // that lands a tick later.
  watch(
    [activeViewId, setting.hydrated],
    () => {
      draft.value = cloneTaskViewFilter(savedFilter.value)
    },
    { immediate: true, flush: 'sync' },
  )
  // Only once hydrated: before then every stored id looks dangling.
  watch(
    [views, setting.hydrated],
    () => {
      if (!setting.hydrated.value) return
      if (!activeView.value) activeViewId.value = ALL_TASKS_VIEW_ID
    },
    { immediate: true },
  )

  const dirty = computed(() => !sameTaskViewFilter(draft.value, savedFilter.value))

  function select(id: string): void {
    activeViewId.value = id
    draft.value = cloneTaskViewFilter(savedFilter.value)
  }

  function setSearch(search: string): void {
    draft.value = { ...draft.value, search }
  }

  /** Moves the qualifiers in `text` into conditions and keeps the other words as the search. */
  function applyQuery(text: string): void {
    const { conditions, search } = parseTaskQuery(text)
    draft.value = { ...draft.value, search, conditions: [...draft.value.conditions, ...conditions] }
  }

  function addCondition(condition: TaskCondition): void {
    draft.value = { ...draft.value, conditions: [...draft.value.conditions, condition] }
  }

  function updateCondition(index: number, condition: TaskCondition): void {
    const conditions = draft.value.conditions.slice()
    conditions[index] = condition
    draft.value = { ...draft.value, conditions }
  }

  function removeCondition(index: number): void {
    draft.value = { ...draft.value, conditions: draft.value.conditions.filter((_, i) => i !== index) }
  }

  function setMatch(match: TaskViewFilter['match']): void {
    draft.value = { ...draft.value, match }
  }

  function reset(): void {
    draft.value = cloneTaskViewFilter(savedFilter.value)
  }

  function save(): void {
    const view = activeView.value
    if (!view || activeIsBuiltIn.value) return
    setting.set(views.value.map((v) => (v.id === view.id ? { ...v, filter: cloneTaskViewFilter(draft.value) } : v)))
  }

  function saveAs(name: string): void {
    const view: SavedTaskView = { id: crypto.randomUUID(), name, filter: cloneTaskViewFilter(draft.value) }
    setting.set([...views.value, view])
    activeViewId.value = view.id
  }

  function rename(id: string, name: string): void {
    setting.set(views.value.map((v) => (v.id === id ? { ...v, name } : v)))
  }

  /** Puts the saved views in the order of `ids`; an id it does not know is skipped. */
  function reorder(ids: readonly string[]): void {
    const byId = new Map(views.value.map((v) => [v.id, v]))
    const ordered = ids.flatMap((id) => byId.get(id) ?? [])
    if (ordered.length !== views.value.length) return
    setting.set(ordered)
  }

  function remove(id: string): void {
    setting.set(views.value.filter((v) => v.id !== id))
  }

  return {
    views,
    allViews,
    hydrated: setting.hydrated,
    activeIsBuiltIn,
    activeViewId: readonly(activeViewId),
    activeView,
    draft: readonly(draft),
    dirty,
    select,
    setSearch,
    applyQuery,
    addCondition,
    updateCondition,
    removeCondition,
    setMatch,
    reset,
    save,
    saveAs,
    rename,
    reorder,
    remove,
  }
})
