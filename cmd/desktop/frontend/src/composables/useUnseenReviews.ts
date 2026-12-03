import { computed, watch, type Ref } from 'vue'
import { useStorage } from '@vueuse/core'
import type { DiffReviewWire } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'

const reviewKey = (review: DiffReviewWire) => `${review.id}@${review.createdAt}`

/**
 * The agent reviews of a session that the user has not looked at in the
 * Overview. Every review on screen while `open` holds counts as seen. The
 * seen keys live in localStorage, so a restart does not bring the dot back,
 * and each mark keeps only the current reviews, so dismissed ones drop out.
 */
export function useUnseenReviews(
  sessionId: Readonly<Ref<string>>,
  reviews: Readonly<Ref<readonly DiffReviewWire[]>>,
  open: Readonly<Ref<boolean>>,
): Readonly<Ref<number>> {
  const seen = useStorage<Record<string, string[]>>('hive.changes.overview.seen', {})

  watch(
    [open, reviews, sessionId],
    () => {
      if (!open.value) return
      const keys = reviews.value.map(reviewKey)
      const stored = seen.value[sessionId.value] ?? []
      if (keys.length === stored.length && keys.every((key) => stored.includes(key))) return
      seen.value = { ...seen.value, [sessionId.value]: keys }
    },
    { immediate: true },
  )

  return computed(() => {
    const stored = new Set(seen.value[sessionId.value] ?? [])
    return reviews.value.filter((review) => !stored.has(reviewKey(review))).length
  })
}
