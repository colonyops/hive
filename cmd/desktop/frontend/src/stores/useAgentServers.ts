import { computed, readonly } from 'vue'
import type { AgentServerChats, AgentSession, AgentWorkspace } from '../lib/agentWorkspacesClient'
import { useWailsEvent } from '../composables/useWailsEvent'
import { carryOffline } from '../lib/servers'
import { defineStore } from './defineStore'
import { useAgentWorkspaces } from './useAgentWorkspaces'
import { useResource } from './useResource'

/** A server under servers:, as the Chats view shows it. */
export interface AgentServer {
  name: string
  ssh: string
  /** connected, offline, or incompatible. */
  state: string
  error: string
}

interface ServerRows {
  server: AgentServer
  workspaces: AgentWorkspace[]
  chats: AgentSession[]
}

// The workspaces and chats of every server, apart from this machine's, so a
// slow or offline server never holds up the local list. A server that stops
// answering keeps the rows it last listed, marked offline, as Code keeps an
// offline server's sessions. The store does not load itself: the Chats view
// polls it while it is open, and the palette and the Code pins reload it.
export const useAgentServers = defineStore('agentServers', () => {
  const lists = useResource(
    async (): Promise<ServerRows[]> => {
      const { client, ready } = useAgentWorkspaces()
      await ready()
      if (!client.value) return []
      const previous = new Map(lists.data.value.map((rows) => [rows.server.name, rows]))
      return (await client.value.servers()).map((list: AgentServerChats): ServerRows => {
        const last = previous.get(list.server)
        return {
          server: { name: list.server, ssh: list.ssh, state: list.state, error: list.error },
          workspaces: carryOffline(list.state, list.workspaces, last?.workspaces),
          chats: carryOffline(list.state, list.chats, last?.chats),
        }
      })
    },
    { initial: [] as ServerRows[], errorFallback: 'Could not list the chats on servers.' },
  )

  // A server's chats change outside this window too, but only this machine
  // publishes chats:updated. A loaded list follows it, so a chat this window
  // started on a server shows without waiting for the next poll.
  useWailsEvent('chats:updated', () => {
    if (lists.loaded.value) void lists.reload()
  })

  return {
    /** The servers under servers:, in config order. */
    servers: computed<AgentServer[]>(() => lists.data.value.map((rows) => rows.server)),
    /** Every server's workspaces, server by server in config order. */
    workspaces: computed<AgentWorkspace[]>(() => lists.data.value.flatMap((rows) => rows.workspaces)),
    /** Every server's chats, server by server in config order. */
    chats: computed<AgentSession[]>(() => lists.data.value.flatMap((rows) => rows.chats)),
    loaded: lists.loaded,
    loading: lists.loading,
    error: readonly(lists.error),
    reload: lists.reload,
  }
})
