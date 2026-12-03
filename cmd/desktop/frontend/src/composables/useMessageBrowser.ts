import { computed, ref, watch } from 'vue'
import { useIntervalFn, watchDebounced } from '@vueuse/core'
import { Browse } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/messagesservice'
import type { BrowseFilter } from '../../bindings/github.com/colonyops/hive/internal/domain/messaging/models'
import { useResource } from '../stores/useResource'

export function useMessageBrowser() {
  const query = ref('')
  const topic = ref('')
  const sender = ref('')
  const participant = ref('')
  const kind = ref('all')
  const live = ref(true)
  const beforeId = ref('')
  const beforeCreatedAt = ref<string | undefined>()
  const history = ref<{ id: string; at?: string }[]>([])
  const filter = computed<BrowseFilter>(() => ({
    query: query.value,
    topic: topic.value,
    sender: sender.value,
    participant: participant.value,
    kind: kind.value,
    beforeId: beforeId.value,
    beforeCreatedAt: beforeCreatedAt.value,
    limit: 200,
  }))
  const filterKey = computed(() => JSON.stringify(filter.value))
  const resource = useResource<{ key: string; page: Awaited<ReturnType<typeof Browse>> }>(
    async () => {
      const key = filterKey.value
      const page = await Browse(filter.value)
      return { key, page }
    },
    {
      initial: { key: '', page: { messages: [], topics: [], more: false } },
      errorFallback: 'Could not load messages.',
    },
  )
  const rows = computed(() =>
    resource.data.value.key === filterKey.value ? (resource.data.value.page.messages ?? []) : [],
  )
  const more = computed(() => resource.data.value.key === filterKey.value && resource.data.value.page.more)
  const topics = computed(() => resource.data.value.page.topics ?? [])

  function newest(): void {
    beforeId.value = ''
    beforeCreatedAt.value = undefined
    history.value = []
    void resource.reload()
  }
  function older(): void {
    const last = rows.value.at(-1)
    if (!last || !more.value || resource.loading.value) return
    history.value = [...history.value, { id: beforeId.value, at: beforeCreatedAt.value }]
    beforeId.value = last.id
    beforeCreatedAt.value = last.created_at
    void resource.reload()
  }
  function newer(): void {
    if (!history.value.length || resource.loading.value) return
    const previous = history.value.at(-1)
    beforeId.value = previous?.id ?? ''
    beforeCreatedAt.value = previous?.at
    history.value = history.value.slice(0, -1)
    void resource.reload()
  }
  function clearFilters(): void {
    query.value = ''
    topic.value = ''
    sender.value = ''
    participant.value = ''
    kind.value = 'all'
  }

  watch(
    [query, topic, sender, participant, kind],
    () => {
      beforeId.value = ''
      beforeCreatedAt.value = undefined
      history.value = []
    },
    { flush: 'sync' },
  )
  watchDebounced(
    [query, topic, sender, participant, kind],
    () => {
      void resource.reload()
    },
    { debounce: 200 },
  )
  useIntervalFn(() => {
    if (live.value && !beforeId.value && !resource.loading.value) void resource.reload()
  }, 3000)
  void resource.reload()

  return {
    query,
    topic,
    sender,
    participant,
    kind,
    live,
    rows,
    topics,
    more,
    loading: resource.loading,
    loaded: resource.loaded,
    error: resource.error,
    reload: resource.reload,
    older,
    newer,
    newest,
    clearFilters,
    hasNewer: computed(() => history.value.length > 0),
  }
}
