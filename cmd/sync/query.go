package main

const countRawPayloadsSQL = `
	SELECT COUNT(*), COALESCE(SUM(CASE WHEN is_immutable = 1 THEN 1 ELSE 0 END), 0)
	FROM raw_sleeper_payloads
`
