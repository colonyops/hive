import { describe, expect, it } from 'vitest'
import { carryOffline, refServer } from '../servers'

describe('refServer', () => {
  it('reads the server of a qualified ref and none of a bare one', () => {
    expect(refServer('box:agentws-1')).toBe('box')
    expect(refServer('agentws-1')).toBe('')
    expect(refServer(':x')).toBe('')
  })
})

describe('carryOffline', () => {
  it("answers a connected server's rows and an offline one's last rows", () => {
    expect(carryOffline('connected', [{ id: 'a' }], [{ id: 'old' }])).toEqual([{ id: 'a' }])
    expect(carryOffline('offline', [], [{ id: 'old' }])).toEqual([{ id: 'old', offline: true }])
    expect(carryOffline('incompatible', [])).toEqual([])
  })
})
