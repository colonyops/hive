<script setup lang="ts">
// The Tasks search box, which holds the whole filter as a query. It looks like
// SearchField's boxed variant; the difference is the highlighting. The input's
// own text is transparent and a mirror under it draws the same characters in
// colour, so the caret, selection, and editing stay the browser's.
import { computed, ref } from 'vue'
import IconSearch from '~icons/lucide/search'
import { highlightTaskQuery } from '../../lib/taskViews'

defineProps<{ placeholder?: string; ariaLabel?: string; testid?: string }>()
const model = defineModel<string>({ default: '' })

const input = ref<HTMLInputElement | null>(null)
const scrollLeft = ref(0)
const segments = computed(() => highlightTaskQuery(model.value))

function onInput(event: Event): void {
  model.value = (event.target as HTMLInputElement).value
  syncScroll()
}

function syncScroll(): void {
  scrollLeft.value = input.value?.scrollLeft ?? 0
}

// Escape with text only clears, and stops there so an overlay under the field
// stays open, as SearchField does.
function onKeydown(event: KeyboardEvent): void {
  if (event.key !== 'Escape' || !model.value) return
  event.stopPropagation()
  event.preventDefault()
  model.value = ''
}

defineExpose({ focus: () => input.value?.focus() })
</script>

<template>
  <label
    class="flex items-center gap-2 rounded-lg border border-strong bg-app px-2.5 py-1.5 focus-within:border-accent"
  >
    <IconSearch class="size-3.5 shrink-0" :class="model ? 'text-text-3' : 'text-text-4'" />
    <span class="relative flex min-w-0 flex-1 items-center">
      <span
        aria-hidden="true"
        class="pointer-events-none absolute inset-0 flex items-center overflow-hidden text-small whitespace-pre"
        data-testid="tasks-search-highlight"
      >
        <span :style="{ transform: `translateX(${-scrollLeft}px)` }"
          ><span
            v-for="(segment, index) in segments"
            :key="index"
            :class="{
              'text-accent': segment.kind === 'key',
              'text-text-3 underline decoration-dotted underline-offset-2': segment.kind === 'unknown',
              'text-text': segment.kind === 'value' || segment.kind === 'word',
            }"
            :data-kind="segment.kind"
            >{{ segment.text }}</span
          ></span
        >
      </span>
      <input
        ref="input"
        :value="model"
        type="text"
        :placeholder="placeholder"
        :aria-label="ariaLabel"
        autocapitalize="off"
        autocorrect="off"
        spellcheck="false"
        class="relative w-full min-w-0 bg-transparent text-small text-transparent caret-text outline-none placeholder:text-text-4"
        :data-testid="testid"
        @input="onInput"
        @scroll="syncScroll"
        @keyup="syncScroll"
        @click="syncScroll"
        @keydown="onKeydown"
      />
    </span>
  </label>
</template>
