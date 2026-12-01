<script setup lang="ts">
// Renames, reorders, and deletes the saved Tasks views. Edits stay in a draft
// until Save, like the app's other editor drawers; Cancel drops them.
import { computed, ref } from 'vue'
import IconGripVertical from '~icons/lucide/grip-vertical'
import IconLayers from '~icons/lucide/layers'
import IconTrash2 from '~icons/lucide/trash-2'
import BaseButton from '@hive/ui/components/ui/BaseButton.vue'
import DrawerSheet from '@hive/ui/components/ui/DrawerSheet.vue'
import EmptyState from '@hive/ui/components/ui/EmptyState.vue'
import IconButton from '@hive/ui/components/ui/IconButton.vue'
import InlineError from '@hive/ui/components/ui/InlineError.vue'
import TextInput from '@hive/ui/components/ui/TextInput.vue'
import { dropClass, dropEdge, useDragReorder } from '../../composables/useDragReorder'
import { moveId, type OrderDropTarget } from '../../lib/listOrder'
import type { SavedTaskView } from '../../lib/taskViews'
import { useTaskViews } from '../../stores/useTaskViews'

const emit = defineEmits<{ close: [] }>()

const views = useTaskViews()
const draft = ref<SavedTaskView[]>(views.views.value.map((view) => ({ ...view })))

const changed = computed(() => JSON.stringify(draft.value) !== JSON.stringify(views.views.value))
const error = ref<string | null>(null)

function remove(id: string): void {
  draft.value = draft.value.filter((view) => view.id !== id)
}

function save(): void {
  const next = draft.value.map((view) => ({ ...view, name: view.name.trim() }))
  if (next.some((view) => !view.name)) {
    error.value = 'Every view needs a name.'
    return
  }
  views.replace(next)
  emit('close')
}

const drag = useDragReorder<string>({
  mime: 'application/x-hive-task-view',
  onDrop(dragged, target: OrderDropTarget) {
    const order = moveId(
      draft.value.map((view) => view.id),
      dragged,
      target,
    )
    if (!order) return
    const byId = new Map(draft.value.map((view) => [view.id, view]))
    draft.value = order.flatMap((id) => byId.get(id) ?? [])
  },
})
</script>

<template>
  <DrawerSheet
    title="Saved views"
    subtitle="Tasks"
    :icon="IconLayers"
    closable
    testid="tasks-views-drawer"
    :default-size="420"
    @close="emit('close')"
  >
    <p class="mb-2 text-small text-text-3">Drag to set the menu order.</p>
    <div class="flex flex-col">
      <div
        v-for="view in draft"
        :key="view.id"
        class="view-row relative flex items-center gap-1.5 border-b border-row py-1"
        :class="[dropClass(drag.target.value, view.id), { dragging: drag.dragging.value === view.id }]"
        data-testid="tasks-views-drawer-row"
        :data-view="view.id"
        @dragover.prevent="drag.over($event, { id: view.id, edge: dropEdge($event) })"
        @drop.prevent="drag.drop()"
      >
        <span
          class="grip"
          draggable="true"
          :aria-label="`Drag to reorder ${view.name}`"
          data-testid="tasks-views-drawer-grip"
          @dragstart="drag.start($event, view.id)"
          @dragend="drag.end()"
        >
          <IconGripVertical class="size-3.5" />
        </span>
        <div class="w-40 shrink-0">
          <TextInput
            v-model="view.name"
            size="sm"
            :aria-label="`Name of ${view.name}`"
            data-testid="tasks-views-drawer-name"
          />
        </div>
        <span class="min-w-0 flex-1 truncate px-1 font-mono text-caption text-text-4" :title="view.query">
          {{ view.query.trim() || 'No filter' }}
        </span>
        <IconButton
          :label="`Delete ${view.name}`"
          :icon="IconTrash2"
          tone="danger"
          data-testid="tasks-views-drawer-delete"
          @click="remove(view.id)"
        />
      </div>
    </div>
    <EmptyState
      v-if="!draft.length"
      variant="inline"
      class="py-3"
      message="No saved views. Search or filter the task list, then save it from the views menu."
      data-testid="tasks-views-drawer-empty"
    />

    <template #footer>
      <InlineError v-if="error" class="mb-2" :message="error" />
      <div class="flex justify-end gap-2.5">
        <BaseButton variant="secondary" size="sm" data-testid="tasks-views-drawer-cancel" @click="emit('close')"
          >Cancel</BaseButton
        >
        <BaseButton size="sm" :disabled="!changed" data-testid="tasks-views-drawer-save" @click="save">Save</BaseButton>
      </div>
    </template>
  </DrawerSheet>
</template>

<style scoped>
.view-row.dragging {
  opacity: 0.45;
}
.view-row::before,
.view-row::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  height: 0.125rem;
  border-radius: var(--radius-xs);
  background: var(--color-accent);
  opacity: 0;
  pointer-events: none;
}
.view-row::before {
  top: -1px;
}
.view-row::after {
  bottom: -1px;
}
.view-row.drop-before::before,
.view-row.drop-after::after {
  opacity: 1;
}
.grip {
  display: inline-flex;
  cursor: grab;
  color: var(--color-text-4);
}
.grip:hover {
  color: var(--color-text-2);
}
</style>
