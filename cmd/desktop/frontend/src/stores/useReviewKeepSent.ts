import {
  ReviewKeepSent as GetReviewKeepSent,
  SetReviewKeepSent as PersistReviewKeepSent,
} from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/settingsservice'
import { defineStore } from './defineStore'
import { usePersistedSetting } from './usePersistedSetting'

/** How long the review archive keeps sent Diff view reviews (review.keep_sent). */
export const reviewKeepSentOptions = [
  { value: 'off', label: 'Off' },
  { value: '30d', label: '30 days' },
  { value: '90d', label: '90 days' },
  { value: '365d', label: '365 days' },
  { value: 'forever', label: 'Forever' },
] as const

export type ReviewKeepSent = (typeof reviewKeepSentOptions)[number]['value']

const DEFAULT_KEEP_SENT: ReviewKeepSent = '90d'

function resolveKeepSent(value: string): ReviewKeepSent {
  return reviewKeepSentOptions.find((option) => option.value === value)?.value ?? DEFAULT_KEEP_SENT
}

export const useReviewKeepSent = defineStore('reviewKeepSent', () => {
  const keepSent = usePersistedSetting<ReviewKeepSent>({
    initial: DEFAULT_KEEP_SENT,
    read: async () => resolveKeepSent(await GetReviewKeepSent()),
    write: (next) => PersistReviewKeepSent(next),
    label: 'how long sent reviews are kept',
  })

  function setKeepSent(next: string): void {
    keepSent.set(resolveKeepSent(next))
  }

  return { keepSent: keepSent.value, setKeepSent }
})
