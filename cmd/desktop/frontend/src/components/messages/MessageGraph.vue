<script setup lang="ts">
import { computed, useId } from 'vue'
import EmptyState from '@hive/ui/components/ui/EmptyState.vue'
import { messageGraph, type MessageNode } from '../../lib/messageGraph'
import type { Message } from '../../../bindings/github.com/colonyops/hive/internal/domain/messaging/models'

const props = defineProps<{ messages: readonly Message[] }>()
const emit = defineEmits<{ select: [node: MessageNode] }>()
const markerId = useId()
const MAX_NODES = 12
const graph = computed(() => messageGraph(props.messages))
const nodes = computed(() => {
  const visible = [...graph.value.nodes]
    .sort((a, b) => b.count - a.count || a.id.localeCompare(b.id))
    .slice(0, MAX_NODES)
    .sort((a, b) => a.id.localeCompare(b.id))
  return visible.map((node, index) => {
    const angle = (index / visible.length) * 2 * Math.PI - Math.PI / 2
    return {
      ...node,
      x: visible.length === 1 ? 500 : 500 + 350 * Math.cos(angle),
      y: visible.length === 1 ? 300 : 300 + 230 * Math.sin(angle),
    }
  })
})
const edges = computed(() => {
  const byId = new Map(nodes.value.map((node) => [node.id, node]))
  return graph.value.edges.flatMap((edge) => {
    const source = byId.get(edge.source)
    const target = byId.get(edge.target)
    if (!source || !target) return []
    if (source.id === target.id) {
      const direction = source.y < 300 ? 1 : -1
      return [
        {
          ...edge,
          path: `M ${source.x - 40} ${source.y + direction * 25} C ${source.x - 130} ${source.y + direction * 110}, ${source.x + 130} ${source.y + direction * 110}, ${source.x + 40} ${source.y + direction * 25}`,
          x: source.x,
          y: source.y + direction * 80,
        },
      ]
    }
    const dx = target.x - source.x
    const dy = target.y - source.y
    const distance = Math.hypot(dx, dy)
    const offset = Math.min(75 / Math.max(Math.abs(dx), 1), 28 / Math.max(Math.abs(dy), 1), 0.4)
    const x = (source.x + target.x) / 2 - (dy / distance) * 30
    const y = (source.y + target.y) / 2 + (dx / distance) * 30
    return [
      {
        ...edge,
        path: `M ${source.x + dx * offset} ${source.y + dy * offset} Q ${x} ${y}, ${target.x - dx * offset} ${target.y - dy * offset}`,
        x,
        y,
      },
    ]
  })
})
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col" data-testid="messages-graph">
    <p class="border-b border-row px-5 py-2 text-caption text-text-3">
      Arrows show published messages, not delivery or read receipts. Select a node to filter the queue.
      <span v-if="graph.nodes.length > MAX_NODES"
        >Showing the {{ MAX_NODES }} busiest nodes of {{ graph.nodes.length }} on this page.</span
      >
    </p>
    <EmptyState v-if="!nodes.length" message="No communication to show." class="m-auto" />
    <div v-else class="min-h-0 flex-1 overflow-auto">
      <div class="relative mx-auto h-full min-h-[400px] min-w-[1000px] max-w-[1400px]">
        <svg
          class="absolute h-full w-full text-text-4"
          viewBox="0 0 1000 600"
          preserveAspectRatio="none"
          role="img"
          aria-label="Directed communication graph"
        >
          <defs>
            <marker
              :id="markerId"
              viewBox="0 0 10 10"
              refX="9"
              refY="5"
              markerWidth="7"
              markerHeight="7"
              orient="auto-start-reverse"
            >
              <path d="M 0 0 L 10 5 L 0 10 z" fill="currentColor" />
            </marker>
          </defs>
          <g v-for="edge in edges" :key="edge.id" data-testid="messages-graph-edge">
            <title>{{ edge.source }} to {{ edge.target }}: {{ edge.count }} messages</title>
            <path
              :d="edge.path"
              fill="none"
              stroke="currentColor"
              :stroke-width="Math.min(1 + Math.log2(edge.count), 5)"
              :marker-end="`url(#${markerId})`"
              opacity="0.65"
            />
            <rect :x="edge.x - 13" :y="edge.y - 9" width="26" height="18" rx="4" class="fill-raised" />
            <text :x="edge.x" :y="edge.y + 4" text-anchor="middle" class="fill-text-2 text-caption">
              {{ edge.count }}
            </text>
          </g>
        </svg>
        <button
          v-for="node in nodes"
          :key="node.id"
          type="button"
          class="absolute flex w-36 -translate-x-1/2 -translate-y-1/2 flex-col rounded-lg border bg-raised px-3 py-2 text-left hover:bg-hover focus-visible:outline-2 focus-visible:outline-accent"
          :class="node.kind === 'topic' ? 'border-strong' : 'border-accent'"
          :style="{ left: `${node.x / 10}%`, top: `${node.y / 6}%` }"
          :title="`${node.kind}: ${node.label}`"
          :aria-label="`Filter by ${node.kind} ${node.label}`"
          :disabled="!node.value"
          data-testid="messages-graph-node"
          @click="emit('select', node)"
        >
          <span class="text-micro uppercase tracking-wide text-text-3">{{
            node.kind === 'topic' ? 'Topic' : 'Agent / sender'
          }}</span>
          <span class="w-full truncate font-mono text-small text-text">{{ node.label }}</span>
        </button>
      </div>
    </div>
  </div>
</template>
