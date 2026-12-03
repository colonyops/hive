import { describe, expect, it } from 'vitest'
import { useViewKeys } from '../useViewKeys'

describe('useViewKeys', () => {
  // Leaving Code for Chats runs both areas' watchers, in either order.
  it('stays owned while any area still owns the keys', () => {
    const keys = useViewKeys()
    keys.setOwned('chats', true)
    keys.setOwned('code', false)
    expect(keys.owned.value).toBe(true)

    keys.setOwned('code', true)
    keys.setOwned('chats', false)
    expect(keys.owned.value).toBe(true)

    keys.setOwned('code', false)
    expect(keys.owned.value).toBe(false)
  })
})
