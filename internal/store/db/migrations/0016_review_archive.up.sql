-- A human's review feedback on a session's changes, kept so agents can learn
-- from it. One row per event: a Send, or the dismissal of agent comments. No
-- foreign key to sessions, because a record must outlive its session.
CREATE TABLE review_archive (
    id TEXT PRIMARY KEY,
    event TEXT NOT NULL,
    session_id TEXT NOT NULL,
    session_name TEXT NOT NULL,
    remote TEXT NOT NULL,
    branch TEXT NOT NULL,
    base_ref TEXT NOT NULL,
    head TEXT NOT NULL,
    code_agent TEXT NOT NULL,
    recorded_at INTEGER NOT NULL
);

CREATE INDEX idx_review_archive_recorded_at ON review_archive(recorded_at);

CREATE TABLE review_archive_comments (
    id TEXT PRIMARY KEY,
    archive_id TEXT NOT NULL REFERENCES review_archive(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    comment_key TEXT NOT NULL,
    source TEXT NOT NULL,
    outcome TEXT NOT NULL,
    author TEXT NOT NULL,
    reviewer_agent TEXT NOT NULL,
    severity TEXT NOT NULL,
    kind TEXT NOT NULL,
    path TEXT NOT NULL,
    comparison TEXT NOT NULL,
    against TEXT NOT NULL,
    commit_id TEXT NOT NULL,
    start_side TEXT NOT NULL,
    start_line INTEGER NOT NULL,
    end_side TEXT NOT NULL,
    end_line INTEGER NOT NULL,
    quote TEXT NOT NULL,
    text TEXT NOT NULL,
    replies TEXT NOT NULL
);

CREATE INDEX idx_review_archive_comments_archive_id ON review_archive_comments(archive_id);

-- The diff of each commented file in the comparison the comment used.
-- captured is seen when the Diff view supplied it, and late when it was read
-- after delivery and may hold the agent's later edits.
CREATE TABLE review_archive_files (
    archive_id TEXT NOT NULL REFERENCES review_archive(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    comparison TEXT NOT NULL,
    against TEXT NOT NULL,
    commit_id TEXT NOT NULL,
    captured TEXT NOT NULL,
    state TEXT NOT NULL,
    diff TEXT NOT NULL,
    clipped INTEGER NOT NULL,
    PRIMARY KEY (archive_id, path, comparison, against, commit_id)
);
