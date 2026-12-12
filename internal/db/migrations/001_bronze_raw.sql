CREATE TABLE IF NOT EXISTS raw_sleeper_payloads (
    endpoint TEXT PRIMARY KEY,
    payload_json TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    is_immutable INTEGER NOT NULL DEFAULT 0,
    fetched_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sync_state (
    resource_key TEXT PRIMARY KEY,
    last_synced_at TEXT NOT NULL,
    status TEXT NOT NULL,
    payload_hash TEXT
);
