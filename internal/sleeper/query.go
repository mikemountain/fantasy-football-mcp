package sleeper

const (
	selectSyncStateByKeySQL = `SELECT last_synced_at, status FROM sync_state WHERE resource_key = ?`

	selectCachedRawPayloadSQL = `SELECT payload_json, sha256, is_immutable, fetched_at FROM raw_sleeper_payloads WHERE endpoint = ?`

	upsertRawPayloadSQL = `
		INSERT INTO raw_sleeper_payloads (endpoint, payload_json, sha256, is_immutable, fetched_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(endpoint) DO UPDATE SET
			payload_json = excluded.payload_json,
			sha256       = excluded.sha256,
			is_immutable = excluded.is_immutable,
			fetched_at   = excluded.fetched_at
	`

	upsertSyncStateSQL = `
		INSERT INTO sync_state (resource_key, last_synced_at, status, payload_hash)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(resource_key) DO UPDATE SET
			last_synced_at = excluded.last_synced_at,
			status         = excluded.status,
			payload_hash   = excluded.payload_hash
	`
)
