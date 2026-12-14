package verify

const (
	// Shared helpers
	selectLeaguesSQL = `
		SELECT
			league_id, season, name, status, previous_league_id,
			is_supplemental, total_rosters, start_week,
			playoff_week_start, final_leg, playoff_teams, playoff_type
		FROM leagues
		ORDER BY season ASC, league_id ASC
	`

	selectRawPayloadByEndpointSQL = `SELECT payload_json FROM raw_sleeper_payloads WHERE endpoint = ?`

	// Check 1: Season Coverage
	selectRawLeagueEndpointsSQL = `
		SELECT endpoint FROM raw_sleeper_payloads WHERE endpoint LIKE '/league/%'
	`

	countSeasonTeamsByLeagueSQL = `
		SELECT league_id, COUNT(*) FROM season_teams GROUP BY league_id
	`

	// Check 2: Identity & Continuity
	danglingSeasonTeamsMissingManagerSQL = `
		SELECT l.season, st.league_id, 0, st.roster_id, COALESCE(st.owner_user_id, ''), COALESCE(st.manager_id, '')
		FROM season_teams st
		JOIN leagues l ON l.league_id = st.league_id
		LEFT JOIN managers m ON m.manager_id = st.manager_id
		WHERE st.manager_id IS NULL OR m.manager_id IS NULL
		ORDER BY l.season, st.roster_id
	`

	danglingSeasonTeamsAliasMismatchSQL = `
		SELECT l.season, st.league_id, 0, st.roster_id, st.owner_user_id, COALESCE(st.manager_id, '')
		FROM season_teams st
		JOIN leagues l ON l.league_id = st.league_id
		LEFT JOIN manager_sleeper_aliases a ON a.sleeper_user_id = st.owner_user_id
		WHERE st.owner_user_id IS NOT NULL
		  AND (a.manager_id IS NULL OR a.manager_id != st.manager_id)
		ORDER BY l.season, st.roster_id
	`

	danglingTeamWeeksMissingManagerSQL = `
		SELECT l.season, tw.league_id, tw.week, tw.roster_id, '', COALESCE(tw.manager_id, '')
		FROM team_weeks tw
		JOIN leagues l ON l.league_id = tw.league_id
		LEFT JOIN managers m ON m.manager_id = tw.manager_id
		WHERE tw.manager_id IS NULL OR m.manager_id IS NULL
		ORDER BY l.season, tw.week, tw.roster_id
	`

	danglingTeamWeeksOpponentMissingManagerSQL = `
		SELECT l.season, tw.league_id, tw.week, tw.roster_id, '', COALESCE(tw.opponent_manager_id, '')
		FROM team_weeks tw
		JOIN leagues l ON l.league_id = tw.league_id
		LEFT JOIN managers m ON m.manager_id = tw.opponent_manager_id
		WHERE tw.opponent_roster_id IS NOT NULL
		  AND (tw.opponent_manager_id IS NULL OR m.manager_id IS NULL)
		ORDER BY l.season, tw.week, tw.roster_id
	`

	danglingDraftPicksMissingManagerSQL = `
		SELECT l.season, dp.league_id, dp.pick_no, dp.roster_id, COALESCE(dp.picked_by_user_id, ''), COALESCE(dp.manager_id, '')
		FROM draft_picks dp
		JOIN leagues l ON l.league_id = dp.league_id
		LEFT JOIN managers m ON m.manager_id = dp.manager_id
		WHERE dp.manager_id IS NULL OR m.manager_id IS NULL
		ORDER BY l.season, dp.pick_no
	`

	danglingDraftPicksAliasMismatchSQL = `
		SELECT l.season, dp.league_id, dp.pick_no, dp.roster_id, dp.picked_by_user_id, COALESCE(dp.manager_id, '')
		FROM draft_picks dp
		JOIN leagues l ON l.league_id = dp.league_id
		LEFT JOIN manager_sleeper_aliases a ON a.sleeper_user_id = dp.picked_by_user_id
		WHERE dp.picked_by_user_id IS NOT NULL
		  AND (a.manager_id IS NULL OR a.manager_id != dp.manager_id)
		ORDER BY l.season, dp.pick_no
	`

	danglingTransactionsMissingCreatorManagerSQL = `
		SELECT l.season, t.league_id, t.week, 0, COALESCE(t.creator_user_id, ''), COALESCE(t.creator_manager_id, '')
		FROM transactions t
		JOIN leagues l ON l.league_id = t.league_id
		LEFT JOIN managers m ON m.manager_id = t.creator_manager_id
		WHERE t.creator_manager_id IS NULL OR m.manager_id IS NULL
		ORDER BY l.season, t.week, t.transaction_id
	`

	danglingTransactionsAliasMismatchSQL = `
		SELECT l.season, t.league_id, t.week, 0, t.creator_user_id, COALESCE(t.creator_manager_id, '')
		FROM transactions t
		JOIN leagues l ON l.league_id = t.league_id
		LEFT JOIN manager_sleeper_aliases a ON a.sleeper_user_id = t.creator_user_id
		WHERE t.creator_user_id IS NOT NULL
		  AND (a.manager_id IS NULL OR a.manager_id != t.creator_manager_id)
		ORDER BY l.season, t.week, t.transaction_id
	`

	selectAliasManagerSQL = `
		SELECT a.manager_id, a.display_name, a.username
		FROM manager_sleeper_aliases a
		JOIN managers m ON m.manager_id = a.manager_id
		WHERE a.sleeper_user_id = ?
	`

	selectManagerSeasonsInRangeSQL = `
		SELECT DISTINCT l.season
		FROM season_teams st
		JOIN leagues l ON l.league_id = st.league_id
		WHERE st.manager_id = ?
		  AND l.season BETWEEN ? AND ?
	`

	selectFranchiseEraSeasonsSQL = `
		SELECT l.season, l.league_id, COALESCE(st.manager_id, ''), COALESCE(m.canonical_name, ''),
		       COALESCE(a.display_name, ''), COALESCE(a.username, '')
		FROM season_teams st
		JOIN leagues l ON l.league_id = st.league_id
		LEFT JOIN managers m ON m.manager_id = st.manager_id
		LEFT JOIN manager_sleeper_aliases a ON a.sleeper_user_id = st.owner_user_id
		WHERE st.roster_id = ?
		  AND l.season BETWEEN ? AND ?
		ORDER BY l.season ASC
	`

	// Check 3: Regular-Season Score & Record Reconciliation
	reconcileRegularSeasonSQL = `
		SELECT
			st.roster_id,
			st.wins, st.losses, st.ties, st.fpts,
			COALESCE(SUM(CASE WHEN tw.result = 'W' THEN 1 ELSE 0 END), 0) AS calc_w,
			COALESCE(SUM(CASE WHEN tw.result = 'L' THEN 1 ELSE 0 END), 0) AS calc_l,
			COALESCE(SUM(CASE WHEN tw.result = 'T' THEN 1 ELSE 0 END), 0) AS calc_t,
			COALESCE(SUM(tw.effective_points), 0.0) AS calc_fpts,
			COUNT(tw.week) AS reg_weeks
		FROM season_teams st
		LEFT JOIN team_weeks tw
			ON tw.league_id = st.league_id
			AND tw.roster_id = st.roster_id
			AND tw.week BETWEEN ? AND ?
		WHERE st.league_id = ?
		GROUP BY st.roster_id
		ORDER BY st.roster_id ASC
	`

	selectStarterPointsSumMismatchesSQL = `
		SELECT
			l.season,
			tw.league_id,
			tw.week,
			tw.roster_id,
			tw.points,
			COALESCE(SUM(CASE WHEN twp.is_starter = 1 THEN twp.points ELSE 0.0 END), 0.0) AS starter_sum
		FROM team_weeks tw
		JOIN leagues l ON l.league_id = tw.league_id
		LEFT JOIN team_week_players twp
			ON twp.league_id = tw.league_id
			AND twp.week = tw.week
			AND twp.roster_id = tw.roster_id
		WHERE tw.custom_points IS NULL
		GROUP BY tw.league_id, tw.week, tw.roster_id
		HAVING ABS(tw.points - COALESCE(SUM(CASE WHEN twp.is_starter = 1 THEN twp.points ELSE 0.0 END), 0.0)) > ?
		ORDER BY l.season ASC, tw.week ASC, tw.roster_id ASC
	`

	// Check 4: Playoff Bracket Reconciliation
	countBracketMatchesByTypeSQL = `
		SELECT COUNT(*) FROM bracket_matches WHERE league_id = ? AND bracket_type = ?
	`

	selectLeagueTeamWeekPointsSQL = `
		SELECT week, roster_id, effective_points
		FROM team_weeks
		WHERE league_id = ?
	`

	selectLeagueMatchupPairsSQL = `
		SELECT week, team1_roster_id, team2_roster_id
		FROM matchups
		WHERE league_id = ? AND team2_roster_id IS NOT NULL
	`

	selectLeagueBracketMatchesSQL = `
		SELECT
			bracket_type, match_num, round, week,
			t1_roster_id, t2_roster_id, winner_roster_id, loser_roster_id,
			placement_rank, t1_original_roster_id, t2_original_roster_id
		FROM bracket_matches
		WHERE league_id = ?
		ORDER BY bracket_type ASC, round ASC, match_num ASC
	`

	selectLeagueFinalStandingsSQL = `
		SELECT roster_id, final_standing, is_champion
		FROM season_teams
		WHERE league_id = ?
		ORDER BY roster_id ASC
	`

	// Check 5: Draft & Keeper Sanity
	selectDraftSummariesSQL = `
		SELECT
			d.draft_id, d.league_id, l.season, d.status, d.rounds, d.teams, l.total_rosters,
			COUNT(dp.pick_no) AS pick_count,
			COALESCE(SUM(CASE WHEN dp.is_keeper = 1 THEN 1 ELSE 0 END), 0) AS keeper_count
		FROM drafts d
		JOIN leagues l ON l.league_id = d.league_id
		LEFT JOIN draft_picks dp ON dp.draft_id = d.draft_id
		GROUP BY d.draft_id
		ORDER BY l.season ASC, d.draft_id ASC
	`

	// Check 6: Transactions & Players Completeness
	countTransactionsByStatusSQL = `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN status = 'complete' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END), 0)
		FROM transactions
	`

	countLeaguesBySeason2025SQL = `SELECT COUNT(*) FROM leagues WHERE season = 2025`

	countFailed2025WaiversSQL = `
		SELECT COUNT(*)
		FROM transactions t
		JOIN leagues l ON l.league_id = t.league_id
		WHERE l.season = 2025 AND t.type = 'waiver' AND t.status = 'failed'
	`

	selectRawPayloadsByPrefixSQL = `
		SELECT endpoint, payload_json
		FROM raw_sleeper_payloads
		WHERE endpoint LIKE ?
	`

	countLeagueTransactionsSQL = `
		SELECT COUNT(*) FROM transactions WHERE league_id = ?
	`

	missingPlayersTeamWeekPlayersSQL = `
		SELECT DISTINCT twp.player_id
		FROM team_week_players twp
		LEFT JOIN players p ON p.player_id = twp.player_id
		WHERE p.player_id IS NULL
		ORDER BY twp.player_id
	`

	missingPlayersDraftPicksSQL = `
		SELECT DISTINCT dp.player_id
		FROM draft_picks dp
		LEFT JOIN players p ON p.player_id = dp.player_id
		WHERE p.player_id IS NULL
		  AND (dp.player_name_snapshot IS NULL OR TRIM(dp.player_name_snapshot) = '')
		ORDER BY dp.player_id
	`

	missingPlayersTransactionAssetsSQL = `
		SELECT DISTINCT ta.player_id
		FROM transaction_assets ta
		LEFT JOIN players p ON p.player_id = ta.player_id
		WHERE ta.player_id IS NOT NULL
		  AND p.player_id IS NULL
		ORDER BY ta.player_id
	`

	selectUnresolvedStubPlayersSQL = `
		SELECT p.player_id
		FROM players p
		WHERE p.full_name = p.player_id
		  AND p.position IS NULL
		  AND (
			EXISTS (SELECT 1 FROM team_week_players twp WHERE twp.player_id = p.player_id)
			OR EXISTS (SELECT 1 FROM transaction_assets ta WHERE ta.player_id = p.player_id)
			OR EXISTS (SELECT 1 FROM draft_picks dp WHERE dp.player_id = p.player_id AND (dp.player_name_snapshot IS NULL OR TRIM(dp.player_name_snapshot) = ''))
		  )
		ORDER BY p.player_id
	`

	countPlayersSQL = `SELECT COUNT(*) FROM players`

	// Check 7: Optimal Lineup Sanity
	selectTeamWeeksForOptimalSanitySQL = `
		SELECT
			l.season, tw.league_id, tw.week, tw.roster_id,
			tw.points, tw.custom_points, tw.effective_points, tw.optimal_points
		FROM team_weeks tw
		JOIN leagues l ON l.league_id = tw.league_id
		ORDER BY l.season ASC, tw.week ASC, tw.roster_id ASC
	`
)
