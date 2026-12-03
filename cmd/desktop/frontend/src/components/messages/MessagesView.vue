<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import IconRefreshCw from '~icons/lucide/refresh-cw'
import IconCopy from '~icons/lucide/copy'
import AppSelect from '@hive/ui/components/ui/AppSelect.vue'
import BaseButton from '@hive/ui/components/ui/BaseButton.vue'
import EmptyState from '@hive/ui/components/ui/EmptyState.vue'
import IconButton from '@hive/ui/components/ui/IconButton.vue'
import InlineError from '@hive/ui/components/ui/InlineError.vue'
import SearchField from '@hive/ui/components/ui/SearchField.vue'
import SegmentedControl from '@hive/ui/components/ui/SegmentedControl.vue'
import Spinner from '@hive/ui/components/ui/Spinner.vue'
import ViewHeader from '@hive/ui/components/ui/ViewHeader.vue'
import { useClipboard } from '@hive/ui/composables/useClipboard'
import { useMessageBrowser } from '../../composables/useMessageBrowser'
import { inboxAgent, type MessageNode } from '../../lib/messageGraph'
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
  { value: 'all', label: 'All messages' },
  { value: 'direct', label: 'Agent inboxes' },
  { value: 'topic', label: 'Other topics' },
]
const viewOptions = [
  { value: 'queue', label: 'Queue' },
  { value: 'graph', label: 'Graph' },
]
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
    <ViewHeader>
      <template #title>
        <span class="text-body font-semibold text-text">Messages</span>
        <span class="text-caption text-text-3">Shared message bus</span>
        <div class="ml-auto flex items-center gap-2">
          <SegmentedControl
            v-model="view"
            :options="viewOptions"
            variant="compact"
            aria-label="Message view"
            testid="messages-view-mode"
          />
          <BaseButton
            variant="ghost"
            size="xs"
            :aria-pressed="live"
            data-testid="messages-live"
            @click="live = !live"
            >{{ live ? 'Live' : 'Paused' }}</BaseButton
          >
          <IconButton
            label="Refresh messages"
            :icon="IconRefreshCw"
            :disabled="loading"
            data-testid="messages-refresh"
            @click="reload"
          />
        </div>
      </template>
    </ViewHeader>
    <div class="flex shrink-0 flex-wrap items-center gap-2 border-b border-row bg-sidebar px-5 py-2.5">
      <SearchField
        v-model="query"
        placeholder="Search messages, topics, or agents…"
        aria-label="Search messages"
        class="min-w-48 flex-1"
        testid="messages-search"
      />
      <AppSelect
        v-model="topic"
        :options="topicOptions"
        searchable
        size="sm"
        aria-label="Filter topic"
        testid="messages-topic"
        class="max-w-64"
      />
      <AppSelect v-model="kind" :options="kindOptions" size="sm" aria-label="Message type" testid="messages-kind" />
      <SearchField
        v-model="sender"
        placeholder="Exact sender…"
        aria-label="Filter exact sender"
        class="w-40"
        testid="messages-sender"
      />
      <BaseButton
        v-if="query || topic || sender || participant || kind !== 'all'"
        variant="ghost"
        size="xs"
        data-testid="messages-clear"
        @click="clearFilters"
        >Clear filters</BaseButton
      >
    </div>
    <div v-if="participant" class="flex items-center gap-2 border-b border-row px-5 py-2 text-small text-text-2">
      Participant: <span class="font-mono">{{ participant }}</span>
      <BaseButton variant="ghost" size="xs" data-testid="messages-clear-participant" @click="participant = ''"
        >Remove</BaseButton
      >
    </div>
    <InlineError v-if="error" :message="error" class="mx-5 mt-3" testid="messages-error" />
    <div class="flex items-center justify-between border-b border-row px-5 py-2 text-caption text-text-3">
      <span>{{ rows.length }} messages on this page · newest first · read-only</span>
      <span v-if="hasNewer">Viewing history. Live refresh resumes on the newest page.</span>
      <Spinner v-if="loading" class="h-3 w-3" />
    </div>
    <MessageGraph v-if="view === 'graph'" :messages="rows" @select="selectNode" />
    <div v-else-if="!loaded && loading" class="flex flex-1 items-center justify-center"><Spinner /></div>
    <EmptyState
      v-else-if="!rows.length"
      :message="
        error
          ? 'Messages could not be loaded. Try Refresh.'
          : query || topic || sender || participant || kind !== 'all'
            ? 'No messages match these filters.'
            : 'No messages yet. Messages published by agents and actions appear here.'
      "
      class="m-auto"
      data-testid="messages-empty"
    />
    <div v-else class="flex min-h-0 flex-1">
      <div
        ref="listElement"
        class="w-2/5 min-w-64 overflow-y-auto border-r border-row"
        role="listbox"
        :aria-activedescendant="selectedId ? `${listId}-${selectedId}` : undefined"
        aria-label="Messages"
        data-testid="messages-list"
        tabindex="0"
        @keydown="moveSelection"
      >
        <button
          v-for="message in rows"
          :key="message.id"
          :id="`${listId}-${message.id}`"
          :tabindex="-1"
          type="button"
          role="option"
          :aria-selected="selectedId === message.id"
          class="flex w-full flex-col gap-1 border-b border-row px-5 py-3 text-left hover:bg-hover"
          :class="selectedId === message.id ? 'bg-chip' : ''"
          data-testid="messages-row"
          @click="selectedId = message.id"
        >
          <span class="flex w-full items-center justify-between gap-3 text-caption text-text-3"
            ><span class="truncate font-mono">{{ message.sender || message.session_id || 'Unknown sender' }}</span
            ><time
              class="shrink-0"
              :datetime="message.created_at"
              :title="new Date(message.created_at).toLocaleString()"
              >{{ new Date(message.created_at).toLocaleTimeString() }}</time
            ></span
          >
          <span class="w-full truncate font-mono text-caption text-accent">{{ message.topic }}</span>
          <span class="line-clamp-2 break-all text-small text-text-2">{{ message.payload }}</span>
        </button>
      </div>
      <div v-if="selected" class="min-w-0 flex-1 overflow-auto" data-testid="messages-detail">
        <div class="flex items-start justify-between gap-4 border-b border-row px-5 py-4">
          <dl class="grid min-w-0 grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-small">
            <dt class="text-text-3">Topic</dt>
            <dd class="break-all font-mono text-text">{{ selected.topic }}</dd>
            <dt class="text-text-3">Sender</dt>
            <dd class="break-all font-mono text-text">{{ selected.sender || 'Unknown' }}</dd>
            <dt v-if="selected.session_id" class="text-text-3">Session</dt>
            <dd v-if="selected.session_id" class="break-all font-mono text-text">{{ selected.session_id }}</dd>
            <dt v-if="inboxAgent(selected.topic)" class="text-text-3">Recipient</dt>
            <dd v-if="inboxAgent(selected.topic)" class="break-all font-mono text-text">
              {{ inboxAgent(selected.topic) }}
            </dd>
            <dt class="text-text-3">Published</dt>
            <dd class="text-text-2">{{ new Date(selected.created_at).toLocaleString() }}</dd>
            <dt class="text-text-3">Message ID</dt>
            <dd class="font-mono text-text-3">{{ selected.id }}</dd>
          </dl>
          <IconButton
            :label="copied ? 'Copied' : 'Copy payload'"
            :icon="IconCopy"
            data-testid="messages-copy"
            @click="copy(selected.payload)"
          />
        </div>
        <pre
          class="whitespace-pre-wrap break-words px-5 py-4 font-mono text-small leading-relaxed text-text"
          data-testid="messages-payload"
          >{{ selected.payload }}</pre>
      </div>
    </div>
    <div class="flex shrink-0 items-center justify-end gap-2 border-t border-row px-5 py-2">
      <BaseButton
        v-if="hasNewer"
        variant="ghost"
        size="xs"
        :disabled="loading"
        data-testid="messages-newest"
        @click="newest"
        >Newest</BaseButton
      >
      <BaseButton
        variant="secondary"
        size="xs"
        :disabled="!hasNewer || loading"
        data-testid="messages-newer"
        @click="newer"
        >Newer</BaseButton
      >
      <BaseButton variant="secondary" size="xs" :disabled="!more || loading" data-testid="messages-older" @click="older"
        >Older</BaseButton
      >
    </div>
  </div>
</template>
