import { computed, readonly, ref, shallowRef } from 'vue'
import type { AgentSession } from '../lib/agentWorkspacesClient'
import { useWailsEvent } from '../composables/useWailsEvent'
import { errorText } from '../lib/appError'
import { defineStore } from './defineStore'
import { useAgentServers } from './useAgentServers'
import { useAgentWorkspaces } from './useAgentWorkspaces'

// The Recents list's data: every session across every workspace, this
// machine's most recently opened first, then each server's (useAgentServers)
// in config order. It reuses useAgentWorkspaces' client and probe rather
// than duplicating the probe, which keeps the two lists in step with the same
// availability answer. The store does not load itself: the Agents area and
// the palette reload it when they open. Once loaded, it follows chats:updated,
// which says a chat started or a pin changed outside this window's own calls.
export const useAgentSessionsAll = defineStore('agentSessionsAll', () => {
  const local = shallowRef<AgentSession[]>([])
  const servers = useAgentServers()
  const recents = computed<readonly AgentSession[]>(() => [...local.value, ...servers.chats.value])
  const recentsLoading = ref(false)
  const recentsLoaded = ref(false)
  const recentsError = ref<string | null>(null)

  async function reload(): Promise<void> {
    const { client, ready } = useAgentWorkspaces()
    await ready()
    if (!client.value) return
    recentsLoading.value = true
    recentsError.value = null
    // A server's read reports itself in useAgentServers and never holds up
    // this machine's.
    void servers.reload()
    try {
      local.value = await client.value.allSessions()
    } catch (e) {
      // Keep the last-good rows, matching useAgentWorkspaces' reload functions.
      recentsError.value = errorText(e, 'Could not list recent sessions.')
    } finally {
      recentsLoading.value = false
      recentsLoaded.value = true
    }
  }

  useWailsEvent('chats:updated', () => {
    if (recentsLoaded.value) void reload()
  })

  return {
    recents,
    recentsLoading: readonly(recentsLoading),
    recentsLoaded: readonly(recentsLoaded),
    recentsError: readonly(recentsError),
    reload,
  }
})
