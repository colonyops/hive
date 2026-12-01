import { useIntervalFn } from '@vueuse/core'
import { shallowRef } from 'vue'
import { errorText } from '../lib/appError'
import { hiveUiPlatform } from '../lib/hiveUiPlatform'
import {
  DiffReviews,
  DismissDiffComment,
  DismissDiffReview,
  DropDiffComment,
} from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/reviewservice'
import type { DiffReviewWire } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import { useWailsEvent } from '../composables/useWailsEvent'
import { defineStore } from './defineStore'
import type { ChangesComment } from './useChangesReview'

export const SERVER_REVIEW_POLL_MS = 10_000

/** A "<server>:<id>" session keeps its reviews in that server's hive.db. */
function onServer(sessionId: string): boolean {
  return sessionId.includes(':')
}

/**
 * Agents' reviews of a session's branch diff, read from hive.db. Any agent
 * writes them, from the desktop or the hive CLI, so a session's reviews are
 * re-read whenever Go says one changed, for as long as a view watches it.
 */
export const useAgentReviews = defineStore('agentReviews', () => {
  const log = hiveUiPlatform.log('agent-reviews')
  const bySession = shallowRef<Readonly<Record<string, readonly DiffReviewWire[]>>>({})
  const errors = shallowRef<Readonly<Record<string, string>>>({})
  const watchers = new Map<string, number>()
  // A read that began before a dismissal answers with the dismissed comment.
  // A local write brings an event that corrects it; a server's does not, so
  // such a read is dropped.
  const dismissals = new Map<string, number>()

  function set<T>(map: Readonly<Record<string, T>>, id: string, value: T | undefined): Record<string, T> {
    const next = { ...map }
    if (value === undefined) delete next[id]
    else next[id] = value
    return next
  }

  async function reload(sessionId: string): Promise<void> {
    const before = dismissals.get(sessionId) ?? 0
    try {
      const list = (await DiffReviews(sessionId)) ?? []
      if ((dismissals.get(sessionId) ?? 0) !== before) return
      bySession.value = set(bySession.value, sessionId, list)
      errors.value = set(errors.value, sessionId, undefined)
    } catch (err) {
      const message = errorText(err, 'Could not read the agent reviews.')
      log.warn('could not read the agent reviews', { sessionId, message })
      errors.value = set(errors.value, sessionId, message)
    }
  }

  // Nothing tells this app that an agent on a server wrote a review, so a
  // watched server session is read again on a timer.
  const serverPoll = useIntervalFn(
    () => {
      for (const watched of watchers.keys()) if (onServer(watched)) void reload(watched)
    },
    SERVER_REVIEW_POLL_MS,
    { immediate: false },
  )
  function pollServers(): void {
    if ([...watchers.keys()].some(onServer)) serverPoll.resume()
    else serverPoll.pause()
  }

  /** Keeps a session's reviews current until the returned stop is called. */
  function watch(sessionId: string): () => void {
    watchers.set(sessionId, (watchers.get(sessionId) ?? 0) + 1)
    pollServers()
    void reload(sessionId)
    let stopped = false
    return () => {
      if (stopped) return
      stopped = true
      const left = (watchers.get(sessionId) ?? 1) - 1
      if (left > 0) watchers.set(sessionId, left)
      else watchers.delete(sessionId)
      pollServers()
    }
  }

  // The event comes from a fingerprint of every review in this machine's
  // hive.db, so it cannot say whose changed, and says nothing of a server's.
  useWailsEvent('diff-reviews:updated', () => {
    for (const watched of watchers.keys()) if (!onServer(watched)) void reload(watched)
  })

  function reviews(sessionId: string): readonly DiffReviewWire[] {
    return bySession.value[sessionId] ?? []
  }

  // The row leaves at once: the walkthrough moves on without waiting for Go. A failed
  // call reads the session again, which puts it back.
  function drop(sessionId: string, keep: (review: DiffReviewWire) => DiffReviewWire | null): void {
    dismissals.set(sessionId, (dismissals.get(sessionId) ?? 0) + 1)
    bySession.value = set(
      bySession.value,
      sessionId,
      reviews(sessionId).flatMap((review) => keep(review) ?? []),
    )
  }

  function removeComment(sessionId: string, commentId: string): void {
    drop(sessionId, (review) => {
      const comments = (review.comments ?? []).filter((comment) => comment.id !== commentId)
      return comments.length ? { ...review, comments } : null
    })
  }

  /**
   * Removes a comment the user rejected. comment is it as Send would deliver it
   * (agentFeedback), which the review archive keeps as dismissed. Returns why it
   * could not, or null.
   */
  async function dismiss(sessionId: string, comment: Omit<ChangesComment, 'id'>): Promise<string | null> {
    if (!comment.agent) return 'Could not dismiss the comment.'
    removeComment(sessionId, comment.agent.commentId)
    try {
      await DismissDiffComment(sessionId, comment)
      return null
    } catch (err) {
      void reload(sessionId)
      return errorText(err, 'Could not dismiss the comment.')
    }
  }

  /** Removes a comment Send delivered, which the archive already has. Returns why it could not, or null. */
  async function release(sessionId: string, commentId: string): Promise<string | null> {
    removeComment(sessionId, commentId)
    try {
      await DropDiffComment(sessionId, commentId)
      return null
    } catch (err) {
      void reload(sessionId)
      return errorText(err, 'Could not remove the sent comment.')
    }
  }

  /**
   * Removes a whole review. comments are its comments as the view shows them,
   * for the review archive. Returns why it could not, or null.
   */
  async function dismissReview(
    sessionId: string,
    reviewId: string,
    comments: readonly Omit<ChangesComment, 'id'>[] = [],
  ): Promise<string | null> {
    drop(sessionId, (review) => (review.id === reviewId ? null : review))
    try {
      await DismissDiffReview(sessionId, reviewId, [...comments])
      return null
    } catch (err) {
      void reload(sessionId)
      return errorText(err, 'Could not dismiss the review.')
    }
  }

  function error(sessionId: string): string | null {
    return errors.value[sessionId] ?? null
  }

  return { reviews, error, watch, dismiss, release, dismissReview }
})
