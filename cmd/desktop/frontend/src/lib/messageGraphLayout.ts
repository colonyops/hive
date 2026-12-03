import type { MessageEdge, MessageNode } from './messageGraph'

export interface PlacedNode extends MessageNode {
  x: number
  y: number
  r: number
}

export const GRAPH_WIDTH = 1000
export const GRAPH_HEIGHT = 640

// A small deterministic force layout: nodes repel, links pull, and everything
// drifts toward the centre. Fixed iterations from a seeded circle keep the
// picture stable across polls, so a live refresh does not reshuffle the graph.
export function layoutGraph(nodes: readonly MessageNode[], edges: readonly MessageEdge[]): PlacedNode[] {
  const cx = GRAPH_WIDTH / 2
  const cy = GRAPH_HEIGHT / 2
  const maxCount = Math.max(1, ...nodes.map((node) => node.count))
  const placed: PlacedNode[] = [...nodes]
    .sort((a, b) => a.id.localeCompare(b.id))
    .map((node, index, all) => {
      const angle = (index / Math.max(all.length, 1)) * 2 * Math.PI
      return {
        ...node,
        x: all.length === 1 ? cx : cx + 260 * Math.cos(angle),
        y: all.length === 1 ? cy : cy + 200 * Math.sin(angle),
        r: 5 + 9 * Math.sqrt(node.count / maxCount),
      }
    })
  const byId = new Map(placed.map((node) => [node.id, node]))
  const links = edges.flatMap((edge) => {
    const source = byId.get(edge.source)
    const target = byId.get(edge.target)
    return source && target && source !== target ? [{ source, target }] : []
  })
  for (let step = 0; step < 300; step++) {
    const heat = 1 - step / 300
    for (const a of placed) {
      let fx = (cx - a.x) * 0.03
      let fy = (cy - a.y) * 0.03
      for (const b of placed) {
        if (a === b) continue
        const dx = a.x - b.x
        const dy = a.y - b.y
        const d2 = Math.max(dx * dx + dy * dy, 100)
        fx += (dx / d2) * 2600
        fy += (dy / d2) * 2600
      }
      a.x += fx * heat
      a.y += fy * heat
    }
    for (const { source, target } of links) {
      const dx = target.x - source.x
      const dy = target.y - source.y
      const d = Math.max(Math.hypot(dx, dy), 1)
      const pull = ((d - 140) / d) * 0.05 * heat
      source.x += dx * pull
      source.y += dy * pull
      target.x -= dx * pull
      target.y -= dy * pull
    }
    for (const node of placed) {
      node.x = Math.min(GRAPH_WIDTH - 80, Math.max(80, node.x))
      node.y = Math.min(GRAPH_HEIGHT - 50, Math.max(40, node.y))
    }
  }
  return placed
}

/** A gentle curve between two points, so reverse links do not overlap. */
export function linkPath(a: { x: number; y: number }, b: { x: number; y: number }): string {
  if (a.x === b.x && a.y === b.y) {
    return `M ${a.x} ${a.y} C ${a.x - 50} ${a.y - 70}, ${a.x + 50} ${a.y - 70}, ${a.x} ${a.y}`
  }
  const mx = (a.x + b.x) / 2
  const my = (a.y + b.y) / 2
  const dx = b.x - a.x
  const dy = b.y - a.y
  const bend = 0.12
  return `M ${a.x} ${a.y} Q ${mx - dy * bend} ${my + dx * bend}, ${b.x} ${b.y}`
}
