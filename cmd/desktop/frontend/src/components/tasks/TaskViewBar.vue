<script setup lang="ts">
// The repository scope and the active view's conditions as chips under the
// Tasks filter row; absent when there are none.
import { proxyRefs, ref } from 'vue'
import IconX from '~icons/lucide/x'
import AppMenu from '@hive/ui/components/ui/AppMenu.vue'
import IconButton from '@hive/ui/components/ui/IconButton.vue'
import { describeTaskCondition, taskConditionQualifier } from '../../lib/taskViews'
import { useTasks } from '../../stores/useTasks'
import { useTaskViews } from '../../stores/useTaskViews'
import type { TaskViewMenus } from './useTaskViewMenus'

defineProps<{ menus: TaskViewMenus }>()
const views = proxyRefs(useTaskViews())
const { repoKey, setRepoKey } = useTasks()

const openChip = ref(-1)
const chipAnchors = ref<HTMLElement[]>([])

// The open menu ignores clicks inside its chip, remove button included, so it
// never closes itself here; keep openChip on the condition it was opened for.
function removeChip(index: number): void {
  if (openChip.value === index) openChip.value = -1
  else if (openChip.value > index) openChip.value--
  views.removeCondition(index)
}

function clear(): void {
  openChip.value = -1
  setRepoKey('')
  for (let index = views.draft.conditions.length - 1; index >= 0; index--) views.removeCondition(index)
}
</script>

<template>
  <div
    v-if="repoKey || views.draft.conditions.length"
    class="flex shrink-0 flex-wrap items-center gap-x-1 gap-y-1.5 border-b border-row bg-pane px-4 py-1.5"
    data-testid="tasks-view-bar"
  >
    <span v-if="repoKey" class="chip min-w-0" data-testid="tasks-view-repo-chip" :title="`Repository is ${repoKey}`">
      <span class="min-w-0 truncate">repo:{{ repoKey }}</span>
      <button
        type="button"
        class="chip-remove"
        aria-label="Show all repositories"
        data-testid="tasks-view-repo-chip-remove"
        @click="setRepoKey('')"
      >
        <IconX class="size-2.5" />
      </button>
    </span>
    <template v-for="(condition, index) in views.draft.conditions" :key="index">
      <button
        v-if="index > 0"
        type="button"
        class="joiner"
        :title="
          views.draft.match === 'all'
            ? 'Tasks match every filter. Click to match any.'
            : 'Tasks match any filter. Click to match every one.'
        "
        data-testid="tasks-view-match"
        @click="views.setMatch(views.draft.match === 'all' ? 'any' : 'all')"
      >
        {{ views.draft.match === 'all' ? 'and' : 'or' }}
      </button>
      <div ref="chipAnchors" class="relative flex min-w-0 max-w-full">
        <span class="chip min-w-0" data-testid="tasks-view-chip" :title="describeTaskCondition(condition)">
          <button
            type="button"
            class="min-w-0 cursor-pointer truncate"
            @click="openChip = openChip === index ? -1 : index"
          >
            {{ taskConditionQualifier(condition) }}
          </button>
          <button
            type="button"
            class="chip-remove"
            :aria-label="`Remove filter ${index + 1}`"
            data-testid="tasks-view-chip-remove"
            @click="removeChip(index)"
          >
            <IconX class="size-2.5" />
          </button>
        </span>
        <AppMenu
          v-if="openChip === index"
          align="start"
          :entries="menus.chipEntries(condition)"
          :ignore="[chipAnchors[index] ?? null]"
          testid="tasks-view-chip-menu"
          width="12rem"
          @close="openChip = -1"
          @select="(id) => menus.onChipSelect(index, id)"
        />
      </div>
    </template>
    <IconButton
      label="Clear filters"
      :icon="IconX"
      size="sm"
      class="ml-auto"
      data-testid="tasks-view-clear"
      @click="clear"
    />
  </div>
</template>

<style scoped>
.chip {
  display: inline-flex;
  max-width: 100%;
  height: 1.25rem;
  align-items: center;
  gap: 0.1875rem;
  border-radius: var(--radius-sm);
  background: var(--color-chip);
  padding: 0 0.25rem 0 0.375rem;
  font-size: 0.6875rem;
  line-height: 1;
  color: var(--color-text-2);
}
.joiner {
  cursor: pointer;
  padding: 0 1px;
  font-size: 0.6875rem;
  color: var(--color-text-4);
}
.joiner:hover {
  color: var(--color-text);
}
.chip-remove {
  display: inline-flex;
  cursor: pointer;
  color: var(--color-text-4);
}
.chip-remove:hover {
  color: var(--color-text);
}
</style>
