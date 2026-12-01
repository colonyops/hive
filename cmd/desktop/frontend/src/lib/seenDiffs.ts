import type { ChangedFile } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import type { SeenDiff } from '../../bindings/github.com/colonyops/hive/cmd/desktop/internal/app/models'
import { fileVersion, type DiffEntry } from '../composables/useFileDiffs'
import type { ChangesComment } from '../stores/useChangesReview'

/** The comparison on screen, keyed as a comment records its own. */
export interface ShownComparison {
  base: string
  against: string
  commit: string
}

/**
 * The diffs on screen of the files the comments are about: what the user
 * reviewed, which the review archive keeps instead of reading the files again
 * once the agent has the review. Only a comment made in the shown comparison
 * can use them, and only a diff still current for its file counts.
 */
export function seenDiffs(
  comments: readonly Omit<ChangesComment, 'id'>[],
  shown: ShownComparison,
  files: readonly ChangedFile[],
  entries: ReadonlyMap<string, DiffEntry>,
): SeenDiff[] {
  const versions = new Map(files.map((file) => [file.path, fileVersion(file)]))
  const paths = new Set(
    comments
      .filter(
        (comment) =>
          comment.path &&
          comment.kind !== 'review' &&
          comment.base === shown.base &&
          (comment.against ?? '') === shown.against &&
          (comment.commit ?? '') === shown.commit,
      )
      .map((comment) => comment.path),
  )
  const seen: SeenDiff[] = []
  for (const path of paths) {
    const entry = entries.get(path)
    if (!entry || entry.version !== versions.get(path) || entry.diff.state === 'error') continue
    seen.push({
      path,
      base: shown.base,
      ...(shown.against ? { against: shown.against } : {}),
      ...(shown.commit ? { commit: shown.commit } : {}),
      state: entry.diff.state,
      text: entry.diff.text,
    })
  }
  return seen
}
