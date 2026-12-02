/** The Tasks instance of the bare Tasks tab, and of a Code session's Tasks tab. */
export const TASKS_FIRST_INSTANCE = 'tasks'

/**
 * Where an instance keeps one piece of its state: the first instance uses the
 * key as it always was, and `tasks:<n>` appends `@<n>`.
 */
export function taskStorageKey(base: string, instance: string): string {
  if (instance === TASKS_FIRST_INSTANCE) return base
  return `${base}@${instance.slice(instance.indexOf(':') + 1)}`
}
