-- Review archive

-- name: InsertReviewArchive :exec
INSERT INTO review_archive (
    id, event, session_id, session_name, remote, branch, base_ref, head, code_agent, recorded_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: InsertReviewArchiveComment :exec
INSERT INTO review_archive_comments (
    id, archive_id, position, comment_key, source, outcome, author, reviewer_agent, severity,
    kind, path, comparison, against, commit_id, start_side, start_line, end_side, end_line, quote, text, replies
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: InsertReviewArchiveFile :exec
INSERT INTO review_archive_files (
    archive_id, path, comparison, against, commit_id, captured, state, diff, clipped
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListReviewArchive :many
SELECT * FROM review_archive a
WHERE a.recorded_at >= sqlc.arg(since)
  AND (CAST(sqlc.arg(before) AS INTEGER) = 0 OR a.recorded_at < CAST(sqlc.arg(before) AS INTEGER))
  AND (CAST(sqlc.arg(repo) AS TEXT) = '' OR instr(lower(a.remote), lower(CAST(sqlc.arg(repo) AS TEXT))) > 0)
  AND (CAST(sqlc.arg(code_agent) AS TEXT) = '' OR a.code_agent = CAST(sqlc.arg(code_agent) AS TEXT))
  AND (CAST(sqlc.arg(outcome) AS TEXT) = '' OR EXISTS (
      SELECT 1 FROM review_archive_comments c
      WHERE c.archive_id = a.id AND c.outcome = CAST(sqlc.arg(outcome) AS TEXT)
  ))
ORDER BY a.recorded_at DESC, a.id
LIMIT sqlc.arg(lim);

-- name: ListReviewArchiveComments :many
SELECT * FROM review_archive_comments
WHERE archive_id IN (sqlc.slice(archive_ids))
ORDER BY archive_id, position;

-- name: ListReviewArchiveFiles :many
SELECT * FROM review_archive_files
WHERE archive_id IN (sqlc.slice(archive_ids))
ORDER BY archive_id, path, comparison, against, commit_id;

-- name: DeleteReviewArchiveBefore :execrows
DELETE FROM review_archive WHERE recorded_at < ?;
