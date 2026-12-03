import { computed, ref } from 'vue'
import { defineStore } from './defineStore'

/**
 * Whether the tab in front of a focused panel is a view with keys of its own
 * (Diff, Tasks), with nothing over it. The keymap then leaves bare keys to the
 * view, as it leaves them to a focused pane.
 *
 * Code and Chats each report for their own panels. They are kept apart because
 * a switch between them runs both watchers, in no set order.
 */
export const useViewKeys = defineStore('viewKeys', () => {
  const owners = ref<ReadonlySet<string>>(new Set())

  function setOwned(owner: string, next: boolean): void {
    if (owners.value.has(owner) === next) return
    const updated = new Set(owners.value)
    if (next) updated.add(owner)
    else updated.delete(owner)
    owners.value = updated
  }

  return { owned: computed(() => owners.value.size > 0), setOwned }
})
