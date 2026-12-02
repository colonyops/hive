import { readonly, ref, shallowReadonly, watch } from 'vue'
import { useStorage } from '@vueuse/core'
import {
  DeleteTask,
  ListTasks,
  PruneTasks,
  SetTaskStatus,
  TaskDetail as ReadTaskDetail,
  TaskRepoKeys,
} from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/tasksservice'
import type {
  TaskDetail,
  TaskItem,
} from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import { useWailsEvent } from '../composables/useWailsEvent'
import { appErrorKind } from '../lib/appError'
import { DEFAULT_TASK_FILTER, DEFAULT_TASK_VIEW, type TaskFilterId, type TaskViewMode } from '../lib/tasksPresentation'
import { defineKeyedStore } from './defineStore'
import { taskStorageKey, TASKS_FIRST_INSTANCE } from './taskInstances'
import { forgetTaskViews } from './useTaskViews'
import { useResource } from './useResource'
import { createLogger } from '../lib/log'

const log = createLogger('tasks')

function removeStored(key: string): void {
  try {
    localStorage.removeItem(key)
  } catch (error) {
    log.debug('could not clear a closed Tasks tab from storage', error)
  }
}

export const TASKS_STORAGE_KEYS = ['hive.tasks.repo', 'hive.tasks.filter', 'hive.tasks.collapsed', 'hive.tasks.view']

/**
 * One Tasks tab's list, selection, and view state. Each tab in the title bar
 * is an instance with storage keys of its own; the first keeps the keys from
 * before there were several, and a Code session's Tasks tab shares it.
 */
const tasksStores = defineKeyedStore('tasks', (instance) => {
  const key = (base: string) => taskStorageKey(base, instance)
  const repoKey = useStorage(key('hive.tasks.repo'), '')
  const filter = useStorage<TaskFilterId>(key('hive.tasks.filter'), DEFAULT_TASK_FILTER)
  // Epics default-expanded, so this persists the exception (which ids are
  // collapsed) rather than which are open.
  const collapsedIds = useStorage<string[]>(key('hive.tasks.collapsed'), [])
  const view = useStorage<TaskViewMode>(key('hive.tasks.view'), DEFAULT_TASK_VIEW)

  const repoKeys = ref<string[]>([])
  const selectedId = ref<string | null>(null)
  const detail = ref<TaskDetail | null>(null)
  // A failed read keeps the last-seen items: a transient failure must not
  // blank a list the user was already looking at.
  const list = useResource(fetchList, {
    initial: [] as TaskItem[],
    errorFallback: 'Could not load tasks.',
  })

  async function fetchList(): Promise<TaskItem[]> {
    const key = repoKey.value
    const items = (await ListTasks(key)) ?? []
    // The repo watcher has already queued a read for the new key; this one
    // must not flash the old repo's list in the meantime.
    if (key !== repoKey.value) return list.data.value
    // A selection outside the new list must not linger: the detail pane would
    // act on an item the list-derived counts (the cascade confirm's) cannot
    // see. It is dropped before the list lands so TasksView's auto-select sees
    // no selection and the new rows in the same flush.
    if (selectedId.value !== null && !items.some((item) => item.id === selectedId.value)) select(null)
    return items
  }

  let detailSequence = 0
  let repoKeysSequence = 0
  let live = 0

  async function loadRepoKeys(): Promise<void> {
    const sequence = ++repoKeysSequence
    try {
      const keys = await TaskRepoKeys()
      if (sequence !== repoKeysSequence) return
      repoKeys.value = keys ?? []
    } catch (err) {
      if (sequence !== repoKeysSequence) return
      log.warn('unable to load task repo keys', err)
    }
  }

  async function loadDetail(id: string, sequence: number): Promise<void> {
    try {
      const result = await ReadTaskDetail(id)
      if (sequence !== detailSequence || selectedId.value !== id) return
      detail.value = result
    } catch (err) {
      if (sequence !== detailSequence || selectedId.value !== id) return
      if (appErrorKind(err) === 'not_found') {
        // The item vanished externally (e.g. a CLI delete) — the selection it
        // named no longer exists.
        selectedId.value = null
        detail.value = null
        return
      }
      log.warn('unable to load task detail', err)
    }
  }

  async function reloadDetailIfSelected(): Promise<void> {
    const id = selectedId.value
    if (!id) return
    await loadDetail(id, ++detailSequence)
  }

  async function reload(): Promise<void> {
    await Promise.all([list.reload(), reloadDetailIfSelected(), loadRepoKeys()])
  }

  // Counted: a session tab and the overlay can both be mounted, and a tab moving
  // between panes mounts its new copy before the old one goes.
  function startLiveUpdates(): void {
    live++
    void reload()
  }

  function stopLiveUpdates(): void {
    live = Math.max(0, live - 1)
  }

  useWailsEvent('tasks:updated', () => {
    if (live > 0) void reload()
  })

  // A repo scope change is a server-side filter, not a client-side one (unlike
  // `filter`, which tasksPresentation applies over whatever is already
  // loaded) — so it needs its own round trip.
  watch(repoKey, () => {
    void reload()
  })

  function setRepoKey(next: string): void {
    repoKey.value = next
  }

  function setFilter(next: TaskFilterId): void {
    filter.value = next
  }

  function setView(next: TaskViewMode): void {
    view.value = next
  }

  function select(id: string | null): void {
    selectedId.value = id
    if (id === null) {
      detail.value = null
      return
    }
    void loadDetail(id, ++detailSequence)
  }

  async function setStatus(id: string, status: string): Promise<void> {
    await SetTaskStatus(id, status)
    await reload()
  }

  async function remove(id: string): Promise<void> {
    await DeleteTask(id)
    if (selectedId.value === id) select(null)
    await reload()
  }

  /** Dry-run count for the confirm dialog — call before {@link prune}. */
  async function pruneDryRun(olderThanDays: number, repoKeyScope: string): Promise<number> {
    return await PruneTasks(olderThanDays, repoKeyScope, true)
  }

  async function prune(olderThanDays: number, repoKeyScope: string): Promise<void> {
    await PruneTasks(olderThanDays, repoKeyScope, false)
    await reload()
  }

  function isCollapsed(id: string): boolean {
    return collapsedIds.value.includes(id)
  }

  function toggleCollapsed(id: string): void {
    collapsedIds.value = isCollapsed(id)
      ? collapsedIds.value.filter((collapsed) => collapsed !== id)
      : [...collapsedIds.value, id]
  }

  return {
    repoKey: readonly(repoKey),
    view: readonly(view),
    filter: readonly(filter),
    collapsedIds: readonly(collapsedIds),
    items: shallowReadonly(list.data),
    repoKeys: readonly(repoKeys),
    selectedId: readonly(selectedId),
    detail: readonly(detail),
    loading: list.loading,
    loaded: list.loaded,
    error: list.error,
    setRepoKey,
    setFilter,
    setView,
    startLiveUpdates,
    stopLiveUpdates,
    reload,
    select,
    setStatus,
    remove,
    pruneDryRun,
    prune,
    isCollapsed,
    toggleCollapsed,
  }
})

export function useTasks(instance: string = TASKS_FIRST_INSTANCE) {
  return tasksStores.use(instance)
}

/**
 * A closed Tasks tab's state goes with it, so a new tab under the same name
 * starts clean. The first instance keeps its state, as the single Tasks tab
 * always did, because a Code session's Tasks tab shares it.
 */
export function forgetTasksInstance(instance: string): void {
  if (instance === TASKS_FIRST_INSTANCE) return
  tasksStores.forget(instance)
  forgetTaskViews(instance)
  for (const base of TASKS_STORAGE_KEYS) removeStored(taskStorageKey(base, instance))
}
