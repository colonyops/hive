<script setup lang="ts">
import { computed, proxyRefs, ref, shallowRef } from 'vue'
import IconListFilter from '~icons/lucide/list-filter'
import AppMenu from '@hive/ui/components/ui/AppMenu.vue'
import { useTasks } from '../../stores/useTasks'
import { useTaskViews } from '../../stores/useTaskViews'
import { TASK_CONTROL_CLASS } from './taskControlClass'
import type { TaskViewMenus } from './useTaskViewMenus'

const props = defineProps<{ menus: TaskViewMenus }>()
const views = proxyRefs(useTaskViews())
const { repoKey } = useTasks()

const active = computed(() => views.draft.conditions.length + (repoKey.value ? 1 : 0))

const open = ref(false)
const wrap = shallowRef<HTMLElement | null>(null)

function onSelect(id: string): void {
  open.value = false
  props.menus.onFilterSelect(id)
}
</script>

<template>
  <div ref="wrap" class="relative flex">
    <button
      type="button"
      class="gap-1.5 px-2"
      :class="[TASK_CONTROL_CLASS, open ? 'border-accent' : 'border-strong']"
      aria-haspopup="menu"
      :aria-expanded="open"
      data-testid="tasks-add-filter"
      @click="open = !open"
    >
      <IconListFilter class="size-3.5 shrink-0 text-text-3" aria-hidden="true" />
      Filter
      <span v-if="active" class="font-mono text-text-4" data-testid="tasks-filter-count">{{ active }}</span>
    </button>
    <AppMenu
      v-if="open"
      align="start"
      :entries="menus.filterEntries.value"
      :ignore="[wrap]"
      width="12rem"
      testid="tasks-add-filter-menu"
      @close="open = false"
      @select="onSelect"
    />
  </div>
</template>
