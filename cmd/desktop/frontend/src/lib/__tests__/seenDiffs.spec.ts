import { describe, expect, it } from 'vitest'
import { seenDiffs } from '../seenDiffs'
import { fileVersion, type DiffEntry } from '../../composables/useFileDiffs'
import type { ChangedFile } from '../../../bindings/github.com/colonyops/hive/cmd/desktop/internal/adapter/wailsui/models'
import type { ChangesComment } from '../../stores/useChangesReview'

const file = (path: string, stamp = '1'): ChangedFile =>
  ({ path, status: 'modified', additions: 1, deletions: 0, stamp }) as unknown as ChangedFile

const entry = (f: ChangedFile, text: string, state = 'text'): DiffEntry => ({
  version: fileVersion(f),
  diff: { path: f.path, state, text, error: '' },
})

const comment = (path: string, over: Partial<ChangesComment> = {}): Omit<ChangesComment, 'id'> => ({
  path,
  startSide: 'additions',
  startLine: 1,
  endSide: 'additions',
  endLine: 1,
  quote: '+x',
  base: 'branch',
  version: '',
  text: 'x',
  ...over,
})

const branch = { base: 'branch', against: '', commit: '' }

describe('seenDiffs', () => {
  it('takes the current diff of each commented file in the shown comparison, once', () => {
    const a = file('a.go')
    const got = seenDiffs(
      [comment('a.go'), comment('a.go', { startLine: 4 })],
      branch,
      [a],
      new Map([['a.go', entry(a, '+a')]]),
    )
    expect(got).toEqual([{ path: 'a.go', base: 'branch', state: 'text', text: '+a' }])
  })

  it('leaves out a stale diff, an unread file, an error, and a comment from another comparison', () => {
    const stale = file('stale.go', '2')
    const broken = file('broken.go')
    const staged = file('staged.go')
    const entries = new Map<string, DiffEntry>([
      ['stale.go', { ...entry(stale, '+old'), version: fileVersion(file('stale.go', '1')) }],
      ['broken.go', entry(broken, '', 'error')],
      ['staged.go', entry(staged, '+branch')],
    ])
    const got = seenDiffs(
      [
        comment('stale.go'),
        comment('unread.go'),
        comment('broken.go'),
        comment('staged.go', { base: 'staged', staged: true }),
        comment('', { kind: 'review' }),
      ],
      branch,
      [stale, broken, file('unread.go'), staged],
      entries,
    )
    expect(got).toEqual([])
  })

  it('matches a branch comparison against a chosen ref only for comments made against it', () => {
    const a = file('a.go')
    const shown = { base: 'branch', against: 'refs/heads/release', commit: '' }
    const entries = new Map([['a.go', entry(a, '+a')]])
    expect(seenDiffs([comment('a.go')], shown, [a], entries)).toEqual([])
    expect(seenDiffs([comment('a.go', { against: 'refs/heads/release' })], shown, [a], entries)).toEqual([
      { path: 'a.go', base: 'branch', against: 'refs/heads/release', state: 'text', text: '+a' },
    ])
  })

  it('matches a commit comparison only for comments on that commit', () => {
    const a = file('a.go')
    const shown = { base: 'commit', against: '', commit: 'abc' }
    const entries = new Map([['a.go', entry(a, '+a')]])
    expect(seenDiffs([comment('a.go', { base: 'commit', commit: 'def' })], shown, [a], entries)).toEqual([])
    expect(seenDiffs([comment('a.go', { base: 'commit', commit: 'abc' })], shown, [a], entries)).toEqual([
      { path: 'a.go', base: 'commit', commit: 'abc', state: 'text', text: '+a' },
    ])
  })
})
