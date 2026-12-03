import type { Message } from '../../bindings/github.com/colonyops/hive/internal/domain/messaging/models'

export interface MessageNode {
  id: string
  label: string
  kind: 'agent' | 'topic'
  value: string
  count: number
}
export interface MessageEdge {
  id: string
  source: string
  target: string
  count: number
}

export function inboxAgent(topic: string): string | null {
  const match = /^agent\.(.+)\.inbox$/.exec(topic)
  return match?.[1] || null
}

export function messageGraph(messages: readonly Message[]): { nodes: MessageNode[]; edges: MessageEdge[] } {
  const nodes = new Map<string, MessageNode>()
  const edges = new Map<string, MessageEdge>()
  function node(kind: 'agent' | 'topic', value: string): string {
    const id = `${kind}:${value}`
    if (!nodes.has(id)) nodes.set(id, { id, label: value || 'Unknown sender', kind, value, count: 0 })
    nodes.get(id)!.count++
    return id
  }
  for (const message of messages) {
    const source = node('agent', message.session_id || message.sender || '')
    const recipient = inboxAgent(message.topic)
    const target = recipient ? node('agent', recipient) : node('topic', message.topic)
    const id = JSON.stringify([source, target])
    const edge = edges.get(id)
    if (edge) edge.count++
    else edges.set(id, { id, source, target, count: 1 })
  }
  return { nodes: [...nodes.values()], edges: [...edges.values()] }
}
