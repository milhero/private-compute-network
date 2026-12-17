CREATE TABLE devices (
    name      TEXT PRIMARY KEY,
    roles     TEXT NOT NULL,
    tags      TEXT NOT NULL DEFAULT '',
    os        TEXT NOT NULL DEFAULT '',
    arch      TEXT NOT NULL DEFAULT '',
    runtime   TEXT NOT NULL DEFAULT '',
    version   TEXT NOT NULL DEFAULT '',
    isolated  INTEGER NOT NULL DEFAULT 0,
    blocked   TEXT NOT NULL DEFAULT '',
    paused    TEXT NOT NULL DEFAULT '',
    limits    TEXT NOT NULL DEFAULT '{}',
    load      TEXT NOT NULL DEFAULT '{}',
    last_seen INTEGER NOT NULL DEFAULT 0,
    revoked   INTEGER NOT NULL DEFAULT 0,
    created   INTEGER NOT NULL
);

CREATE TABLE certs (
    serial    TEXT PRIMARY KEY,
    device    TEXT NOT NULL,
    not_after INTEGER NOT NULL,
    revoked   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX certs_device ON certs(device);

CREATE TABLE codes (
    hash    TEXT PRIMARY KEY,
    name    TEXT NOT NULL,
    roles   TEXT NOT NULL,
    expires INTEGER NOT NULL,
    used    INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE jobs (
    id               TEXT PRIMARY KEY,
    project          TEXT NOT NULL,
    name             TEXT NOT NULL,
    spec             TEXT NOT NULL,
    state            TEXT NOT NULL,
    device           TEXT NOT NULL DEFAULT '',
    pinned           TEXT NOT NULL DEFAULT '',
    attempt          INTEGER NOT NULL DEFAULT 0,
    lease_gen        INTEGER NOT NULL DEFAULT 0,
    snapshot_blob    TEXT NOT NULL DEFAULT '',
    result_blob      TEXT NOT NULL DEFAULT '',
    commit_hash      TEXT NOT NULL DEFAULT '',
    dirty            INTEGER NOT NULL DEFAULT 0,
    submitted_by     TEXT NOT NULL,
    exit_code        INTEGER,
    error            TEXT NOT NULL DEFAULT '',
    local            INTEGER NOT NULL DEFAULT 0,
    cancel_requested INTEGER NOT NULL DEFAULT 0,
    timings          TEXT NOT NULL DEFAULT '{}',
    log_gen          INTEGER NOT NULL DEFAULT 0,
    log_seq          INTEGER NOT NULL DEFAULT 0,
    log_bytes        INTEGER NOT NULL DEFAULT 0,
    created          INTEGER NOT NULL,
    assigned         INTEGER NOT NULL DEFAULT 0,
    started          INTEGER NOT NULL DEFAULT 0,
    finished         INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX jobs_state ON jobs(state, created);
CREATE INDEX jobs_device ON jobs(device, state);

-- Chunks are numbered per lease generation; start is the byte offset in the whole log, across
-- attempts, and orders the chunks.
CREATE TABLE logs (
    job   TEXT NOT NULL,
    gen   INTEGER NOT NULL,
    seq   INTEGER NOT NULL,
    start INTEGER NOT NULL,
    data  BLOB NOT NULL,
    PRIMARY KEY (job, gen, seq)
);

CREATE TABLE audit (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    at     INTEGER NOT NULL,
    actor  TEXT NOT NULL,
    action TEXT NOT NULL,
    target TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT ''
);

CREATE TABLE secrets (
    project TEXT NOT NULL,
    name    TEXT NOT NULL,
    nonce   BLOB NOT NULL,
    value   BLOB NOT NULL,
    PRIMARY KEY (project, name)
);

CREATE TABLE toolboxes (
    name    TEXT NOT NULL,
    version TEXT NOT NULL,
    arch    TEXT NOT NULL,
    blob    TEXT NOT NULL,
    created INTEGER NOT NULL,
    PRIMARY KEY (name, version, arch)
);
