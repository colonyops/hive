<script setup lang="ts">
// A knowledge-graph view of the message bus: agents and topics are dots, a
// line joins every pair that exchanged messages on the loaded page, and the
// newest messages travel along their line as particles.
import { computed, ref, shallowRef, useId, watch } from 'vue'
import { useRafFn, usePreferredReducedMotion } from '@vueuse/core'
import EmptyState from '@hive/ui/components/ui/EmptyState.vue'
import { inboxAgent, messageGraph, type MessageNode } from '../../lib/messageGraph'
import { GRAPH_HEIGHT, GRAPH_WIDTH, layoutGraph, linkPath, type PlacedNode } from '../../lib/messageGraphLayout'
import type { Message } from '../../../bindings/github.com/colonyops/hive/internal/domain/messaging/models'

const props = defineProps<{ messages: readonly Message[] }>()
const emit = defineEmits<{ select: [node: MessageNode] }>()

const MAX_NODES = 24
const AMBIENT_MESSAGES = 24
const uid = useId()

const graph = computed(() => messageGraph(props.messages))
const shownIds = computed(
  () =>
    new Set(
      [...graph.value.nodes]
        .sort((a, b) => b.count - a.count || a.id.localeCompare(b.id))
        .slice(0, MAX_NODES)
        .map((node) => node.id),
    ),
)
const nodes = computed(() =>
  layoutGraph(
    graph.value.nodes.filter((node) => shownIds.value.has(node.id)),
    graph.value.edges,
  ),
)
const nodeById = computed(() => new Map(nodes.value.map((node) => [node.id, node])))
const edges = computed(() =>
  graph.value.edges.flatMap((edge) => {
    const source = nodeById.value.get(edge.source)
    const target = nodeById.value.get(edge.target)
    if (!source || !target) return []
    return [{ ...edge, pathId: `${uid}-edge-${edge.id.replace(/[^\w-]/g, '_')}`, d: linkPath(source, target) }]
  }),
)

function endpoints(message: Message): [string, string] {
  const recipient = inboxAgent(message.topic)
  return [
    `agent:${message.session_id || message.sender || ''}`,
    recipient ? `agent:${recipient}` : `topic:${message.topic}`,
  ]
}
const edgeIdOf = (message: Message) => JSON.stringify(endpoints(message))
const pathIdByEdge = computed(() => new Map(edges.value.map((edge) => [edge.id, edge.pathId])))

// The newest messages keep looping along their link so the graph shows where
// traffic flows right now. A message that arrived since the last poll gets one
// bright pass of its own. Positions come from the frame loop rather than SMIL:
// WebKit pauses SMIL at time zero in a hidden window, which parks every
// particle at the SVG origin.
const LOOP_MS = 3000
const FRESH_MS = 1600
const ambient = computed(() =>
  props.messages.slice(0, AMBIENT_MESSAGES).flatMap((message, index) => {
    const pathId = pathIdByEdge.value.get(edgeIdOf(message))
    return pathId ? [{ key: `a-${message.id}`, pathId, offset: (index * 0.37) % 1 }] : []
  }),
)
const seen = new Set<string>()
let arrivals: { key: string; pathId: string; at: number }[] = []
watch(
  () => props.messages,
  (messages) => {
    const firstLoad = seen.size === 0
    const added = messages.filter((message) => !seen.has(message.id))
    for (const message of messages) seen.add(message.id)
    if (firstLoad) return
    const now = performance.now()
    for (const message of added) {
      const pathId = pathIdByEdge.value.get(edgeIdOf(message))
      if (pathId) arrivals.push({ key: `f-${message.id}`, pathId, at: now })
    }
  },
  { immediate: true },
)

interface Particle {
  key: string
  x: number
  y: number
  fresh: boolean
}
const particles = shallowRef<Particle[]>([])
const svg = ref<SVGSVGElement | null>(null)
const reducedMotion = usePreferredReducedMotion()

function pointOn(pathId: string, t: number): { x: number; y: number } | null {
  const path = svg.value?.getElementById(pathId) as SVGPathElement | null
  if (!path || typeof path.getTotalLength !== 'function') return null
  const point = path.getPointAtLength(path.getTotalLength() * t)
  return { x: point.x, y: point.y }
}

useRafFn(({ timestamp }) => {
  if (reducedMotion.value === 'reduce') {
    if (particles.value.length) particles.value = []
    return
  }
  const next: Particle[] = []
  for (const particle of ambient.value) {
    const point = pointOn(particle.pathId, (timestamp / LOOP_MS + particle.offset) % 1)
    if (point) next.push({ key: particle.key, ...point, fresh: false })
  }
  arrivals = arrivals.filter((arrival) => timestamp - arrival.at < FRESH_MS)
  for (const arrival of arrivals) {
    const point = pointOn(arrival.pathId, Math.max(0, timestamp - arrival.at) / FRESH_MS)
    if (point) next.push({ key: arrival.key, ...point, fresh: true })
  }
  particles.value = next
})

// ── Hover ──────────────────────────────────────────────────────────────────
const container = ref<HTMLElement | null>(null)
const hovered = ref<PlacedNode | null>(null)
const tipAt = ref({ x: 0, y: 0 })

function showTip(node: PlacedNode, event: Event): void {
  const box = container.value?.getBoundingClientRect()
  const dot = (event.currentTarget as Element).getBoundingClientRect()
  hovered.value = node
  if (box) tipAt.value = { x: dot.left + dot.width / 2 - box.left, y: dot.top - box.top }
}

const neighbours = computed(() => {
  const id = hovered.value?.id
  if (!id) return null
  const set = new Set([id])
  for (const edge of edges.value) {
    if (edge.source === id) set.add(edge.target)
    if (edge.target === id) set.add(edge.source)
  }
  return set
})
const dimmed = (id: string) => neighbours.value !== null && !neighbours.value.has(id)
const edgeLit = (source: string, target: string) =>
  hovered.value !== null && (source === hovered.value.id || target === hovered.value.id)

const details = computed(() => {
  const node = hovered.value
  if (!node) return null
  let sent = 0
  let received = 0
  let last: Message | null = null
  const peers = new Map<string, number>()
  for (const message of props.messages) {
    const [source, target] = endpoints(message)
    if (source !== node.id && target !== node.id) continue
    last ??= message
    if (source === node.id) sent++
    if (target === node.id) received++
    const peer = source === node.id ? target : source
    if (peer !== node.id) peers.set(peer, (peers.get(peer) ?? 0) + 1)
  }
  const top = [...peers.entries()]
    .sort((a, b) => b[1] - a[1])
    .slice(0, 3)
    .map(([id, count]) => ({ label: id.slice(id.indexOf(':') + 1) || 'Unknown sender', count }))
  return { sent, received, top, last }
})

function select(node: PlacedNode): void {
  if (node.value) emit('select', node)
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col bg-app" data-testid="messages-graph">
    <div class="flex shrink-0 items-center gap-4 border-b border-row px-5 py-2 text-caption text-text-3">
      <span class="flex items-center gap-1.5"><span class="size-2 rounded-full bg-accent" />Agent</span>
      <span class="flex items-center gap-1.5"><span class="size-2 rounded-full bg-node-teal" />Topic</span>
      <span class="text-text-4">Lines show published messages, not reads. Click a dot to filter the queue.</span>
      <span v-if="graph.nodes.length > MAX_NODES" class="ml-auto text-text-4"
        >Showing the {{ MAX_NODES }} busiest of {{ graph.nodes.length }}</span
      >
    </div>
    <EmptyState v-if="!nodes.length" message="No communication to show." class="m-auto" />
    <div
      v-else
      ref="container"
      class="message-graph relative min-h-0 flex-1 overflow-hidden select-none"
      @dragstart.prevent
    >
      <svg
        ref="svg"
        class="absolute inset-0 h-full w-full"
        :viewBox="`0 0 ${GRAPH_WIDTH} ${GRAPH_HEIGHT}`"
        preserveAspectRatio="xMidYMid meet"
        role="img"
        aria-label="Communication graph"
      >
        <defs>
          <radialGradient :id="`${uid}-glow`">
            <stop offset="0%" stop-color="currentColor" stop-opacity="0.35" />
            <stop offset="100%" stop-color="currentColor" stop-opacity="0" />
          </radialGradient>
        </defs>

        <g fill="none">
          <g v-for="edge in edges" :key="edge.id" data-testid="messages-graph-edge">
            <title>{{ edge.count }} {{ edge.count === 1 ? 'message' : 'messages' }}</title>
            <path
              :id="edge.pathId"
              :d="edge.d"
              class="transition-[stroke,stroke-opacity] duration-200"
              :class="edgeLit(edge.source, edge.target) ? 'stroke-accent' : 'stroke-text-4'"
              :stroke-opacity="
                edgeLit(edge.source, edge.target) ? 0.9 : dimmed(edge.source) || dimmed(edge.target) ? 0.08 : 0.35
              "
              :stroke-width="Math.min(0.8 + Math.log2(edge.count + 1) * 0.6, 3)"
            />
          </g>
        </g>

        <g class="pointer-events-none" aria-hidden="true" data-testid="messages-graph-particles">
          <circle
            v-for="particle in particles"
            :key="particle.key"
            :cx="particle.x"
            :cy="particle.y"
            :r="particle.fresh ? 4 : 2"
            :class="particle.fresh ? 'fill-accent' : 'fill-text-2'"
            :opacity="particle.fresh ? 1 : 0.6"
          />
        </g>

        <g
          v-for="node in nodes"
          :key="node.id"
          class="cursor-pointer outline-none transition-opacity duration-200"
          :class="node.kind === 'topic' ? 'text-node-teal' : 'text-accent'"
          :opacity="dimmed(node.id) ? 0.25 : 1"
          role="button"
          tabindex="0"
          :aria-label="`${node.kind === 'topic' ? 'Topic' : 'Agent'} ${node.label}, ${node.count} messages. Filter the queue.`"
          data-testid="messages-graph-node"
          @pointerenter="showTip(node, $event)"
          @pointerleave="hovered = null"
          @focus="showTip(node, $event)"
          @blur="hovered = null"
          @click="select(node)"
          @keydown.enter.prevent="select(node)"
          @keydown.space.prevent="select(node)"
        >
          <circle :cx="node.x" :cy="node.y" :r="node.r * 3" :fill="`url(#${uid}-glow)`" />
          <circle
            :cx="node.x"
            :cy="node.y"
            :r="hovered?.id === node.id ? node.r + 2 : node.r"
            fill="currentColor"
            class="transition-[r] duration-150"
          />
          <circle
            :cx="node.x"
            :cy="node.y"
            :r="node.r + 4"
            fill="none"
            stroke="currentColor"
            stroke-opacity="0.25"
            class="focus-ring"
          />
          <text
            :x="node.x"
            :y="node.y + node.r + 16"
            text-anchor="middle"
            class="pointer-events-none fill-text-2 font-mono text-caption"
            :class="hovered?.id === node.id ? 'fill-text' : ''"
          >
            {{ node.label.length > 24 ? `${node.label.slice(0, 23)}…` : node.label }}
          </text>
        </g>
      </svg>

      <div
        v-if="hovered && details"
        class="pointer-events-none absolute z-10 w-64 -translate-x-1/2 -translate-y-full rounded-lg border border-card bg-raised px-3 py-2.5 shadow-popover"
        :style="{ left: `${tipAt.x}px`, top: `${tipAt.y - 10}px` }"
        data-testid="messages-graph-tooltip"
      >
        <div class="flex items-center gap-2">
          <span class="size-2 rounded-full" :class="hovered.kind === 'topic' ? 'bg-node-teal' : 'bg-accent'" />
          <span class="min-w-0 flex-1 truncate font-mono text-small text-text">{{ hovered.label }}</span>
          <span class="text-micro uppercase tracking-wide text-text-4">{{ hovered.kind }}</span>
        </div>
        <div class="mt-1.5 flex gap-3 font-mono text-caption text-text-3">
          <span v-if="hovered.kind === 'agent'">{{ details.sent }} sent</span>
          <span>{{ details.received }} received</span>
        </div>
        <div v-if="details.top.length" class="mt-1.5 text-caption text-text-3">
          <div v-for="peer in details.top" :key="peer.label" class="flex justify-between gap-2">
            <span class="truncate font-mono">{{ peer.label }}</span
            ><span class="font-mono text-text-4">{{ peer.count }}</span>
          </div>
        </div>
        <p
          v-if="details.last"
          class="mt-1.5 line-clamp-2 break-all border-t border-row pt-1.5 text-caption text-text-2"
        >
          {{ details.last.payload }}
        </p>
      </div>
    </div>
  </div>
</template>

<style scoped>
.message-graph {
  background-image: radial-gradient(var(--color-canvas-dot) 1px, transparent 1px);
  background-size: 22px 22px;
}
.focus-ring {
  opacity: 0;
}
[role='button']:focus-visible .focus-ring {
  opacity: 1;
  stroke-opacity: 0.9;
}
</style>
