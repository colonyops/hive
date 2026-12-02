import { inject, provide, type InjectionKey } from 'vue'
import { TASKS_FIRST_INSTANCE } from '../../stores/taskInstances'
import { useTasks } from '../../stores/useTasks'
import { useTaskViews } from '../../stores/useTaskViews'

const TASKS_INSTANCE: InjectionKey<string> = Symbol('tasks-instance')

/** Called by TasksView, so everything inside it reads and writes its tab's state. */
export function provideTaskInstance(instance: string): void {
  provide(TASKS_INSTANCE, instance)
}

/** The state of the Tasks tab around the caller, or the first instance outside one. */
export function useTaskInstance() {
  const instance = inject(TASKS_INSTANCE, TASKS_FIRST_INSTANCE)
  return { instance, tasks: useTasks(instance), views: useTaskViews(instance) }
}
