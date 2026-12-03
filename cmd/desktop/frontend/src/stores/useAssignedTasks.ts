import { computed, shallowReadonly } from 'vue'
import { AssignedTasks } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/tasksservice'
import type { TaskItem } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import { useWailsEvent } from '../composables/useWailsEvent'
import { defineStore } from './defineStore'
import { useResource } from './useResource'

/**
 * The open tasks agent sessions have claimed, in every repo, keyed by the
 * claiming session's id: a hive session's id or a chat's id.
 */
export const useAssignedTasks = defineStore('assignedTasks', () => {
  const tasks = useResource(async () => (await AssignedTasks()) ?? [], {
    initial: [] as TaskItem[],
    errorFallback: 'Could not load assigned tasks.',
  })

  const bySession = computed(() => {
    const grouped = new Map<string, TaskItem[]>()
    for (const task of tasks.data.value) grouped.set(task.sessionId, [...(grouped.get(task.sessionId) ?? []), task])
    return grouped
  })

  function tasksOf(sessionId: string): readonly TaskItem[] {
    return bySession.value.get(sessionId) ?? []
  }

  useWailsEvent('tasks:updated', () => void tasks.reload())
  void tasks.reload()

  return { tasks: shallowReadonly(tasks.data), error: tasks.error, tasksOf, reload: tasks.reload }
})
