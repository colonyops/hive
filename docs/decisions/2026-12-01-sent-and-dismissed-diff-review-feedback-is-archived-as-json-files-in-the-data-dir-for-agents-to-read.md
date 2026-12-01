# Sent and dismissed diff review feedback is archived as JSON files in the data dir for agents to read

- **Status:** accepted
- **Date:** 2026-12-01

## Context

The feedback a user gives in the Diff view is a record of what agents get
wrong, and an agent could read it to turn repeated corrections into lint
rules, tests, or tooling. Today it does not last: the user's comments leave
browser storage after Send
([ADR comments-on-a-session-s-diffs-stay-in-browser-storage-until-they-are-sent](2026-10-30-comments-on-a-session-s-diffs-stay-in-browser-storage-until-they-are-sent.md)),
and an agent comment leaves `hive.db` when it is sent or dismissed
([ADR agent-reviews-of-a-session-s-diff-live-in-hive-db-and-are-sent-with-the-user-s-comments](2026-11-04-agent-reviews-of-a-session-s-diff-live-in-hive-db-and-are-sent-with-the-user-s-comments.md)).
A session's clone, and often its branch, is gone by the time anyone reads the
feedback back.

## Decision

1. **One JSON file per Send or dismissal** at
   `<data dir>/reviews/<owner>/<repo>/<YYYYMMDDTHHMMSSZ>-<id>.json`, or under
   `_unknown/` when the remote names no repository. The file copies the
   session's name, remote, branch, base ref, HEAD, and coding agent, so it
   outlives the session. The `ArchivedReview` JSON tags are the format.

2. **Agents read the files directly.** There is no table, engine op, MCP
   tool, or CLI command. Agents already list, grep, and parse files, and the
   archive is write-once data that nothing in hive queries. A `hive.db` table
   cost a migration, sqlc queries, a store, an op, and a paged filter API for
   no reader that needed them.

3. **Hive Desktop records.** Only the desktop sees the user's comments, so it
   records after a Send lands and after a dismissal, into its own machine's
   data dir, a server's session included. A failed record is logged and never
   fails the user's action.

4. **The diff kept is the one the user saw.** Send passes the diffs the view
   holds of the commented files, and the desktop records in the background, so
   Send waits on nothing new. A file the view did not hold is read after
   delivery and marked `late`, because the agent may already have edited it.

5. **Dismissed and delivered are different calls.** A dismissal records the
   agent comment as `dismissed`, with the thread the user wrote under it. A
   comment Send delivered is recorded as `accepted` by the Send and then
   removed without a second record.

6. **`review.keep_sent` bounds it**: off, 30d, 90d (the default), 365d or
   forever, read live. Off stops recording and deletes what is kept. The
   desktop prunes at start, every hour, and when the app's setting pane
   changes it. Prune reads a record's age from its file name and deletes only
   names it writes, so other files under `reviews/` stay. A setting that
   cannot be read records and prunes nothing, so a broken file never shortens
   Forever.

## Consequences

- The archive is per machine. A server has no archive unless a desktop runs
  there.
- The file layout is a contract with agents and the user's own scripts. A
  change to it needs the same care as a change to a public schema.
- A review restored from the Sent list and sent again is recorded again; the
  comment keys repeat, so a reader can tell.
- Drive document reviews are not archived.
