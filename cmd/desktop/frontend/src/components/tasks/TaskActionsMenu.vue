<script setup lang="ts">
// Task actions that do not need a place in the toolbar.
import { computed, ref, shallowRef } from 'vue'
import IconEllipsis from '~icons/lucide/ellipsis'
import IconEraser from '~icons/lucide/eraser'
import IconRefreshCw from '~icons/lucide/refresh-cw'
import AppMenu from '@hive/ui/components/ui/AppMenu.vue'
import type { MenuEntry } from '@hive/ui/types/menu'
import { TASK_CONTROL_CLASS } from './taskControlClass'

const props = defineProps<{ loading: boolean }>()
const emit = defineEmits<{ refresh: []; prune: [] }>()

const open = ref(false)
const wrap = shallowRef<HTMLElement | null>(null)

const entries = computed<MenuEntry[]>(() => [
  {
    kind: 'action',
    id: 'refresh',
    label: props.loading ? 'Refreshing…' : 'Refresh',
    icon: IconRefreshCw,
    disabled: props.loading,
    testid: 'tasks-refresh',
  },
  { kind: 'action', id: 'prune', label: 'Prune old tasks…', icon: IconEraser, testid: 'tasks-prune' },
])

function onSelect(id: string): void {
  open.value = false
  if (id === 'refresh') emit('refresh')
  else if (id === 'prune') emit('prune')
}
</script>

<template>
  <div ref="wrap" class="relative flex shrink-0">
    <button
      type="button"
      class="w-7 justify-center text-text-3 hover:text-text"
      :class="[TASK_CONTROL_CLASS, open ? 'border-accent' : 'border-strong']"
      aria-label="More task actions"
      title="More task actions"
      aria-haspopup="menu"
      :aria-expanded="open"
      data-testid="tasks-more"
      @click="open = !open"
    >
      <IconEllipsis class="size-3.5" aria-hidden="true" />
    </button>
    <AppMenu
      v-if="open"
      align="end"
      :anchor="wrap"
      :anchored-width="190"
      :entries="entries"
      :ignore="[wrap]"
      testid="tasks-more-menu"
      @close="open = false"
      @select="onSelect"
    />
  </div>
</template>
