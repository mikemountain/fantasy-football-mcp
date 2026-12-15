package analytics

import "fmt"

const (
	// Repository helpers (repository.go)
	pragmaDatabaseListSQL = `PRAGMA database_list;`

	// League, manager, and player resolution (resolve.go)
	selectLeagueByIDSQL = `
		SELECT league_id, season, name, status, is_supplemental, total_rosters,
		       playoff_teams, playoff_week_start, max_keepers, waiver_budget, trade_deadline
		FROM leagues
		WHERE league_id = ?
		  AND (? = 1 OR is_supplemental = 0)
	`

	selectLeagueBySeasonSQL = `
		SELECT league_id, season, name, status, is_supplemental, total_rosters,
		       playoff_teams, playoff_week_start, max_keepers, waiver_budget, trade_deadline
		FROM leagues
		WHERE season = ?
		  AND (? = 1 OR is_supplemental = 0)
		ORDER BY is_supplemental ASC, league_id ASC
		LIMIT 1
	`

	selectLatestLeagueSQL = `
		SELECT league_id, season, name, status, is_supplemental, total_rosters,
		       playoff_teams, playoff_week_start, max_keepers, waiver_budget, trade_deadline
		FROM leagues
		WHERE (? = 1 OR is_supplemental = 0)
		ORDER BY season DESC, is_supplemental ASC, league_id ASC
		LIMIT 1
	`

	selectAllManagersSQL = `SELECT manager_id, canonical_name FROM managers ORDER BY manager_id ASC`

	selectAllManagerAliasesSQL = `
		SELECT manager_id, sleeper_user_id, display_name, COALESCE(username, '')
		FROM manager_sleeper_aliases
		ORDER BY sleeper_user_id ASC
	`

	selectDistinctManagerTeamNamesSQL = `
		SELECT DISTINCT manager_id, team_name
		FROM season_teams
		WHERE manager_id IS NOT NULL AND team_name IS NOT NULL AND TRIM(team_name) != ''
	`

	searchPlayersByNameSQL = `
		SELECT
			p.player_id,
			p.full_name,
			COALESCE(p.position, ''),
			COALESCE(p.nfl_team, ''),
			COALESCE(p.status, ''),
			COALESCE(p.injury_status, ''),
			p.age,
			p.years_exp,
			COALESCE(p.search_rank, 9999999) AS search_rank,
			(
				CASE WHEN EXISTS (SELECT 1 FROM team_week_players twp WHERE twp.player_id = p.player_id) THEN 1 ELSE 0 END +
				CASE WHEN EXISTS (SELECT 1 FROM draft_picks dp WHERE dp.player_id = p.player_id) THEN 1 ELSE 0 END +
				CASE WHEN EXISTS (SELECT 1 FROM transaction_assets ta WHERE ta.player_id = p.player_id) THEN 1 ELSE 0 END
			) AS league_relevance
		FROM players p
		WHERE LOWER(p.full_name) LIKE ?
		   OR LOWER(COALESCE(p.search_full_name, '')) LIKE ?
		ORDER BY league_relevance DESC, search_rank ASC, p.full_name ASC
		LIMIT 50
	`

	selectLeagueActivePlayersSQL = `
		SELECT DISTINCT
			p.player_id, p.full_name, COALESCE(p.position, ''), COALESCE(p.nfl_team, ''),
			COALESCE(p.status, ''), COALESCE(p.injury_status, ''), p.age, p.years_exp
		FROM players p
		WHERE EXISTS (SELECT 1 FROM team_week_players twp WHERE twp.player_id = p.player_id)
		   OR EXISTS (SELECT 1 FROM draft_picks dp WHERE dp.player_id = p.player_id)
		   OR EXISTS (SELECT 1 FROM transaction_assets ta WHERE ta.player_id = p.player_id)
	`

	selectPlayerByIDSQL = `
		SELECT
			player_id, full_name, COALESCE(position, ''), COALESCE(nfl_team, ''),
			COALESCE(status, ''), COALESCE(injury_status, ''), age, years_exp
		FROM players
		WHERE player_id = ?
	`

	// Seasons, rules, standings, and brackets (seasons_rules.go)
	selectSeasonsSummarySQL = `
		SELECT
			l.league_id,
			l.season,
			l.name,
			l.status,
			l.is_supplemental,
			l.total_rosters,
			l.divisions_count,
			l.start_week,
			l.playoff_week_start,
			l.final_leg,
			l.playoff_teams,
			l.max_keepers,
			l.waiver_budget,
			l.trade_deadline,
			champ.manager_id,
			champ.canonical_name,
			champ.team_name
		FROM leagues l
		LEFT JOIN v_season_standings champ
			ON champ.league_id = l.league_id
		   AND champ.is_champion = 1
		WHERE (? = 1 OR l.is_supplemental = 0)
		ORDER BY l.season ASC, l.is_supplemental ASC, l.league_id ASC
	`

	selectSeasonRulesSQL = `
		SELECT rule_category, rule_key, is_starter, rule_value, rule_value_raw
		FROM v_rule_changes
		WHERE league_id = ?
		ORDER BY rule_category ASC, is_starter DESC, rule_key ASC
	`

	selectSeasonStandingsSQL = `
		SELECT
			vs.league_id,
			vs.season,
			vs.is_supplemental,
			vs.league_name,
			vs.division_id,
			COALESCE(vs.division_name, ''),
			vs.roster_id,
			COALESCE(vs.manager_id, ''),
			COALESCE(vs.canonical_name, ''),
			COALESCE(vs.team_name, ''),
			vs.wins,
			vs.losses,
			vs.ties,
			vs.fpts,
			vs.fpts_against,
			vs.ppts,
			vs.waiver_budget_used,
			vs.regular_season_rank,
			vs.final_standing,
			vs.made_playoffs,
			vs.is_champion,
			COALESCE(ms.all_play_wins, 0),
			COALESCE(ms.all_play_losses, 0),
			COALESCE(ms.all_play_ties, 0),
			COALESCE(ms.avg_bench_points, 0),
			ms.lineup_efficiency,
			COALESCE(vs.record_string, ''),
			COALESCE(vs.streak, '')
		FROM v_season_standings vs
		LEFT JOIN v_manager_season_summary ms
			ON ms.league_id = vs.league_id
		   AND ms.roster_id = vs.roster_id
		WHERE vs.league_id = ?
		ORDER BY
			CASE WHEN vs.final_standing IS NOT NULL THEN 0 ELSE 1 END ASC,
			vs.final_standing ASC,
			CASE WHEN vs.regular_season_rank IS NOT NULL THEN 0 ELSE 1 END ASC,
			vs.regular_season_rank ASC,
			vs.wins DESC,
			vs.fpts DESC,
			vs.roster_id ASC
	`

	selectPlayoffBracketSQL = `
		SELECT
			bm.bracket_type,
			bm.match_num,
			bm.round,
			bm.week,
			bm.placement_rank,
			bm.t1_roster_id,
			COALESCE(st1.manager_id, ''),
			COALESCE(m1.canonical_name, ''),
			COALESCE(st1.team_name, ''),
			tw1.effective_points,
			bm.t2_roster_id,
			COALESCE(st2.manager_id, ''),
			COALESCE(m2.canonical_name, ''),
			COALESCE(st2.team_name, ''),
			tw2.effective_points,
			bm.winner_roster_id,
			COALESCE(mw.canonical_name, ''),
			bm.loser_roster_id,
			bm.t1_from_match,
			bm.t1_from_outcome,
			bm.t2_from_match,
			bm.t2_from_outcome,
			bm.t1_original_roster_id,
			bm.t2_original_roster_id
		FROM bracket_matches bm
		LEFT JOIN season_teams st1 ON st1.league_id = bm.league_id AND st1.roster_id = bm.t1_roster_id
		LEFT JOIN managers m1 ON m1.manager_id = st1.manager_id
		LEFT JOIN team_weeks tw1 ON tw1.league_id = bm.league_id AND tw1.week = bm.week AND tw1.roster_id = bm.t1_roster_id
		LEFT JOIN season_teams st2 ON st2.league_id = bm.league_id AND st2.roster_id = bm.t2_roster_id
		LEFT JOIN managers m2 ON m2.manager_id = st2.manager_id
		LEFT JOIN team_weeks tw2 ON tw2.league_id = bm.league_id AND tw2.week = bm.week AND tw2.roster_id = bm.t2_roster_id
		LEFT JOIN season_teams stw ON stw.league_id = bm.league_id AND stw.roster_id = bm.winner_roster_id
		LEFT JOIN managers mw ON mw.manager_id = stw.manager_id
		WHERE bm.league_id = ?
		  AND (? = '' OR bm.bracket_type = ?)
		ORDER BY bm.bracket_type ASC, bm.round ASC, bm.match_num ASC
	`

	// Drafts & keepers (drafts_keepers.go)
	selectPrimaryDraftSQL = `
		SELECT draft_id, status, draft_type, rounds, teams
		FROM drafts
		WHERE league_id = ?
		ORDER BY CASE WHEN status = 'complete' THEN 0 ELSE 1 END ASC, draft_id ASC
		LIMIT 1
	`

	selectDraftSlotsSQL = `
		SELECT
			ds.draft_slot,
			ds.roster_id,
			COALESCE(ds.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			COALESCE(st.team_name, '')
		FROM draft_slots ds
		LEFT JOIN managers m ON m.manager_id = ds.manager_id
		LEFT JOIN season_teams st ON st.league_id = ? AND st.roster_id = ds.roster_id
		WHERE ds.draft_id = ?
		ORDER BY ds.draft_slot ASC
	`

	selectDraftPicksSQL = `
		WITH roster_player_pts AS (
			SELECT
				twp.league_id,
				twp.roster_id,
				twp.player_id,
				ROUND(COALESCE(SUM(twp.points), 0), 2) AS total_points,
				ROUND(COALESCE(SUM(CASE WHEN twp.is_starter = 1 THEN twp.points ELSE 0 END), 0), 2) AS starter_points
			FROM team_week_players twp
			JOIN team_weeks tw
				ON tw.league_id = twp.league_id
			   AND tw.week = twp.week
			   AND tw.roster_id = twp.roster_id
			WHERE twp.league_id = ?
			  AND tw.result != 'PENDING'
			GROUP BY twp.league_id, twp.roster_id, twp.player_id
		)
		SELECT
			dp.pick_no,
			dp.round,
			dp.pick_in_round,
			dp.draft_slot,
			dp.roster_id,
			COALESCE(dp.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			COALESCE(st.team_name, ''),
			dp.player_id,
			COALESCE(p.full_name, dp.player_name_snapshot, dp.player_id),
			COALESCE(dp.position_snapshot, p.position, ''),
			COALESCE(dp.nfl_team_snapshot, p.nfl_team, ''),
			dp.is_keeper,
			COALESCE(rpp.total_points, 0),
			COALESCE(rpp.starter_points, 0)
		FROM draft_picks dp
		LEFT JOIN managers m ON m.manager_id = dp.manager_id
		LEFT JOIN season_teams st ON st.league_id = dp.league_id AND st.roster_id = dp.roster_id
		LEFT JOIN players p ON p.player_id = dp.player_id
		LEFT JOIN roster_player_pts rpp
			ON rpp.league_id = dp.league_id
		   AND rpp.roster_id = dp.roster_id
		   AND rpp.player_id = dp.player_id
		WHERE dp.draft_id = ?
		  AND (? = 0 OR dp.round = ?)
		  AND (? = '' OR dp.manager_id = ?)
		  AND (? = 0 OR dp.is_keeper = 1)
		ORDER BY dp.pick_no ASC
	`

	// Draft pick values (draft_values.go): every main-league pick with the player's
	// regular-season points that season on any roster in the league.
	selectDraftPickValuesSQL = `
		WITH player_points AS (
			SELECT
				twp.league_id,
				twp.player_id,
				ROUND(COALESCE(SUM(twp.points), 0), 2) AS points,
				COUNT(DISTINCT twp.week) AS weeks
			FROM team_week_players twp
			JOIN team_weeks tw
				ON tw.league_id = twp.league_id
			   AND tw.week = twp.week
			   AND tw.roster_id = twp.roster_id
			WHERE tw.game_type = 'regular'
			  AND tw.result != 'PENDING'
			GROUP BY twp.league_id, twp.player_id
		)
		SELECT
			dp.league_id,
			l.season,
			d.teams,
			dp.round,
			dp.pick_no,
			COALESCE(dp.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			dp.player_id,
			COALESCE(p.full_name, dp.player_name_snapshot, dp.player_id),
			COALESCE(dp.position_snapshot, p.position, ''),
			dp.is_keeper,
			(
				SELECT COUNT(*)
				FROM league_roster_slots s
				WHERE s.league_id = dp.league_id
				  AND s.is_starter = 1
				  AND s.slot_type = COALESCE(dp.position_snapshot, p.position)
			) AS starter_slots,
			COALESCE(pp.points, 0),
			COALESCE(pp.weeks, 0)
		FROM draft_picks dp
		JOIN drafts d ON d.draft_id = dp.draft_id
		JOIN leagues l ON l.league_id = dp.league_id
		LEFT JOIN managers m ON m.manager_id = dp.manager_id
		LEFT JOIN players p ON p.player_id = dp.player_id
		LEFT JOIN player_points pp
			ON pp.league_id = dp.league_id
		   AND pp.player_id = dp.player_id
		WHERE l.is_supplemental = 0
		ORDER BY l.season ASC, dp.draft_id ASC, dp.pick_no ASC
	`

	selectKeeperHistorySQL = `
		SELECT
			league_id,
			season,
			is_supplemental,
			league_name,
			draft_id,
			roster_id,
			COALESCE(manager_id, ''),
			COALESCE(manager_name, ''),
			COALESCE(team_name, ''),
			round,
			pick_no,
			pick_in_round,
			player_id,
			COALESCE(player_name, player_id),
			COALESCE(position, ''),
			COALESCE(nfl_team, ''),
			total_points,
			starter_points,
			weeks_rostered,
			weeks_started
		FROM v_keeper_history
		WHERE (? = 1 OR is_supplemental = 0)
		  AND (? = 0 OR season = ?)
		  AND (? = '' OR manager_id = ?)
		  AND (? = '' OR player_id = ?)
		ORDER BY season ASC, round ASC, pick_no ASC
	`

	// Manager career stats, leaderboard, and H2H templates (managers_h2h.go)
	managerCareerStatsSQLFmt = `
		WITH scoped AS (
			SELECT
				tw.league_id,
				tw.roster_id,
				SUM(CASE WHEN tw.result = 'W' THEN 1 ELSE 0 END) AS s_wins,
				SUM(CASE WHEN tw.result = 'L' THEN 1 ELSE 0 END) AS s_losses,
				SUM(CASE WHEN tw.result = 'T' THEN 1 ELSE 0 END) AS s_ties,
				ROUND(COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.effective_points END), 0), 2) AS s_pf,
				ROUND(COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.opponent_points END), 0), 2) AS s_pa,
				ROUND(COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.bench_points END), 0), 2) AS s_bench_total,
				SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN 1 ELSE 0 END) AS s_games,
				ROUND(COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.effective_points END), 0), 2) AS s_eff,
				ROUND(COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.optimal_points END), 0), 2) AS s_opt
			FROM team_weeks tw
			WHERE %s
			GROUP BY tw.league_id, tw.roster_id
		)
		SELECT
			ms.league_id,
			ms.season,
			ms.is_supplemental,
			ms.league_name,
			ms.league_status,
			ms.roster_id,
			COALESCE(ms.team_name, ''),
			COALESCE(sc.s_wins, 0),
			COALESCE(sc.s_losses, 0),
			COALESCE(sc.s_ties, 0),
			ms.regular_wins,
			ms.regular_losses,
			ms.regular_ties,
			ms.playoff_wins,
			ms.playoff_losses,
			ms.playoff_ties,
			ms.all_play_wins,
			ms.all_play_losses,
			ms.all_play_ties,
			COALESCE(sc.s_pf, 0),
			COALESCE(sc.s_pa, 0),
			COALESCE(sc.s_bench_total, 0),
			COALESCE(sc.s_games, 0),
			COALESCE(sc.s_eff, 0),
			COALESCE(sc.s_opt, 0),
			ms.regular_season_rank,
			ms.final_standing,
			ms.made_playoffs,
			ms.is_champion
		FROM v_manager_season_summary ms
		LEFT JOIN scoped sc
			ON sc.league_id = ms.league_id
		   AND sc.roster_id = ms.roster_id
		WHERE ms.manager_id = ?
		  AND (? = 1 OR ms.is_supplemental = 0)
		ORDER BY ms.season ASC, ms.is_supplemental ASC, ms.league_id ASC
	`

	allTimeLeaderboardSQLFmt = `
		WITH scoped AS (
			SELECT
				tw.league_id,
				tw.roster_id,
				SUM(CASE WHEN tw.result = 'W' THEN 1 ELSE 0 END) AS s_wins,
				SUM(CASE WHEN tw.result = 'L' THEN 1 ELSE 0 END) AS s_losses,
				SUM(CASE WHEN tw.result = 'T' THEN 1 ELSE 0 END) AS s_ties,
				COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.effective_points END), 0) AS s_pf,
				COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.opponent_points END), 0) AS s_pa,
				COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.bench_points END), 0) AS s_bench,
				SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN 1 ELSE 0 END) AS s_games,
				COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.effective_points END), 0) AS s_eff,
				COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.optimal_points END), 0) AS s_opt
			FROM team_weeks tw
			WHERE %s
			GROUP BY tw.league_id, tw.roster_id
		)
		SELECT
			ms.manager_id,
			COALESCE(ms.canonical_name, ''),
			COUNT(*) AS seasons_played,
			COALESCE(SUM(ms.is_champion), 0) AS championships,
			COALESCE(SUM(CASE WHEN ms.made_playoffs = 1 THEN 1 ELSE 0 END), 0) AS playoff_appearances,
			COALESCE(SUM(COALESCE(sc.s_wins, 0)), 0) AS wins,
			COALESCE(SUM(COALESCE(sc.s_losses, 0)), 0) AS losses,
			COALESCE(SUM(COALESCE(sc.s_ties, 0)), 0) AS ties,
			COALESCE(SUM(ms.regular_wins), 0) AS regular_wins,
			COALESCE(SUM(ms.regular_losses), 0) AS regular_losses,
			COALESCE(SUM(ms.regular_ties), 0) AS regular_ties,
			COALESCE(SUM(ms.playoff_wins), 0) AS playoff_wins,
			COALESCE(SUM(ms.playoff_losses), 0) AS playoff_losses,
			COALESCE(SUM(ms.playoff_ties), 0) AS playoff_ties,
			COALESCE(SUM(ms.all_play_wins), 0) AS all_play_wins,
			COALESCE(SUM(ms.all_play_losses), 0) AS all_play_losses,
			COALESCE(SUM(ms.all_play_ties), 0) AS all_play_ties,
			ROUND(COALESCE(SUM(COALESCE(sc.s_pf, 0)), 0), 2) AS pf,
			ROUND(COALESCE(SUM(COALESCE(sc.s_pa, 0)), 0), 2) AS pa,
			COALESCE(SUM(COALESCE(sc.s_bench, 0)), 0) AS total_bench,
			COALESCE(SUM(COALESCE(sc.s_games, 0)), 0) AS total_games,
			COALESCE(SUM(COALESCE(sc.s_eff, 0)), 0) AS total_eff,
			COALESCE(SUM(COALESCE(sc.s_opt, 0)), 0) AS total_opt
		FROM v_manager_season_summary ms
		LEFT JOIN scoped sc
			ON sc.league_id = ms.league_id
		   AND sc.roster_id = ms.roster_id
		WHERE ms.manager_id IS NOT NULL
		  AND (? = 1 OR ms.is_supplemental = 0)
		GROUP BY ms.manager_id, ms.canonical_name
	`

	headToHeadGamesSQLFmt = `
		SELECT
			league_id,
			season,
			is_supplemental,
			week,
			matchup_id,
			game_type,
			bracket_type,
			bracket_round,
			manager_a_points,
			manager_b_points,
			COALESCE(margin, 0),
			is_tie,
			winner_manager_id,
			winner_name
		FROM v_head_to_head_games
		WHERE manager_a_id = ?
		  AND manager_b_id = ?
		  AND is_completed = 1
		  AND (? = 1 OR is_supplemental = 0)
		  AND (? = 0 OR season = ?)
		  AND %s
		ORDER BY season ASC, week ASC, matchup_id ASC
	`

	// Matchups & box scores (matchups.go)
	selectWeekMatchupsSQL = `
		SELECT
			m.matchup_id,
			m.game_type,
			m.bracket_type,
			m.bracket_round,
			m.placement_rank,
			m.team1_roster_id,
			COALESCE(m.team1_manager_id, ''),
			COALESCE(ma1.canonical_name, ''),
			COALESCE(st1.team_name, ''),
			m.team1_points,
			m.team2_roster_id,
			COALESCE(m.team2_manager_id, ''),
			COALESCE(ma2.canonical_name, ''),
			COALESCE(st2.team_name, ''),
			m.team2_points,
			m.winner_roster_id,
			COALESCE(mw.canonical_name, ''),
			m.is_tie,
			m.margin
		FROM matchups m
		LEFT JOIN managers ma1 ON ma1.manager_id = m.team1_manager_id
		LEFT JOIN season_teams st1 ON st1.league_id = m.league_id AND st1.roster_id = m.team1_roster_id
		LEFT JOIN managers ma2 ON ma2.manager_id = m.team2_manager_id
		LEFT JOIN season_teams st2 ON st2.league_id = m.league_id AND st2.roster_id = m.team2_roster_id
		LEFT JOIN season_teams stw ON stw.league_id = m.league_id AND stw.roster_id = m.winner_roster_id
		LEFT JOIN managers mw ON mw.manager_id = stw.manager_id
		WHERE m.league_id = ?
		  AND m.week = ?
		ORDER BY m.matchup_id ASC
	`

	selectWeekByesSQL = `
		SELECT
			tw.roster_id,
			COALESCE(tw.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			COALESCE(st.team_name, ''),
			tw.effective_points,
			tw.bench_points,
			tw.optimal_points
		FROM team_weeks tw
		LEFT JOIN managers m ON m.manager_id = tw.manager_id
		LEFT JOIN season_teams st ON st.league_id = tw.league_id AND st.roster_id = tw.roster_id
		WHERE tw.league_id = ?
		  AND tw.week = ?
		  AND tw.matchup_id IS NULL
		ORDER BY tw.roster_id ASC
	`

	selectMatchupIDByRosterSQL = `
		SELECT matchup_id
		FROM team_weeks
		WHERE league_id = ? AND week = ? AND roster_id = ?
	`

	selectMatchupIDByManagerSQL = `
		SELECT matchup_id
		FROM team_weeks
		WHERE league_id = ? AND week = ? AND manager_id = ?
	`

	selectMatchupHeaderSQL = `
		SELECT game_type, team1_roster_id, team2_roster_id, margin, is_tie
		FROM matchups
		WHERE league_id = ? AND week = ? AND matchup_id = ?
	`

	selectMatchupTeamWeekSQL = `
		SELECT
			tw.roster_id,
			COALESCE(tw.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			COALESCE(st.team_name, ''),
			tw.result,
			tw.points,
			tw.custom_points,
			tw.effective_points,
			tw.bench_points,
			tw.optimal_points
		FROM team_weeks tw
		LEFT JOIN managers m ON m.manager_id = tw.manager_id
		LEFT JOIN season_teams st ON st.league_id = tw.league_id AND st.roster_id = tw.roster_id
		WHERE tw.league_id = ? AND tw.week = ? AND tw.roster_id = ?
	`

	selectMatchupLineupPlayersSQL = `
		SELECT
			twp.player_id,
			COALESCE(p.full_name, twp.player_id),
			COALESCE(p.position, ''),
			COALESCE(p.nfl_team, ''),
			twp.points,
			twp.is_starter,
			twp.starter_slot_index,
			COALESCE(twp.starter_slot_type, '')
		FROM team_week_players twp
		LEFT JOIN players p ON p.player_id = twp.player_id
		WHERE twp.league_id = ? AND twp.week = ? AND twp.roster_id = ?
		ORDER BY
			twp.is_starter DESC,
			CASE WHEN twp.is_starter = 1 THEN COALESCE(twp.starter_slot_index, 999) ELSE 0 END ASC,
			twp.points DESC,
			p.full_name ASC
	`

	// Player history (players.go)
	selectPlayerDraftsSQL = `
		SELECT
			dp.league_id,
			l.season,
			l.is_supplemental,
			dp.draft_id,
			dp.round,
			dp.pick_no,
			dp.pick_in_round,
			dp.roster_id,
			COALESCE(dp.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			dp.is_keeper
		FROM draft_picks dp
		JOIN leagues l ON l.league_id = dp.league_id
		LEFT JOIN managers m ON m.manager_id = dp.manager_id
		WHERE dp.player_id = ?
		  AND (? = 1 OR l.is_supplemental = 0)
		  AND (? = 0 OR l.season = ?)
		ORDER BY l.season ASC, dp.pick_no ASC
	`

	selectPlayerTransactionsSQL = `
		SELECT
			transaction_id,
			league_id,
			season,
			is_supplemental,
			week,
			type,
			status,
			direction,
			roster_id,
			COALESCE(manager_id, ''),
			COALESCE(manager_name, ''),
			COALESCE(counterparty_manager_name, ''),
			waiver_bid,
			COALESCE(notes, '')
		FROM v_transactions_detailed
		WHERE player_id = ?
		  AND (? = 1 OR is_supplemental = 0)
		  AND (? = 1 OR status = 'complete')
		  AND (? = 0 OR season = ?)
		ORDER BY season ASC, week ASC, COALESCE(created_at, 0) ASC, asset_id ASC
	`

	selectPlayerWeeklyLogsSQL = `
		SELECT
			twp.league_id,
			l.season,
			l.is_supplemental,
			twp.week,
			tw.game_type,
			twp.roster_id,
			COALESCE(tw.manager_id, ''),
			COALESCE(m.canonical_name, ''),
			twp.points,
			twp.is_starter,
			COALESCE(twp.starter_slot_type, '')
		FROM team_week_players twp
		JOIN team_weeks tw
			ON tw.league_id = twp.league_id
		   AND tw.week = twp.week
		   AND tw.roster_id = twp.roster_id
		JOIN leagues l ON l.league_id = twp.league_id
		LEFT JOIN managers m ON m.manager_id = tw.manager_id
		WHERE twp.player_id = ?
		  AND tw.result != 'PENDING'
		  AND (? = 1 OR l.is_supplemental = 0)
		  AND (? = 0 OR l.season = ?)
		ORDER BY l.season ASC, twp.week ASC, twp.roster_id ASC
	`

	// Manager game log (games.go)
	selectManagerGamesSQL = `
		SELECT
			l.season,
			tw.week,
			tw.game_type,
			COALESCE(tw.opponent_manager_id, ''),
			COALESCE(om.canonical_name, ''),
			tw.result,
			tw.effective_points,
			COALESCE(tw.opponent_points, 0)
		FROM team_weeks tw
		JOIN leagues l ON l.league_id = tw.league_id
		LEFT JOIN managers om ON om.manager_id = tw.opponent_manager_id
		WHERE tw.manager_id = ?
		  AND l.is_supplemental = 0
		ORDER BY l.season ASC, tw.week ASC, tw.league_id ASC, tw.roster_id ASC
	`

	// Transactions & FAAB (transactions_faab.go)
	selectTransactionsSQL = `
		SELECT
			t.transaction_id,
			t.league_id,
			l.season,
			l.is_supplemental,
			t.week,
			t.type,
			t.status,
			t.waiver_bid,
			t.waiver_seq,
			t.created_at,
			COALESCE(t.notes, ''),
			COALESCE(t.creator_manager_id, ''),
			COALESCE(cm.canonical_name, '')
		FROM transactions t
		JOIN leagues l ON l.league_id = t.league_id
		LEFT JOIN managers cm ON cm.manager_id = t.creator_manager_id
		WHERE (? = 1 OR l.is_supplemental = 0)
		  AND (? = 1 OR t.status = 'complete')
		  AND (? = 0 OR l.season = ?)
		  AND (? = 0 OR t.week = ?)
		  AND (? = '' OR LOWER(t.type) = ?)
		  AND (
			? = ''
			OR t.creator_manager_id = ?
			OR EXISTS (
				SELECT 1
				FROM transaction_rosters tr
				JOIN season_teams st ON st.league_id = t.league_id AND st.roster_id = tr.roster_id
				WHERE tr.transaction_id = t.transaction_id AND st.manager_id = ?
			)
			OR EXISTS (
				SELECT 1
				FROM transaction_assets ta
				JOIN season_teams st ON st.league_id = t.league_id AND st.roster_id = ta.roster_id
				WHERE ta.transaction_id = t.transaction_id AND st.manager_id = ?
			)
		  )
		  AND (
			? = ''
			OR EXISTS (
				SELECT 1
				FROM transaction_assets ta
				WHERE ta.transaction_id = t.transaction_id AND ta.player_id = ?
			)
		  )
		ORDER BY l.season DESC, t.week DESC, COALESCE(t.created_at, 0) DESC, t.transaction_id DESC
		LIMIT ?
	`

	selectTransactionAssetsByIDsSQLFmt = `
		SELECT
			transaction_id,
			asset_type,
			direction,
			roster_id,
			COALESCE(manager_id, ''),
			COALESCE(manager_name, ''),
			counterparty_roster_id,
			COALESCE(counterparty_manager_id, ''),
			COALESCE(counterparty_manager_name, ''),
			COALESCE(player_id, ''),
			COALESCE(player_name, ''),
			COALESCE(player_position, ''),
			COALESCE(player_nfl_team, ''),
			pick_season,
			pick_round,
			pick_original_roster_id,
			COALESCE(pick_original_manager_name, ''),
			faab_amount
		FROM v_transactions_detailed
		WHERE transaction_id IN (%s)
		  AND asset_id IS NOT NULL
		ORDER BY transaction_id ASC, asset_id ASC
	`

	selectFAABBidsSQL = `
		WITH waiver_tx AS (
			SELECT
				t.transaction_id,
				t.league_id,
				l.season,
				l.is_supplemental,
				t.week,
				t.status,
				t.waiver_bid,
				COALESCE(t.notes, '') AS notes,
				COALESCE(st_add.manager_id, st_any.manager_id, t.creator_manager_id, '') AS bid_manager_id,
				COALESCE(m_add.canonical_name, m_any.canonical_name, cm.canonical_name, '') AS bid_manager_name,
				COALESCE(ta_add.player_id, '') AS player_id,
				COALESCE(p.full_name, '') AS player_name,
				COALESCE(p.position, '') AS player_position
			FROM transactions t
			JOIN leagues l ON l.league_id = t.league_id
			LEFT JOIN managers cm ON cm.manager_id = t.creator_manager_id
			LEFT JOIN transaction_assets ta_add
				ON ta_add.id = (
					SELECT MIN(a.id)
					FROM transaction_assets a
					WHERE a.transaction_id = t.transaction_id
					  AND a.asset_type = 'player'
					  AND a.direction = 'add'
				)
			LEFT JOIN season_teams st_add
				ON st_add.league_id = t.league_id AND st_add.roster_id = ta_add.roster_id
			LEFT JOIN managers m_add ON m_add.manager_id = st_add.manager_id
			LEFT JOIN transaction_rosters tr_any
				ON tr_any.transaction_id = t.transaction_id
			   AND tr_any.roster_id = (
					SELECT MIN(tr2.roster_id)
					FROM transaction_rosters tr2
					WHERE tr2.transaction_id = t.transaction_id
			   )
			LEFT JOIN season_teams st_any
				ON st_any.league_id = t.league_id AND st_any.roster_id = tr_any.roster_id
			LEFT JOIN managers m_any ON m_any.manager_id = st_any.manager_id
			LEFT JOIN players p ON p.player_id = ta_add.player_id
			WHERE LOWER(t.type) = 'waiver'
			  AND t.waiver_bid IS NOT NULL
			  AND (? = 1 OR l.is_supplemental = 0)
			  AND (? = 1 OR t.status = 'complete')
			  AND (? = 0 OR l.season = ?)
		)
		SELECT
			transaction_id,
			season,
			is_supplemental,
			week,
			status,
			waiver_bid,
			bid_manager_id,
			bid_manager_name,
			player_id,
			player_name,
			player_position,
			notes
		FROM waiver_tx
		WHERE (? = '' OR bid_manager_id = ?)
		ORDER BY waiver_bid DESC, season DESC, week DESC, transaction_id ASC
	`
)

func gameScopeSQLCondition(column string, scope GameScope) string {
	switch scope {
	case GameScopeRegular:
		return column + " = 'regular'"
	case GameScopePlayoffs:
		return column + " = 'winners_bracket'"
	default:
		return column + " IN ('regular', 'winners_bracket', 'losers_bracket', 'consolation')"
	}
}

func managerCareerStatsSQL(scope GameScope) string {
	return fmt.Sprintf(managerCareerStatsSQLFmt, gameScopeSQLCondition("tw.game_type", scope))
}

func allTimeLeaderboardSQL(scope GameScope) string {
	return fmt.Sprintf(allTimeLeaderboardSQLFmt, gameScopeSQLCondition("tw.game_type", scope))
}

func headToHeadGamesSQL(scope GameScope) string {
	return fmt.Sprintf(headToHeadGamesSQLFmt, gameScopeSQLCondition("game_type", scope))
}

func selectTransactionAssetsByIDsSQL(placeholders string) string {
	return fmt.Sprintf(selectTransactionAssetsByIDsSQLFmt, placeholders)
}
