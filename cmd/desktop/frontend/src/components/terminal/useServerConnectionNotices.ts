import { watch } from 'vue'
import { useNotify, type NotifyEvent } from '../../composables/useNotify'

// The state each server was last announced in, for the whole window: Code and
// Chats both read the servers, and one server going offline is one notice.
const announced = new Map<string, string>()

export function resetServerConnectionNoticesForTests(): void {
  announced.clear()
}

/**
 * Notifies once when a server enters a state, not on every poll that finds it
 * there, and not again when another view finds it there too. `servers` lists
 * the servers that are not connected, so a server that leaves it has
 * recovered, and failing again notifies again.
 */
export function useServerConnectionNotices(
  servers: () => readonly { name: string; state: string; error: string }[],
  listError: () => string | null,
  notify: (event: NotifyEvent) => Promise<void> = useNotify().notify,
): void {
  let mine = new Set<string>()
  watch(servers, (current) => {
    for (const server of current) {
      if (announced.get(server.name) === server.state) continue
      announced.set(server.name, server.state)
      void notify({ title: `${server.name} is ${server.state}`, body: server.error, severity: 'error' })
    }
    const now = new Set(current.map((server) => server.name))
    for (const name of mine) if (!now.has(name)) announced.delete(name)
    mine = now
  })
  watch(listError, (error) => {
    if (error) void notify({ title: 'Could not reach your servers', body: error, severity: 'error' })
  })
}
