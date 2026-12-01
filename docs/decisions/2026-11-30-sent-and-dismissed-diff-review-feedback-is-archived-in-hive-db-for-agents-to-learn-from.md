# Sent and dismissed diff review feedback is archived in hive.db for agents to learn from

- **Status:** accepted
- **Date:** 2026-11-30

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

1. **A review archive in `hive.db`**: `review_archive`, one row per Send or
   dismissal, with `review_archive_comments` and `review_archive_files`. It has
   no foreign key to `sessions`, so a record outlives its session, and copies
   the session's name, remote, branch, base ref, HEAD, and coding agent.

2. **Hive Desktop records; the engine stores.** Only the desktop sees the
   user's comments, so it records after a Send lands and after a dismissal. It
   writes the `hive.db` of its own machine, a server's session included. A
   failed record is logged and never fails the user's action.

3. **The diff kept is the one the user saw.** Send passes the diffs the view
   holds of the commented files, and the desktop records in the background, so
   Send waits on nothing new. A file the view did not hold is read after
   delivery and marked `late`, because the agent may already have edited it.

4. **Dismissed and delivered are different calls.** A dismissal records the
   agent comment as `dismissed`, with the thread the user wrote under it. A
   comment Send delivered is recorded as `accepted` by the Send and then
   removed without a second record.

5. **`review.keep_sent` bounds it**: off, 30d, 90d (the default), 365d or
   forever, read live. Off stops recording and deletes what is kept. The
   desktop prunes at start, every hour, and when the app's setting pane
   changes it; a hand edit of `settings.yaml` deletes at the next hourly
   prune. A setting that cannot be read records and prunes nothing, so a
   broken file never shortens Forever.

6. **Agents read it through one engine op**, `review_archive.list`, on the
   drive toolset, which also generates `hive review archive list`.

## Consequences

- The archive is per machine. The op runs anywhere, so on a server it reads
  that server's archive, which is empty unless a desktop records there.
- A review restored from the Sent list and sent again is recorded again; the
  comment keys repeat, so a reader can tell.
- Drive document reviews are not archived.
