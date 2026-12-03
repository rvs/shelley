-- A tailnet login bound to a UNIX user of this host.
CREATE TABLE links (
    login TEXT PRIMARY KEY,
    username TEXT NOT NULL
);

-- One-time codes that create a link.
CREATE TABLE link_codes (
    code TEXT PRIMARY KEY,
    username TEXT NOT NULL,
    expires_at TIMESTAMP NOT NULL
);

CREATE TABLE artifacts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    owner TEXT NOT NULL,
    slug TEXT NOT NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    -- restricted: owner and grants only. everyone: any user of this host or tailnet may view.
    access TEXT NOT NULL DEFAULT 'restricted',
    -- The Shelley conversation that published it; mentions of @shelley go there.
    conversation_id TEXT NOT NULL DEFAULT '',
    -- What the agent says it is doing, as JSON; empty when idle.
    status TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (owner, slug)
);

CREATE TABLE versions (
    artifact_id INTEGER NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
    number INTEGER NOT NULL,
    author TEXT NOT NULL,
    agent BOOLEAN NOT NULL,
    message TEXT NOT NULL DEFAULT '',
    -- JSON object: path -> sha256 of the blob.
    manifest TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (artifact_id, number)
);

CREATE TABLE grants (
    artifact_id INTEGER NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
    -- A UNIX username or a tailnet login.
    principal TEXT NOT NULL,
    role TEXT NOT NULL, -- view | edit
    PRIMARY KEY (artifact_id, principal)
);

CREATE TABLE comments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    artifact_id INTEGER NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
    parent_id INTEGER REFERENCES comments(id) ON DELETE CASCADE,
    author TEXT NOT NULL,
    agent BOOLEAN NOT NULL,
    version INTEGER NOT NULL,
    block TEXT NOT NULL DEFAULT '',
    block_text TEXT NOT NULL DEFAULT '',
    quote TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL,
    resolved BOOLEAN NOT NULL DEFAULT FALSE,
    -- asked: this comment is for the Shelley that published the page. Set at
    -- once when the owner or an editor mentions @shelley; a viewer's mention
    -- waits for the owner to pass it on. delivered: that Shelley has taken it.
    asked BOOLEAN NOT NULL DEFAULT FALSE,
    delivered BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX comments_artifact ON comments(artifact_id);

CREATE TABLE reactions (
    comment_id INTEGER NOT NULL REFERENCES comments(id) ON DELETE CASCADE,
    author TEXT NOT NULL,
    emoji TEXT NOT NULL,
    PRIMARY KEY (comment_id, author, emoji)
);

-- The newest version each user has read or published. Publishing over a
-- version the user has not seen is refused.
CREATE TABLE seen (
    artifact_id INTEGER NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
    principal TEXT NOT NULL,
    version INTEGER NOT NULL,
    PRIMARY KEY (artifact_id, principal)
);
