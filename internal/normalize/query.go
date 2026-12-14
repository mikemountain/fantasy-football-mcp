package normalize

const (
	// Raw payload lookups (normalizer.go)
	selectLeagueRawPayloadsSQL = `
		SELECT endpoint, payload_json
		FROM raw_sleeper_payloads
		WHERE endpoint LIKE '/league/%'
		ORDER BY endpoint ASC
	`

	selectRawPayloadByEndpointSQL = `SELECT payload_json FROM raw_sleeper_payloads WHERE endpoint = ?`

	selectRawPayloadsByPrefixSQL = `SELECT endpoint, payload_json FROM raw_sleeper_payloads WHERE endpoint LIKE ? ORDER BY endpoint ASC`

	// Managers & aliases (normalizer.go)
	upsertManagerSQL = `
		INSERT INTO managers (manager_id, canonical_name, notes)
		VALUES (?, ?, NULL)
		ON CONFLICT(manager_id) DO UPDATE SET
			canonical_name = excluded.canonical_name
	`

	upsertManagerAliasSQL = `
		INSERT INTO manager_sleeper_aliases (sleeper_user_id, manager_id, display_name, username, avatar)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(sleeper_user_id) DO UPDATE SET
			manager_id   = excluded.manager_id,
			display_name = excluded.display_name,
			username     = excluded.username,
			avatar       = excluded.avatar
	`

	ensureManagerSQL = `
		INSERT INTO managers (manager_id, canonical_name, notes)
		VALUES (?, ?, NULL)
		ON CONFLICT(manager_id) DO NOTHING
	`

	ensureManagerAliasSQL = `
		INSERT INTO manager_sleeper_aliases (sleeper_user_id, manager_id, display_name, username, avatar)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(sleeper_user_id) DO NOTHING
	`

	pruneOrphanManagersSQL = `
		DELETE FROM managers
		WHERE manager_id NOT IN (SELECT DISTINCT manager_id FROM manager_sleeper_aliases)
		  AND manager_id NOT IN (SELECT DISTINCT manager_id FROM season_teams WHERE manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT manager_id FROM season_team_co_owners)
		  AND manager_id NOT IN (SELECT DISTINCT team1_manager_id FROM matchups WHERE team1_manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT team2_manager_id FROM matchups WHERE team2_manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT manager_id FROM team_weeks WHERE manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT opponent_manager_id FROM team_weeks WHERE opponent_manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT manager_id FROM draft_slots WHERE manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT manager_id FROM draft_picks WHERE manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT creator_manager_id FROM transactions WHERE creator_manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT owner_manager_id FROM traded_picks WHERE owner_manager_id IS NOT NULL)
		  AND manager_id NOT IN (SELECT DISTINCT original_manager_id FROM traded_picks WHERE original_manager_id IS NOT NULL)
	`

	// Players (players.go)
	upsertPlayerSQL = `
		INSERT INTO players (
			player_id, full_name, first_name, last_name, position,
			fantasy_positions_json, nfl_team, status, active, is_defense,
			injury_status, age, years_exp, jersey_number, college,
			search_rank, search_full_name
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(player_id) DO UPDATE SET
			full_name              = excluded.full_name,
			first_name             = excluded.first_name,
			last_name              = excluded.last_name,
			position               = excluded.position,
			fantasy_positions_json = excluded.fantasy_positions_json,
			nfl_team               = excluded.nfl_team,
			status                 = excluded.status,
			active                 = excluded.active,
			is_defense             = excluded.is_defense,
			injury_status          = excluded.injury_status,
			age                    = excluded.age,
			years_exp              = excluded.years_exp,
			jersey_number          = excluded.jersey_number,
			college                = excluded.college,
			search_rank            = excluded.search_rank,
			search_full_name       = excluded.search_full_name
	`

	selectExistingPlayersSQL = `SELECT player_id, position, fantasy_positions_json FROM players`

	insertStubPlayerSQL = `
		INSERT INTO players (player_id, full_name, position, nfl_team, active, is_defense)
		VALUES (?, ?, ?, ?, 0, ?)
		ON CONFLICT(player_id) DO NOTHING
	`

	// Season & league rules (season.go)
	insertLeagueSQL = `
		INSERT INTO leagues (
			league_id, season, name, status, league_type,
			previous_league_id, is_supplemental, total_rosters, divisions_count,
			start_week, playoff_week_start, final_leg, playoff_teams, playoff_type,
			max_keepers, waiver_type, waiver_budget, trade_deadline,
			settings_json, metadata_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	insertLeagueDivisionSQL = `
		INSERT INTO league_divisions (league_id, division_id, name)
		VALUES (?, ?, ?)
	`

	insertLeagueRosterSlotSQL = `
		INSERT INTO league_roster_slots (league_id, slot_index, slot_type, is_starter)
		VALUES (?, ?, ?, ?)
	`

	insertLeagueScoringRuleSQL = `
		INSERT INTO league_scoring_rules (league_id, stat_key, points_norm, points_raw)
		VALUES (?, ?, ?, ?)
	`

	insertSeasonTeamSQL = `
		INSERT INTO season_teams (
			league_id, roster_id, owner_user_id, manager_id, division_id,
			team_name, is_commissioner, wins, losses, ties,
			fpts, fpts_against, ppts, waiver_budget_used,
			regular_season_rank, final_standing, made_playoffs, is_champion,
			record_string, streak
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	insertSeasonTeamCoOwnerSQL = `
		INSERT INTO season_team_co_owners (league_id, roster_id, sleeper_user_id, manager_id)
		VALUES (?, ?, ?, ?)
	`

	insertBracketMatchSQL = `
		INSERT INTO bracket_matches (
			league_id, bracket_type, match_num, round, week,
			t1_roster_id, t2_roster_id, winner_roster_id, loser_roster_id,
			placement_rank, t1_from_match, t1_from_outcome,
			t2_from_match, t2_from_outcome,
			t1_original_roster_id, t2_original_roster_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	insertMatchupSQL = `
		INSERT INTO matchups (
			league_id, week, matchup_id, game_type,
			bracket_type, bracket_round, bracket_match_num, placement_rank,
			team1_roster_id, team1_manager_id, team1_points,
			team2_roster_id, team2_manager_id, team2_points,
			winner_roster_id, loser_roster_id, is_tie, margin
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	insertTeamWeekSQL = `
		INSERT INTO team_weeks (
			league_id, week, roster_id, manager_id, matchup_id,
			game_type, opponent_roster_id, opponent_manager_id,
			points, custom_points, effective_points, opponent_points,
			result, bench_points, optimal_points
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	insertTeamWeekPlayerSQL = `
		INSERT INTO team_week_players (
			league_id, week, roster_id, player_id, points,
			is_starter, starter_slot_index, starter_slot_type
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`

	insertDraftSQL = `
		INSERT INTO drafts (
			draft_id, league_id, season, status, draft_type,
			rounds, teams, reversal_round, pick_timer,
			start_time, last_picked, settings_json, metadata_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	insertDraftSlotSQL = `
		INSERT INTO draft_slots (draft_id, draft_slot, roster_id, sleeper_user_id, manager_id)
		VALUES (?, ?, ?, ?, ?)
	`

	insertDraftPickSQL = `
		INSERT INTO draft_picks (
			draft_id, pick_no, league_id, round, draft_slot, pick_in_round,
			roster_id, picked_by_user_id, manager_id, player_id, is_keeper,
			player_name_snapshot, position_snapshot, nfl_team_snapshot, years_exp_snapshot
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	insertTransactionSQL = `
		INSERT INTO transactions (
			transaction_id, league_id, week, leg, type, status,
			creator_user_id, creator_manager_id, waiver_bid, waiver_seq,
			created_at, status_updated_at, notes
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	insertTransactionRosterSQL = `
		INSERT INTO transaction_rosters (transaction_id, roster_id, consented)
		VALUES (?, ?, ?)
	`

	insertTransactionAssetPlayerAddSQL = `
		INSERT INTO transaction_assets (
			transaction_id, asset_type, direction, roster_id,
			counterparty_roster_id, player_id,
			pick_season, pick_round, pick_original_roster_id, faab_amount
		) VALUES (?, 'player', 'add', ?, ?, ?, NULL, NULL, NULL, NULL)
	`

	insertTransactionAssetPlayerDropSQL = `
		INSERT INTO transaction_assets (
			transaction_id, asset_type, direction, roster_id,
			counterparty_roster_id, player_id,
			pick_season, pick_round, pick_original_roster_id, faab_amount
		) VALUES (?, 'player', 'drop', ?, ?, ?, NULL, NULL, NULL, NULL)
	`

	insertTransactionAssetPickAddSQL = `
		INSERT INTO transaction_assets (
			transaction_id, asset_type, direction, roster_id,
			counterparty_roster_id, player_id,
			pick_season, pick_round, pick_original_roster_id, faab_amount
		) VALUES (?, 'draft_pick', 'add', ?, ?, NULL, ?, ?, ?, NULL)
	`

	insertTransactionAssetPickDropSQL = `
		INSERT INTO transaction_assets (
			transaction_id, asset_type, direction, roster_id,
			counterparty_roster_id, player_id,
			pick_season, pick_round, pick_original_roster_id, faab_amount
		) VALUES (?, 'draft_pick', 'drop', ?, ?, NULL, ?, ?, ?, NULL)
	`

	insertTransactionAssetFAABAddSQL = `
		INSERT INTO transaction_assets (
			transaction_id, asset_type, direction, roster_id,
			counterparty_roster_id, player_id,
			pick_season, pick_round, pick_original_roster_id, faab_amount
		) VALUES (?, 'faab', 'add', ?, ?, NULL, NULL, NULL, NULL, ?)
	`

	insertTransactionAssetFAABDropSQL = `
		INSERT INTO transaction_assets (
			transaction_id, asset_type, direction, roster_id,
			counterparty_roster_id, player_id,
			pick_season, pick_round, pick_original_roster_id, faab_amount
		) VALUES (?, 'faab', 'drop', ?, ?, NULL, NULL, NULL, NULL, ?)
	`

	upsertTradedPickSQL = `
		INSERT INTO traded_picks (
			league_id, season, round, original_roster_id,
			owner_roster_id, previous_owner_roster_id,
			owner_manager_id, original_manager_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(league_id, season, round, original_roster_id) DO UPDATE SET
			owner_roster_id          = excluded.owner_roster_id,
			previous_owner_roster_id = excluded.previous_owner_roster_id,
			owner_manager_id         = excluded.owner_manager_id,
			original_manager_id      = excluded.original_manager_id
	`
)

// clearLeagueDeleteStmts deletes all Silver rows for a league in strict leaf-to-root order.
var clearLeagueDeleteStmts = []string{
	`DELETE FROM transaction_assets WHERE transaction_id IN (SELECT transaction_id FROM transactions WHERE league_id = ?)`,
	`DELETE FROM transaction_rosters WHERE transaction_id IN (SELECT transaction_id FROM transactions WHERE league_id = ?)`,
	`DELETE FROM transactions WHERE league_id = ?`,
	`DELETE FROM traded_picks WHERE league_id = ?`,
	`DELETE FROM draft_picks WHERE league_id = ?`,
	`DELETE FROM draft_slots WHERE draft_id IN (SELECT draft_id FROM drafts WHERE league_id = ?)`,
	`DELETE FROM drafts WHERE league_id = ?`,
	`DELETE FROM team_week_players WHERE league_id = ?`,
	`DELETE FROM team_weeks WHERE league_id = ?`,
	`DELETE FROM matchups WHERE league_id = ?`,
	`DELETE FROM bracket_matches WHERE league_id = ?`,
	`DELETE FROM season_team_co_owners WHERE league_id = ?`,
	`DELETE FROM season_teams WHERE league_id = ?`,
	`DELETE FROM league_scoring_rules WHERE league_id = ?`,
	`DELETE FROM league_roster_slots WHERE league_id = ?`,
	`DELETE FROM league_divisions WHERE league_id = ?`,
	`DELETE FROM leagues WHERE league_id = ?`,
}
