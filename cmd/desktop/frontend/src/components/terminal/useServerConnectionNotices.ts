import { onScopeDispose, watch } from 'vue'
import { useNotify, type NotifyEvent } from '../../composables/useNotify'

interface Announced {
  state: string
  /** The views that list the server in this state. */
  owners: Set<symbol>
}

// The state each server was last announced in, for the whole window: Code and
// Chats both read the servers, and one server going offline is one notice. An
// entry lives while some view still lists the server in that state, so a view
// that unmounts or sees the server recover does not decide for the others.
const announced = new Map<string, Announced>()

export function resetServerConnectionNoticesForTests(): void {
  announced.clear()
}

function release(owner: symbol, name: string): void {
  const entry = announced.get(name)
  if (!entry) return
  entry.owners.delete(owner)
  if (!entry.owners.size) announced.delete(name)
}

/**
 * Notifies once when a server enters a state, not on every poll that finds it
 * there, and not again when another view finds it there too. `servers` lists
 * the servers that are not connected, so a server that leaves every view's
 * list has recovered, and failing again notifies again.
 */
export function useServerConnectionNotices(
  servers: () => readonly { name: string; state: string; error: string }[],
  listError: () => string | null,
  notify: (event: NotifyEvent) => Promise<void> = useNotify().notify,
): void {
  const owner = Symbol('server-notices')
  let mine = new Set<string>()
  watch(servers, (current) => {
    for (const server of current) {
      const entry = announced.get(server.name)
      if (entry?.state === server.state) {
        entry.owners.add(owner)
        continue
      }
      announced.set(server.name, { state: server.state, owners: new Set([owner]) })
      void notify({ title: `${server.name} is ${server.state}`, body: server.error, severity: 'error' })
    }
    const now = new Set(current.map((server) => server.name))
    for (const name of mine) if (!now.has(name)) release(owner, name)
    mine = now
  })
  watch(listError, (error) => {
    if (error) void notify({ title: 'Could not reach your servers', body: error, severity: 'error' })
  })
  onScopeDispose(() => {
    for (const name of mine) release(owner, name)
  })
}
