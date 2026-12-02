import { effectScope, type EffectScope } from 'vue'

interface StoreHandle {
  key: string
  stop(): void
}

const started = new Set<StoreHandle>()

/**
 * Declares a shared-state store. `setup` runs once, on first use, inside a
 * detached effect scope the store owns: a `watch`, `computed`, or
 * `useWailsEvent` created there lives until `resetStores()` stops it, not
 * until the first component that happened to call the store unmounts.
 *
 * A store must not call `inject`, `onMounted`, or any other hook that binds
 * to the current component. The scope is detached; the component context is
 * not.
 */
export function defineStore<T extends object>(name: string, setup: () => T): () => T {
  let current: { scope: EffectScope; instance: T } | undefined
  let settingUp = false

  const handle: StoreHandle = {
    key: name,
    stop() {
      const scope = current?.scope
      current = undefined
      scope?.stop()
    },
  }

  return function useStore(): T {
    if (current) return current.instance
    if (settingUp) throw new Error(`store "${name}" uses itself during setup`)

    settingUp = true
    const scope = effectScope(true)
    try {
      const instance = scope.run(setup)
      if (instance === undefined) throw new Error(`store "${name}" setup returned nothing`)
      current = { scope, instance }
    } catch (error) {
      scope.stop()
      throw error
    } finally {
      settingUp = false
    }
    started.add(handle)
    return current.instance
  }
}

/**
 * Stops every started store's scope and forgets its instance, so the next use
 * runs `setup` again. The test setup calls this after every test.
 */
export function resetStores(): void {
  let failure: unknown
  let failed = false
  for (const store of started) {
    try {
      store.stop()
    } catch (error) {
      if (!failed) {
        failed = true
        failure = error
      }
    }
  }
  started.clear()
  if (failed) throw failure
}

/**
 * A store per key, for state that has one copy per open thing, such as each
 * Tasks tab. `setup(key)` runs once per key in a detached scope of its own,
 * with the same rules as `defineStore`. `forget(key)` stops that key's scope,
 * so its next use starts over; `resetStores()` stops every key's.
 */
export function defineKeyedStore<T extends object>(
  name: string,
  setup: (key: string) => T,
): { use(key: string): T; forget(key: string): void } {
  const stores = new Map<string, () => T>()

  function use(key: string): T {
    let store = stores.get(key)
    if (!store) {
      const useStore = defineStore(`${name}:${key}`, () => setup(key))
      store = useStore
      stores.set(key, store)
    }
    return store()
  }

  function forget(key: string): void {
    stores.delete(key)
    for (const handle of started) {
      if (handle.key === `${name}:${key}`) {
        handle.stop()
        started.delete(handle)
      }
    }
  }

  return { use, forget }
}
