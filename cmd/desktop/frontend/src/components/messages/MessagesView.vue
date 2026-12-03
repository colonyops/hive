<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import IconRefreshCw from '~icons/lucide/refresh-cw'
import IconCopy from '~icons/lucide/copy'
import IconList from '~icons/lucide/list'
import IconNetwork from '~icons/lucide/waypoints'
import IconX from '~icons/lucide/x'
import AppSelect from '@hive/ui/components/ui/AppSelect.vue'
import IconButton from '@hive/ui/components/ui/IconButton.vue'
import SearchField from '@hive/ui/components/ui/SearchField.vue'
import SegmentedControl from '@hive/ui/components/ui/SegmentedControl.vue'
import ViewHeader from '@hive/ui/components/ui/ViewHeader.vue'
import { useClipboard } from '@hive/ui/composables/useClipboard'
import { useMessageBrowser } from '../../composables/useMessageBrowser'
import { inboxAgent, type MessageNode } from '../../lib/messageGraph'
import { TASK_CONTROL_CLASS } from '../tasks/taskControlClass'
import MessageGraph from './MessageGraph.vue'

const {
  query,
  topic,
  sender,
  participant,
  kind,
  live,
  rows,
  topics,
  more,
  loading,
  loaded,
  error,
  reload,
  older,
  newer,
  newest,
  clearFilters,
  hasNewer,
} = useMessageBrowser()
const view = ref('queue')
const selectedId = ref('')
const listId = useId()
const listElement = ref<HTMLElement | null>(null)
const selected = computed(() => rows.value.find((row) => row.id === selectedId.value) ?? null)
const topicOptions = computed(() => [
  { value: '', label: 'All topics' },
  ...topics.value.map((name) => ({ value: name, label: name })),
])
const kindOptions = [
  { value: 'all', label: 'All' },
  { value: 'direct', label: 'Direct' },
  { value: 'topic', label: 'Topics' },
]
const viewOptions = [
  { value: 'queue', label: 'Queue', title: 'Queue' },
  { value: 'graph', label: 'Graph', title: 'Graph' },
]
const filtering = computed(
  () => !!(query.value || topic.value || sender.value || participant.value || kind.value !== 'all'),
)
const { copy, copied } = useClipboard()
watch(rows, (messages) => {
  if (!messages.some((row) => row.id === selectedId.value)) selectedId.value = messages[0]?.id ?? ''
})
function selectNode(node: MessageNode): void {
  if (node.kind === 'topic') topic.value = node.value
  else participant.value = node.value
  view.value = 'queue'
}
function moveSelection(event: KeyboardEvent): void {
  if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
  event.preventDefault()
  const index = rows.value.findIndex((row) => row.id === selectedId.value)
  const next =
    event.key === 'Home'
      ? 0
      : event.key === 'End'
        ? rows.value.length - 1
        : Math.max(0, Math.min(rows.value.length - 1, index + (event.key === 'ArrowDown' ? 1 : -1)))
  selectedId.value = rows.value[next]?.id ?? ''
  void nextTick(() => {
    listElement.value?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' })
  })
}
</script>

<template>
  <div class="flex h-full min-h-0 min-w-0 flex-1 flex-col" data-testid="messages-view">
    <ViewHeader class="overflow-x-auto">
      <template #title>
        <SegmentedControl
          v-model="view"
          variant="compact"
          size="sm"
          :options="viewOptions"
          aria-label="Message view"
          testid="messages-view-mode"
          class="shrink-0"
        >
          <template #option="{ option }">
            <component :is="option.value === 'graph' ? IconNetwork : IconList" class="size-3.5" aria-hidden="true" />
          </template>
        </SegmentedControl>
        <div class="flex min-w-max flex-1 items-center gap-2.5" data-testid="messages-filters">
          <SearchField
            v-model="query"
            placeholder="Search messages, topics, or agents…"
            aria-label="Search messages"
            testid="messages-search"
            class="h-7 min-w-40 max-w-xl flex-1"
          />
          <AppSelect
            v-model="topic"
            :options="topicOptions"
            searchable
            size="sm"
            aria-label="Filter topic"
            testid="messages-topic"
            class="max-w-56"
          />
          <SearchField
            v-model="sender"
            placeholder="Sender"
            aria-label="Filter exact sender"
            testid="messages-sender"
            class="h-7 w-32"
          />
          <button
            v-if="participant"
            type="button"
            class="gap-1.5 px-2"
            :class="[TASK_CONTROL_CLASS, 'border-accent']"
            :title="`Showing messages to or from ${participant}. Click to remove.`"
            data-testid="messages-clear-participant"
            @click="participant = ''"
          >
            <span class="size-1.5 rounded-full bg-accent" aria-hidden="true" />
            <span class="max-w-40 truncate font-mono">{{ participant }}</span>
            <IconX class="size-3 text-text-3" aria-hidden="true" />
          </button>
          <button
            v-if="filtering"
            type="button"
            class="px-2 text-text-3 hover:text-text"
            :class="[TASK_CONTROL_CLASS, 'border-transparent bg-transparent']"
            data-testid="messages-clear"
            @click="clearFilters"
          >
            Clear
          </button>
          <div class="flex-1" />
          <SegmentedControl
            v-model="kind"
            class="shrink-0"
            variant="compact"
            size="sm"
            :options="kindOptions"
            aria-label="Message type"
            testid="messages-kind"
          />
          <button
            type="button"
            class="gap-1.5 px-2"
            :class="[TASK_CONTROL_CLASS, 'border-strong']"
            :aria-pressed="live"
            :title="live ? 'Pause live refresh' : 'Resume live refresh'"
            data-testid="messages-live"
            @click="live = !live"
          >
            <span
              class="size-1.5 rounded-full"
              :class="live && !hasNewer ? 'animate-pulse bg-severity-success' : 'bg-text-4'"
              aria-hidden="true"
            />{{ live ? 'Live' : 'Paused' }}
          </button>
        </div>
        <IconButton
          label="Refresh messages"
          :icon="IconRefreshCw"
          :busy="loading"
          data-testid="messages-refresh"
          @click="reload"
        />
      </template>
    </ViewHeader>

    <div
      v-if="error"
      class="shrink-0 border-b border-severity-error-border bg-severity-error-tint px-5 py-2 text-xs text-severity-error"
      role="alert"
      data-testid="messages-error"
    >
      {{ error }}
    </div>

    <MessageGraph v-if="view === 'graph'" :messages="rows" @select="selectNode" />
    <div v-else-if="!loaded" class="flex flex-1 items-center justify-center bg-app font-mono text-xs text-text-4">
      Loading messages…
    </div>
    <div
      v-else-if="!rows.length"
      class="flex flex-1 flex-col items-center justify-center gap-2 bg-app px-10 text-center"
      data-testid="messages-empty"
    >
      <template v-if="error">
        <div class="text-body text-text-3">Messages could not be loaded. Try Refresh.</div>
      </template>
      <template v-else-if="filtering">
        <div class="font-mono text-xs text-text-4">No messages match these filters.</div>
      </template>
      <template v-else>
        <div class="text-body text-text-3">No messages yet.</div>
        <p class="text-xs text-text-4">
          Messages published by agents and actions appear here. Agents send them with
          <code class="rounded bg-chip px-1 py-0.5 font-mono text-caption text-text-3">hive msg</code>.
        </p>
      </template>
    </div>
    <div v-else class="flex min-h-0 flex-1">
      <div
        ref="listElement"
        class="hive-scroll min-h-0 min-w-0 flex-1 overflow-y-auto bg-app"
        role="listbox"
        :aria-activedescendant="selectedId ? `${listId}-${selectedId}` : undefined"
        aria-label="Messages"
        data-testid="messages-list"
        tabindex="0"
        @keydown="moveSelection"
      >
        <div
          v-for="message in rows"
          :id="`${listId}-${message.id}`"
          :key="message.id"
          role="option"
          :aria-selected="selectedId === message.id"
          class="flex h-9 min-w-0 cursor-pointer items-center gap-3 border-b border-row px-4 text-body transition-colors"
          :class="
            selectedId === message.id ? 'bg-selection text-text' : 'text-text-2 hover:bg-row-hover hover:text-text'
          "
          data-testid="messages-row"
          @click="selectedId = message.id"
        >
          <time
            class="w-16 shrink-0 font-mono text-caption text-text-4"
            :datetime="message.created_at"
            :title="new Date(message.created_at).toLocaleString()"
            >{{
              new Date(message.created_at).toLocaleTimeString([], {
                hour: '2-digit',
                minute: '2-digit',
                second: '2-digit',
              })
            }}</time
          >
          <span class="w-32 shrink-0 truncate font-mono text-caption text-text">{{
            message.session_id || message.sender || 'Unknown'
          }}</span>
          <span
            class="flex w-44 shrink-0 items-center gap-1.5 truncate font-mono text-caption"
            :class="inboxAgent(message.topic) ? 'text-accent' : 'text-node-teal'"
          >
            <span aria-hidden="true" class="text-text-4">→</span>
            <span class="truncate">{{ inboxAgent(message.topic) ?? message.topic }}</span>
          </span>
          <span class="min-w-0 flex-1 truncate">{{ message.payload }}</span>
        </div>
      </div>
      <aside
        v-if="selected"
        class="flex w-[26rem] shrink-0 flex-col overflow-hidden border-l border-row bg-pane"
        data-testid="messages-detail"
      >
        <div class="flex h-11 shrink-0 items-center gap-2 border-b border-row px-4">
          <span class="min-w-0 flex-1 truncate font-mono text-caption text-text-3">{{ selected.id }}</span>
          <IconButton
            :label="copied ? 'Copied' : 'Copy payload'"
            :icon="IconCopy"
            data-testid="messages-copy"
            @click="copy(selected.payload)"
          />
        </div>
        <div class="hive-scroll min-h-0 flex-1 overflow-y-auto">
          <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 border-b border-row px-4 py-3 text-small">
            <dt class="text-text-3">From</dt>
            <dd class="break-all font-mono text-text">{{ selected.sender || 'Unknown' }}</dd>
            <template v-if="selected.session_id && selected.session_id !== selected.sender">
              <dt class="text-text-3">Session</dt>
              <dd class="break-all font-mono text-text">{{ selected.session_id }}</dd>
            </template>
            <template v-if="inboxAgent(selected.topic)">
              <dt class="text-text-3">To</dt>
              <dd class="break-all font-mono text-accent">{{ inboxAgent(selected.topic) }}</dd>
            </template>
            <dt class="text-text-3">Topic</dt>
            <dd class="break-all font-mono text-text-2">{{ selected.topic }}</dd>
            <dt class="text-text-3">Published</dt>
            <dd class="text-text-2">{{ new Date(selected.created_at).toLocaleString() }}</dd>
          </dl>
          <pre
            class="whitespace-pre-wrap break-words px-4 py-3 font-mono text-small leading-relaxed text-text"
            data-testid="messages-payload"
            >{{ selected.payload }}</pre>
        </div>
      </aside>
    </div>

    <div
      class="flex h-9 shrink-0 items-center gap-2 border-t border-row bg-app px-4 font-mono text-caption text-text-4"
    >
      <span>{{ rows.length }} on this page · newest first · read-only</span>
      <span v-if="hasNewer" class="text-text-3">· viewing history, live refresh paused</span>
      <div class="flex-1" />
      <button
        v-if="hasNewer"
        type="button"
        class="px-2"
        :class="[TASK_CONTROL_CLASS, 'border-strong']"
        :disabled="loading"
        data-testid="messages-newest"
        @click="newest"
      >
        Newest
      </button>
      <button
        type="button"
        class="px-2 disabled:cursor-default disabled:opacity-40"
        :class="[TASK_CONTROL_CLASS, 'border-strong']"
        :disabled="!hasNewer || loading"
        data-testid="messages-newer"
        @click="newer"
      >
        Newer
      </button>
      <button
        type="button"
        class="px-2 disabled:cursor-default disabled:opacity-40"
        :class="[TASK_CONTROL_CLASS, 'border-strong']"
        :disabled="!more || loading"
        data-testid="messages-older"
        @click="older"
      >
        Older
      </button>
    </div>
  </div>
</template>
