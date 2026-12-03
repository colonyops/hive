import { describe, expect, it } from 'vitest'
import { inboxAgent, messageGraph } from '../messageGraph'
import type { Message } from '../../../bindings/github.com/colonyops/hive/internal/domain/messaging/models'

function msg(topic: string, sender = 'alice', session_id = ''): Message {
  return { id: topic, topic, sender, session_id, payload: 'hello', created_at: '2026-01-01T00:00:00Z' }
}

describe('messageGraph', () => {
  it('recognizes inboxes without treating arbitrary topics as recipients', () => {
    expect(inboxAgent('agent.bob.inbox')).toBe('bob')
    expect(inboxAgent('agent.local:chat-1.inbox')).toBe('local:chat-1')
    expect(inboxAgent('agent..inbox')).toBeNull()
    expect(inboxAgent('build.events')).toBeNull()
  })
  it('aggregates directed edges and preserves reverse and self edges', () => {
    const graph = messageGraph([
      msg('agent.bob.inbox'),
      msg('agent.bob.inbox'),
      msg('agent.alice.inbox', 'bob'),
      msg('agent.alice.inbox'),
    ])
    expect(graph.nodes).toHaveLength(2)
    expect(graph.edges.map(({ source, target, count }) => [source, target, count])).toEqual([
      ['agent:alice', 'agent:bob', 2],
      ['agent:bob', 'agent:alice', 1],
      ['agent:alice', 'agent:alice', 1],
    ])
  })
  it('uses session identity over a sender alias and keeps topic nodes distinct', () => {
    const graph = messageGraph([msg('build.events', 'alias', 'alice'), msg('alice', 'bob'), msg('unknown', '')])
    expect(graph.edges[0].source).toBe('agent:alice')
    expect(graph.nodes.some((node) => node.id === 'topic:alice')).toBe(true)
    expect(graph.nodes.find((node) => node.id === 'agent:')?.label).toBe('Unknown sender')
  })
  it('handles an empty bus', () => {
    expect(messageGraph([])).toEqual({ nodes: [], edges: [] })
  })
})
