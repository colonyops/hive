import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useReviewKeepSent } from '../useReviewKeepSent'

const mocks = vi.hoisted(() => ({
  ReviewKeepSent: vi.fn(),
  SetReviewKeepSent: vi.fn(),
}))

vi.mock('../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/settingsservice', () => ({
  ReviewKeepSent: mocks.ReviewKeepSent,
  SetReviewKeepSent: mocks.SetReviewKeepSent,
}))

describe('useReviewKeepSent', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.ReviewKeepSent.mockResolvedValue('forever')
    mocks.SetReviewKeepSent.mockResolvedValue(undefined)
  })

  it('hydrates the stored preset', async () => {
    const { keepSent } = useReviewKeepSent()
    expect(keepSent.value).toBe('90d')

    await flushPromises()

    expect(keepSent.value).toBe('forever')
  })

  it('falls back to 90 days for an unknown preset', async () => {
    mocks.ReviewKeepSent.mockResolvedValue('7d')

    const { keepSent } = useReviewKeepSent()
    await flushPromises()

    expect(keepSent.value).toBe('90d')
  })

  it('applies a change at once, resolves it onto the presets, and persists it', async () => {
    const { keepSent, setKeepSent } = useReviewKeepSent()
    await flushPromises()

    setKeepSent('off')
    expect(keepSent.value).toBe('off')
    setKeepSent('bogus')
    expect(keepSent.value).toBe('90d')
    await flushPromises()

    expect(mocks.SetReviewKeepSent.mock.calls).toEqual([['off'], ['90d']])
  })
})
