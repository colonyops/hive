import { useStorage, watchDebounced } from '@vueuse/core'
import { computed, ref, shallowRef } from 'vue'
import { Report } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/layoutservice'
import { toLayoutReport } from '../lib/layoutReport'
import { createLogger } from '../lib/log'
import { closeTab, isPanelLayout, newPanelLayout, panelWithTab, type PanelLayout } from '../lib/panelLayout'
import { defineStore } from './defineStore'

const log = createLogger('panel-layouts')

/**
 * Every persisted panel layout of one host, by key. Code keys a session's
 * layout by the session's id, because a rename changes the slug. The rules are
 * in lib/panelLayout; this owns where the result lives, and it persists so a
 * restart restores it.
 */
interface LinkedLayouts {
  layoutOf(key: string): PanelLayout
  apply(key: string, rule: (layout: PanelLayout) => PanelLayout): void
  has(key: string): boolean
}

function definePanelLayouts(
  name: string,
  storageKey: string,
  kind: 'code' | 'chats',
  linkedStore?: () => LinkedLayouts,
) {
  return defineStore(name, () => {
    const layouts = useStorage<Record<string, PanelLayout>>(storageKey, {}, undefined, { shallow: true })
    const fresh = newPanelLayout()
    // The key the user is looking at, or '' while this host is off screen.
    const onScreen = ref('')

    // Go keeps a copy for the agents' layout_get, which is the only way an
    // agent learns what it is addressing: the layout lives here, in the browser.
    // The debounce is short because an agent reads right after it writes.
    watchDebounced(
      [layouts, onScreen],
      () => {
        Report(toLayoutReport(kind, onScreen.value, layouts.value)).catch((error: unknown) => {
          log.debug('the layout report did not reach the app', error)
        })
      },
      { debounce: 50, immediate: true },
    )

    // Keys whose layout another store holds, by the key it holds them under.
    const links = shallowRef(new Map<string, string>())

    function ownLayoutOf(key: string): PanelLayout {
      const stored = layouts.value[key]
      return isPanelLayout(stored) ? stored : fresh
    }

    function layoutOf(key: string): PanelLayout {
      const linked = links.value.get(key)
      return linked !== undefined && linkedStore ? linkedStore().layoutOf(linked) : ownLayoutOf(key)
    }

    function apply(key: string, rule: (layout: PanelLayout) => PanelLayout): void {
      const linked = links.value.get(key)
      if (linked !== undefined && linkedStore) {
        linkedStore().apply(linked, rule)
        return
      }
      const current = ownLayoutOf(key)
      const next = rule(current)
      if (next !== current) layouts.value = { ...layouts.value, [key]: next }
    }

    /**
     * Hands each key's layout to the linked store, under the key given for it.
     * A layout this store already held moves over once, unless the linked store
     * has its own.
     */
    function link(next: ReadonlyMap<string, string>): void {
      const target = linkedStore?.()
      if (!target) return
      for (const [key, linked] of next) {
        const own = layouts.value[key]
        if (!isPanelLayout(own)) continue
        if (!target.has(linked)) target.apply(linked, () => own)
        forget(key)
      }
      links.value = new Map(next)
    }

    // The linked store owns the lifecycle of what it holds: a linked key forgets nothing here.
    function forget(key: string): void {
      if (!(key in layouts.value)) return
      const { [key]: _gone, ...rest } = layouts.value
      layouts.value = rest
    }

    /** Lets go of every layout `keep` says no longer has an owner. */
    function retain(keep: (key: string) => boolean): void {
      const kept = Object.entries(layouts.value).filter(([key]) => keep(key))
      if (kept.length !== Object.keys(layouts.value).length) layouts.value = Object.fromEntries(kept)
    }

    /** Closes a tab in every session's layout, on screen or not. */
    function closeTabEverywhere(tabId: string): void {
      let changed = false
      const next = Object.fromEntries(
        Object.entries(layouts.value).map(([key, layout]) => {
          const panel = isPanelLayout(layout) ? panelWithTab(layout, tabId) : undefined
          if (!panel) return [key, layout]
          changed = true
          return [key, closeTab(layout, panel.id, tabId)]
        }),
      )
      if (changed) layouts.value = next
    }

    function markOnScreen(key: string): void {
      onScreen.value = key
    }

    return {
      layoutOf,
      apply,
      link,
      has: (key: string) => isPanelLayout(layouts.value[key]),
      forget,
      retain,
      closeTabEverywhere,
      onScreen,
      markOnScreen,
      /** The stored record as it is, for a reader that reports every layout. */
      layouts: computed(() => layouts.value),
    }
  })
}

/**
 * Chats holds every chat's layout, by chat id, which is also what an agent's
 * layout_get reads. Code shows a pinned chat under its tmux slug and links that
 * slug here, so a chat has one set of tabs in both areas. Code's sweep drops
 * keys it does not know, which is why the maps stay apart.
 */
export const useChatPanelLayouts = definePanelLayouts('chatPanelLayouts', 'hive.chats.panel-layouts', 'chats')

export const usePanelLayouts = definePanelLayouts(
  'panelLayouts',
  'hive.code.panel-layouts',
  'code',
  useChatPanelLayouts,
)
