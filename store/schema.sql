-- kenrei library schema. Claims and papers are many-to-many; every link has a type.

CREATE TABLE IF NOT EXISTS papers (
    id       INTEGER PRIMARY KEY,
    citekey  TEXT NOT NULL UNIQUE,
    doi      TEXT NOT NULL DEFAULT '',
    title    TEXT NOT NULL DEFAULT '',
    authors  TEXT NOT NULL DEFAULT '',
    year     TEXT NOT NULL DEFAULT '',
    venue    TEXT NOT NULL DEFAULT '',
    added_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS papers_doi ON papers(doi) WHERE doi <> '';

CREATE TABLE IF NOT EXISTS claims (
    id         INTEGER PRIMARY KEY,
    text       TEXT NOT NULL,
    tags       TEXT NOT NULL DEFAULT '',   -- comma separated
    note       TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS links (
    id       INTEGER PRIMARY KEY,
    claim_id INTEGER NOT NULL REFERENCES claims(id) ON DELETE CASCADE,
    paper_id INTEGER NOT NULL REFERENCES papers(id) ON DELETE CASCADE,
    type     TEXT NOT NULL CHECK (type IN ('supports', 'partially supports', 'contradicts')),
    page     TEXT NOT NULL DEFAULT '',
    quote    TEXT NOT NULL DEFAULT '',
    UNIQUE (claim_id, paper_id)
);
CREATE INDEX IF NOT EXISTS links_paper ON links(paper_id);

-- Full-text index over claim text, tags and notes (external content table).
-- Porter stemming lets "regulate" in a draft match "regulates" in a claim.
CREATE VIRTUAL TABLE IF NOT EXISTS claims_fts USING fts5(
    text, tags, note,
    content = 'claims', content_rowid = 'id',
    tokenize = 'porter unicode61'
);

CREATE TRIGGER IF NOT EXISTS claims_ai AFTER INSERT ON claims BEGIN
    INSERT INTO claims_fts(rowid, text, tags, note) VALUES (new.id, new.text, new.tags, new.note);
END;
CREATE TRIGGER IF NOT EXISTS claims_ad AFTER DELETE ON claims BEGIN
    INSERT INTO claims_fts(claims_fts, rowid, text, tags, note) VALUES ('delete', old.id, old.text, old.tags, old.note);
END;
CREATE TRIGGER IF NOT EXISTS claims_au AFTER UPDATE ON claims BEGIN
    INSERT INTO claims_fts(claims_fts, rowid, text, tags, note) VALUES ('delete', old.id, old.text, old.tags, old.note);
    INSERT INTO claims_fts(rowid, text, tags, note) VALUES (new.id, new.text, new.tags, new.note);
END;

-- Drafts written on the Write page: Markdown with Pandoc-style citations, [@Smith2020].
CREATE TABLE IF NOT EXISTS documents (
    id         INTEGER PRIMARY KEY,
    title      TEXT NOT NULL DEFAULT '',
    body       TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Images pasted or dropped into drafts, served at /images/{id}.
CREATE TABLE IF NOT EXISTS images (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL DEFAULT '',
    mime       TEXT NOT NULL,
    data       BLOB NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Keyword counts run from the Count page (kenrei count in the browser).
-- summary is JSON (totals and one ratio per keyword); papers is JSON (each
-- paper's PubMed details and which keywords it mentions). Abstracts are
-- not kept.
CREATE TABLE IF NOT EXISTS count_runs (
    id            INTEGER PRIMARY KEY,
    query         TEXT NOT NULL,
    keywords      TEXT NOT NULL,              -- JSON array
    include_title INTEGER NOT NULL DEFAULT 0,
    mode          TEXT NOT NULL DEFAULT 'abstract', -- abstract, fulltext, fulltext-only or methods-only
    status        TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'failed', 'stopped')),
    progress      TEXT NOT NULL DEFAULT '',
    error         TEXT NOT NULL DEFAULT '',
    summary       TEXT NOT NULL DEFAULT '',
    papers        TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL DEFAULT (datetime('now')),
    finished_at   TEXT NOT NULL DEFAULT ''
);

-- Flows: kenryu pipelines kept in the library, drawn into documents as
-- figures. graph is the plain graph kenryu runs (nodes, settings, links);
-- canvas is the node editor's own copy, with positions and sizes. hash
-- identifies the graph and ignores where nodes sit on the canvas.
CREATE TABLE IF NOT EXISTS flows (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL DEFAULT '',
    graph      TEXT NOT NULL DEFAULT '{"nodes":[],"links":[]}',
    canvas     TEXT NOT NULL DEFAULT '',
    hash       TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Frozen copies of a flow, made when a figure is pinned. A graph is frozen
-- once: pinning again without changes reuses its version.
CREATE TABLE IF NOT EXISTS flow_versions (
    flow_id    INTEGER NOT NULL REFERENCES flows(id) ON DELETE CASCADE,
    version    INTEGER NOT NULL,
    graph      TEXT NOT NULL,
    canvas     TEXT NOT NULL DEFAULT '',
    hash       TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY (flow_id, version),
    UNIQUE (flow_id, hash)
);

-- Figures drawn from a flow's node. version 0 is the flow as it is now,
-- redrawn when it changes; a pinned version's figure is drawn once and kept.
-- node_key is kenryu's cache key for the node (function source, settings
-- and inputs), so a figure can tell when the code behind it has changed.
CREATE TABLE IF NOT EXISTS flow_figures (
    flow_id    INTEGER NOT NULL REFERENCES flows(id) ON DELETE CASCADE,
    version    INTEGER NOT NULL,
    node       TEXT NOT NULL,
    hash       TEXT NOT NULL,
    node_key   TEXT NOT NULL DEFAULT '',
    png        BLOB NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY (flow_id, version, node)
);

-- Decks: presentations drawn and animated in the browser. scene is the deck
-- editor's JSON (slides of objects; objects with the same id on consecutive
-- slides morph). style is a reference style key from cite/. document_id
-- links a deck made from a draft; deleting the draft keeps the deck.
CREATE TABLE IF NOT EXISTS decks (
    id          INTEGER PRIMARY KEY,
    title       TEXT NOT NULL DEFAULT '',
    scene       TEXT NOT NULL DEFAULT '',
    style       TEXT NOT NULL DEFAULT 'apa',
    document_id INTEGER REFERENCES documents(id) ON DELETE SET NULL,
    created_at  TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Each slide's final look as a PNG, drawn by the browser when the deck is
-- saved. slide is the slide's stable id, not its position; hash says what
-- the picture shows, so unchanged slides are not sent again. Used for
-- thumbnails, PDF export and slides shown in drafts (/deck/{id}/{slide}.png).
CREATE TABLE IF NOT EXISTS deck_frames (
    deck_id INTEGER NOT NULL REFERENCES decks(id) ON DELETE CASCADE,
    slide   TEXT NOT NULL,
    hash    TEXT NOT NULL,
    png     BLOB NOT NULL,
    PRIMARY KEY (deck_id, slide)
);
