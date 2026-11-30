// What the Code and Chats views share about servers under servers: in
// config.yaml: a server's color and how a server that stops answering keeps
// its rows.

// `badge` overrides BaseBadge's own tone colors.
const SERVER_HUES = [
  { mark: 'bg-node-blue-tint text-node-blue', fill: 'bg-node-blue', badge: '!bg-node-blue-tint !text-node-blue' },
  {
    mark: 'bg-node-purple-tint text-node-purple',
    fill: 'bg-node-purple',
    badge: '!bg-node-purple-tint !text-node-purple',
  },
  { mark: 'bg-node-teal-tint text-node-teal', fill: 'bg-node-teal', badge: '!bg-node-teal-tint !text-node-teal' },
  {
    mark: 'bg-node-orange-tint text-node-orange',
    fill: 'bg-node-orange',
    badge: '!bg-node-orange-tint !text-node-orange',
  },
  { mark: 'bg-node-green-tint text-node-green', fill: 'bg-node-green', badge: '!bg-node-green-tint !text-node-green' },
] as const

export type ServerHue = (typeof SERVER_HUES)[number]

/**
 * A server's color, by its place in `servers`, so it stays put while the
 * server is offline. Colors repeat after five servers.
 */
export function serverHue(servers: readonly string[], name: string): ServerHue {
  const index = Math.max(servers.indexOf(name), 0)
  return SERVER_HUES[index % SERVER_HUES.length]
}

/**
 * A server's rows for this read. A connected server answers its own rows. A
 * server that did not answer keeps the rows it last listed, marked offline,
 * so the list does not reshuffle while nothing can act on them.
 */
export function carryOffline<Row extends object>(
  state: string,
  rows: readonly Row[],
  lastKnown: readonly Row[] = [],
): (Row & { offline?: boolean })[] {
  if (state === 'connected') return [...rows]
  return lastKnown.map((row) => ({ ...row, offline: true }))
}

/** The server a "<server>:<id>" ref names, or '' for this machine's bare id. */
export function refServer(ref: string): string {
  const colon = ref.indexOf(':')
  return colon > 0 ? ref.slice(0, colon) : ''
}
