import { useStorage } from '@vueuse/core'
import { computed, readonly, ref } from 'vue'
import {
  isGlobalTabId,
  isMultiViewTabId,
  isPinnedTabId,
  viewOfTab,
  type AppTabId,
  type GlobalTabId,
  type MultiViewTabId,
} from '../lib/appTabs'
import { defineStore } from './defineStore'

const MAX_RECENT = 32

/** Only Drive and Tasks tabs take a name: they are the pages the strip can hold more than once. */
function isRenamable(id: string): id is GlobalTabId {
  return isGlobalTabId(id) && isMultiViewTabId(viewOfTab(id))
}

/**
 * The global tabs in the title bar, after the pinned Inbox, Code and Chats. The
 * list is the user's arrangement, so it survives a relaunch; which tab is in
 * front is the route's, so this holds no "active" of its own.
 */
export const useAppTabs = defineStore('appTabs', () => {
  const stored = useStorage<string[]>('hive.titlebar.tabs', [])
  // A hand-edited or older value must not put a tab in the strip that nothing can render.
  const tabs = computed<GlobalTabId[]>(() => [...new Set(stored.value.filter(isGlobalTabId))])

  // A Drive or Tasks tab the user renamed, by tab id. The others keep their page's name.
  const storedNames = useStorage<Record<string, string>>('hive.titlebar.names', {})
  const names = computed<Readonly<Record<string, string>>>(() =>
    Object.fromEntries(Object.entries(storedNames.value).filter(([id]) => isRenamable(id) && has(id))),
  )

  // Most recent first. Closing the tab in front returns to the one before it.
  const recent = ref<AppTabId[]>([])

  function has(id: GlobalTabId): boolean {
    return tabs.value.includes(id)
  }

  function add(id: GlobalTabId): void {
    if (!has(id)) stored.value = [...tabs.value, id]
  }

  function remove(id: GlobalTabId): void {
    stored.value = tabs.value.filter((tab) => tab !== id)
    if (id in storedNames.value) forgetName(id)
    recent.value = recent.value.filter((tab) => tab !== id)
  }

  /** Puts `id` before `before`, or last when `before` is null. */
  function move(id: GlobalTabId, before: GlobalTabId | null): void {
    if (id === before || !has(id)) return
    const rest = tabs.value.filter((tab) => tab !== id)
    const at = before === null ? -1 : rest.indexOf(before)
    rest.splice(at === -1 ? rest.length : at, 0, id)
    stored.value = rest
  }

  function visited(id: AppTabId): void {
    recent.value = [id, ...recent.value.filter((tab) => tab !== id)].slice(0, MAX_RECENT)
  }

  /** The tab to show once `leaving` goes: the last one visited that is still in the strip. */
  function previous(leaving: AppTabId): AppTabId {
    const candidate = recent.value.find((tab) => tab !== leaving && (isPinnedTabId(tab) || has(tab)))
    return candidate ?? 'inbox'
  }

  /** The open copy of `view` visited last, or the first open one when none was visited, or null. */
  function latest(view: MultiViewTabId): GlobalTabId | null {
    const showing = (tab: AppTabId) => !isPinnedTabId(tab) && has(tab) && viewOfTab(tab) === view
    const visitedTab = recent.value.find(showing) as GlobalTabId | undefined
    return visitedTab ?? tabs.value.find(showing) ?? null
  }

  /** A blank name goes back to the page's own label. */
  function rename(id: GlobalTabId, name: string): void {
    if (!isRenamable(id) || !has(id)) return
    const trimmed = name.trim()
    if (!trimmed) forgetName(id)
    else storedNames.value = { ...storedNames.value, [id]: trimmed }
  }

  function forgetName(id: string): void {
    const { [id]: _gone, ...rest } = storedNames.value
    storedNames.value = rest
  }

  return { tabs, names, recent: readonly(recent), has, add, remove, move, visited, previous, latest, rename }
})
