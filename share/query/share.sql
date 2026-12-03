-- name: ListMigrations :many
SELECT name FROM migrations;

-- name: RecordMigration :exec
INSERT INTO migrations (name) VALUES (?);

-- name: CreateLinkCode :exec
INSERT INTO link_codes (code, username, expires_at) VALUES (?, ?, ?);

-- name: TakeLinkCode :one
DELETE FROM link_codes WHERE code = ? AND expires_at > CURRENT_TIMESTAMP RETURNING username;

-- name: SetLink :exec
INSERT INTO links (login, username) VALUES (?, ?)
ON CONFLICT (login) DO UPDATE SET username = excluded.username;

-- name: GetLink :one
SELECT username FROM links WHERE login = ?;

-- name: ListLinksOf :many
SELECT login FROM links WHERE username = ?;

-- name: GetArtifact :one
SELECT * FROM artifacts WHERE owner = ? AND slug = ?;

-- name: GetArtifactByID :one
SELECT * FROM artifacts WHERE id = ?;

-- name: CreateArtifact :one
INSERT INTO artifacts (owner, slug, title, description, conversation_id)
VALUES (?, ?, ?, ?, ?) RETURNING *;

-- name: UpdateArtifact :exec
UPDATE artifacts SET title = ?, description = ?, access = ?, conversation_id = ?, status = ?,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: DeleteArtifact :exec
DELETE FROM artifacts WHERE id = ?;

-- name: ListArtifacts :many
-- Everything the given principals own, were granted, or may see as host users.
SELECT a.* FROM artifacts a
WHERE a.access = 'everyone'
   OR a.id IN (
        -- One subquery over owners and grantees: sqlc expands a slice only once.
        SELECT x.artifact_id FROM (
            SELECT o.id AS artifact_id, o.owner AS principal FROM artifacts o
            UNION ALL
            SELECT g.artifact_id, g.principal FROM grants g
        ) AS x WHERE x.principal IN (sqlc.slice('principals')))
ORDER BY a.updated_at DESC;

-- name: CreateVersion :one
INSERT INTO versions (artifact_id, number, author, agent, message, manifest)
VALUES (?1, (SELECT COALESCE(MAX(number), 0) + 1 FROM versions WHERE artifact_id = ?1), ?2, ?3, ?4, ?5)
RETURNING *;

-- name: ListVersions :many
SELECT * FROM versions WHERE artifact_id = ? ORDER BY number DESC;

-- name: GetVersion :one
SELECT * FROM versions WHERE artifact_id = ? AND number = ?;

-- name: LatestVersion :one
SELECT * FROM versions WHERE artifact_id = ? ORDER BY number DESC LIMIT 1;

-- name: SetGrant :exec
INSERT INTO grants (artifact_id, principal, role) VALUES (?, ?, ?)
ON CONFLICT (artifact_id, principal) DO UPDATE SET role = excluded.role;

-- name: DeleteGrant :exec
DELETE FROM grants WHERE artifact_id = ? AND principal = ?;

-- name: ListGrants :many
SELECT * FROM grants WHERE artifact_id = ? ORDER BY principal;

-- name: CreateComment :one
INSERT INTO comments (artifact_id, parent_id, author, agent, version, block, block_text, quote, body, asked)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING *;

-- name: GetComment :one
SELECT * FROM comments WHERE id = ? AND artifact_id = ?;

-- name: ListComments :many
SELECT * FROM comments WHERE artifact_id = ? ORDER BY id;

-- name: SetCommentResolved :exec
UPDATE comments SET resolved = ? WHERE id = ?;

-- name: DeleteComment :exec
DELETE FROM comments WHERE id = ?;

-- name: ListReactions :many
SELECT r.* FROM reactions r JOIN comments c ON c.id = r.comment_id
WHERE c.artifact_id = ? ORDER BY r.rowid;

-- name: AddReaction :execrows
INSERT INTO reactions (comment_id, author, emoji) VALUES (?, ?, ?) ON CONFLICT DO NOTHING;

-- name: DeleteReaction :exec
DELETE FROM reactions WHERE comment_id = ? AND author = ? AND emoji = ?;

-- name: ListMentions :many
-- Comments that ask the owner's Shelley for something and were not taken yet.
SELECT c.*, a.owner, a.slug, a.title, a.conversation_id
FROM comments c JOIN artifacts a ON a.id = c.artifact_id
WHERE a.owner = ? AND a.conversation_id != '' AND c.asked AND NOT c.delivered
ORDER BY c.id;

-- name: MarkDelivered :exec
UPDATE comments SET delivered = TRUE
WHERE comments.id = ? AND artifact_id IN (SELECT a.id FROM artifacts a WHERE a.owner = ?);

-- name: SetSeen :exec
INSERT INTO seen (artifact_id, principal, version) VALUES (?, ?, ?)
ON CONFLICT (artifact_id, principal) DO UPDATE SET version = MAX(seen.version, excluded.version);

-- name: GetSeen :one
SELECT version FROM seen WHERE artifact_id = ? AND principal = ?;

-- name: SetCommentAsked :exec
UPDATE comments SET asked = TRUE WHERE id = ?;

-- name: GetCommentByID :one
SELECT * FROM comments WHERE id = ?;
