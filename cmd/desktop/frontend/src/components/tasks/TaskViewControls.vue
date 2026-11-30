<script setup lang="ts">
// The view switcher and the filter dropdown in the Tasks filter row. Saving
// and resetting live in the switcher, beside the views they change.
import { proxyRefs, ref, shallowRef } from 'vue'
import IconChevronDown from '~icons/lucide/chevron-down'
import IconLayers from '~icons/lucide/layers'
import IconListFilter from '~icons/lucide/list-filter'
import AppMenu from '@hive/ui/components/ui/AppMenu.vue'
import IconButton from '@hive/ui/components/ui/IconButton.vue'
import { useTaskViews } from '../../stores/useTaskViews'
import type { TaskViewMenus } from './useTaskViewMenus'

const props = defineProps<{ menus: TaskViewMenus }>()
const views = proxyRefs(useTaskViews())

const switcherOpen = ref(false)
const filterOpen = ref(false)
const switcherWrap = shallowRef<HTMLElement | null>(null)
const filterWrap = shallowRef<HTMLElement | null>(null)

function onViewSelect(id: string): void {
  switcherOpen.value = false
  props.menus.onViewSelect(id)
}

function onFilterSelect(id: string): void {
  filterOpen.value = false
  props.menus.onFilterSelect(id)
}
</script>

<template>
  <div class="flex items-center gap-1">
    <div ref="switcherWrap" class="relative flex">
      <button
        type="button"
        class="inline-flex h-7.75 max-w-48 cursor-pointer items-center gap-1.5 rounded-md border border-strong px-2 text-small text-text-2 hover:text-text"
        aria-haspopup="menu"
        :aria-expanded="switcherOpen"
        data-testid="tasks-view-switcher"
        @click="switcherOpen = !switcherOpen"
      >
        <IconLayers class="size-3.5 shrink-0" aria-hidden="true" />
        <span class="truncate">{{ views.activeView?.name ?? 'All tasks' }}</span>
        <span
          v-if="views.dirty"
          class="size-1.5 shrink-0 rounded-full bg-accent"
          title="Unsaved changes"
          data-testid="tasks-view-unsaved"
        />
        <IconChevronDown class="size-3 shrink-0 text-text-4" aria-hidden="true" />
      </button>
      <AppMenu
        v-if="switcherOpen"
        align="start"
        :entries="menus.viewEntries.value"
        :ignore="[switcherWrap]"
        width="14rem"
        testid="tasks-view-menu"
        @close="switcherOpen = false"
        @select="onViewSelect"
      />
    </div>
    <div ref="filterWrap" class="relative flex">
      <IconButton
        label="Filter tasks by…"
        :icon="IconListFilter"
        :active="filterOpen"
        data-testid="tasks-add-filter"
        aria-haspopup="menu"
        :aria-expanded="filterOpen"
        @click="filterOpen = !filterOpen"
      />
      <AppMenu
        v-if="filterOpen"
        align="start"
        :entries="menus.filterEntries.value"
        :ignore="[filterWrap]"
        width="12rem"
        testid="tasks-add-filter-menu"
        @close="filterOpen = false"
        @select="onFilterSelect"
      />
    </div>
  </div>
</template>
