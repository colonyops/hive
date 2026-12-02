<script setup lang="ts">
// Picks the active saved view. Saving and resetting live here, beside the views they change.
import { computed, proxyRefs, ref, shallowRef } from 'vue'
import IconChevronDown from '~icons/lucide/chevron-down'
import IconLayers from '~icons/lucide/layers'
import AppMenu from '@hive/ui/components/ui/AppMenu.vue'
import { isBuiltInTaskView } from '../../lib/taskViews'
import { useTaskInstance } from './taskInstance'
import { TASK_CONTROL_CLASS } from './taskControlClass'
import type { TaskViewMenus } from './useTaskViewMenus'

const props = defineProps<{ menus: TaskViewMenus }>()
const views = proxyRefs(useTaskInstance().views)

// Icon-only by default. It names a view only while that saved view's query is
// the query, so the row stays condensed for All tasks and any unsaved search.
const label = computed(() => {
  const view = views.activeView
  return view && !isBuiltInTaskView(view.id) ? view.name : ''
})

const open = ref(false)
const wrap = shallowRef<HTMLElement | null>(null)

function onSelect(id: string): void {
  open.value = false
  props.menus.onViewSelect(id)
}
</script>

<template>
  <div ref="wrap" class="relative flex">
    <button
      type="button"
      class="max-w-48 gap-1 px-2"
      :class="[TASK_CONTROL_CLASS, open ? 'border-accent' : 'border-strong']"
      aria-haspopup="menu"
      :aria-expanded="open"
      :aria-label="label ? `View: ${label}` : 'Views'"
      :title="label ? undefined : 'Views'"
      data-testid="tasks-view-switcher"
      @click="open = !open"
    >
      <IconLayers class="size-3.5 shrink-0 text-text-3" aria-hidden="true" />
      <span v-if="label" class="truncate" data-testid="tasks-view-switcher-label">{{ label }}</span>
      <IconChevronDown
        class="size-4 shrink-0 text-text-3 transition-transform"
        :class="open ? 'rotate-180' : ''"
        aria-hidden="true"
      />
    </button>
    <AppMenu
      v-if="open"
      align="start"
      :anchor="wrap"
      :entries="menus.viewEntries.value"
      :ignore="[wrap]"
      width="14rem"
      testid="tasks-view-menu"
      @close="open = false"
      @select="onSelect"
    />
  </div>
</template>
