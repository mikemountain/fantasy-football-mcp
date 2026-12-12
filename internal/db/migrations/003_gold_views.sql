-- Gold Layer: Analytical SQL views and supporting indexes for fantasy football analytics.

-- ============================================================================
-- Supporting Indexes on Silver Tables
-- ============================================================================

CREATE INDEX IF NOT EXISTS idx_leagues_supplemental_season
    ON leagues(is_supplemental, season);

CREATE INDEX IF NOT EXISTS idx_season_teams_league_standing
    ON season_teams(league_id, final_standing, regular_season_rank);

CREATE INDEX IF NOT EXISTS idx_team_weeks_league_game_type_result
    ON team_weeks(league_id, game_type, result);

CREATE INDEX IF NOT EXISTS idx_team_weeks_league_roster_result
    ON team_weeks(league_id, roster_id, result);

CREATE INDEX IF NOT EXISTS idx_matchups_league_game_type
    ON matchups(league_id, game_type);

CREATE INDEX IF NOT EXISTS idx_team_week_players_league_roster_player
    ON team_week_players(league_id, roster_id, player_id);

CREATE INDEX IF NOT EXISTS idx_league_roster_slots_league_starter
    ON league_roster_slots(league_id, is_starter, slot_type);

CREATE INDEX IF NOT EXISTS idx_transactions_league_status_type
    ON transactions(league_id, status, type);

CREATE INDEX IF NOT EXISTS idx_transaction_assets_tx_type_dir
    ON transaction_assets(transaction_id, asset_type, direction);

-- ============================================================================
-- 1. v_season_standings
-- ============================================================================

CREATE VIEW IF NOT EXISTS v_season_standings AS
SELECT
    l.league_id,
    l.season,
    l.is_supplemental,
    l.name AS league_name,
    l.status AS league_status,
    st.division_id,
    ld.name AS division_name,
    st.roster_id,
    st.manager_id,
    m.canonical_name,
    st.team_name,
    st.wins,
    st.losses,
    st.ties,
    st.fpts,
    st.fpts_against,
    st.ppts,
    st.waiver_budget_used,
    st.regular_season_rank,
    st.final_standing,
    st.made_playoffs,
    st.is_champion,
    st.record_string,
    st.streak
FROM season_teams st
JOIN leagues l
    ON l.league_id = st.league_id
LEFT JOIN managers m
    ON m.manager_id = st.manager_id
LEFT JOIN league_divisions ld
    ON ld.league_id = st.league_id
   AND ld.division_id = st.division_id;

-- ============================================================================
-- 2. v_manager_season_summary
-- ============================================================================

CREATE VIEW IF NOT EXISTS v_manager_season_summary AS
WITH weekly_agg AS (
    SELECT
        tw.league_id,
        tw.roster_id,
        SUM(CASE WHEN tw.game_type = 'regular' AND tw.result = 'W' THEN 1 ELSE 0 END) AS regular_wins,
        SUM(CASE WHEN tw.game_type = 'regular' AND tw.result = 'L' THEN 1 ELSE 0 END) AS regular_losses,
        SUM(CASE WHEN tw.game_type = 'regular' AND tw.result = 'T' THEN 1 ELSE 0 END) AS regular_ties,
        SUM(CASE WHEN tw.game_type = 'winners_bracket' AND tw.result = 'W' THEN 1 ELSE 0 END) AS playoff_wins,
        SUM(CASE WHEN tw.game_type = 'winners_bracket' AND tw.result = 'L' THEN 1 ELSE 0 END) AS playoff_losses,
        SUM(CASE WHEN tw.game_type = 'winners_bracket' AND tw.result = 'T' THEN 1 ELSE 0 END) AS playoff_ties,
        SUM(CASE WHEN tw.game_type IN ('losers_bracket', 'consolation') AND tw.result = 'W' THEN 1 ELSE 0 END) AS consolation_wins,
        SUM(CASE WHEN tw.game_type IN ('losers_bracket', 'consolation') AND tw.result = 'L' THEN 1 ELSE 0 END) AS consolation_losses,
        SUM(CASE WHEN tw.game_type IN ('losers_bracket', 'consolation') AND tw.result = 'T' THEN 1 ELSE 0 END) AS consolation_ties,
        SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN 1 ELSE 0 END) AS games_played,
        ROUND(COALESCE(SUM(CASE WHEN tw.game_type = 'regular' AND tw.result IN ('W', 'L', 'T') THEN tw.effective_points END), 0), 2) AS regular_pf,
        ROUND(COALESCE(SUM(CASE WHEN tw.game_type = 'regular' AND tw.result IN ('W', 'L', 'T') THEN tw.opponent_points END), 0), 2) AS regular_pa,
        ROUND(COALESCE(SUM(CASE WHEN tw.game_type = 'winners_bracket' AND tw.result IN ('W', 'L', 'T') THEN tw.effective_points END), 0), 2) AS playoff_pf,
        ROUND(COALESCE(SUM(CASE WHEN tw.game_type = 'winners_bracket' AND tw.result IN ('W', 'L', 'T') THEN tw.opponent_points END), 0), 2) AS playoff_pa,
        ROUND(COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.effective_points END), 0), 2) AS total_pf,
        ROUND(COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.opponent_points END), 0), 2) AS total_pa,
        ROUND(COALESCE(AVG(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.bench_points END), 0), 2) AS avg_bench_points,
        ROUND(COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.bench_points END), 0), 2) AS total_bench_points,
        ROUND(COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.effective_points END), 0), 2) AS total_effective_points,
        ROUND(COALESCE(SUM(CASE WHEN tw.result IN ('W', 'L', 'T') THEN tw.optimal_points END), 0), 2) AS total_optimal_points
    FROM team_weeks tw
    GROUP BY tw.league_id, tw.roster_id
),
all_play AS (
    SELECT
        tw1.league_id,
        tw1.roster_id,
        SUM(CASE WHEN tw1.effective_points > tw2.effective_points THEN 1 ELSE 0 END) AS all_play_wins,
        SUM(CASE WHEN tw1.effective_points < tw2.effective_points THEN 1 ELSE 0 END) AS all_play_losses,
        SUM(CASE WHEN tw1.effective_points = tw2.effective_points THEN 1 ELSE 0 END) AS all_play_ties
    FROM team_weeks tw1
    JOIN team_weeks tw2
        ON tw2.league_id = tw1.league_id
       AND tw2.week = tw1.week
       AND tw2.roster_id != tw1.roster_id
    WHERE tw1.game_type = 'regular'
      AND tw1.result IN ('W', 'L', 'T')
      AND tw2.game_type = 'regular'
      AND tw2.result IN ('W', 'L', 'T')
    GROUP BY tw1.league_id, tw1.roster_id
)
SELECT
    l.league_id,
    l.season,
    l.is_supplemental,
    l.name AS league_name,
    l.status AS league_status,
    st.roster_id,
    st.manager_id,
    m.canonical_name,
    st.team_name,
    COALESCE(wa.regular_wins, 0) AS regular_wins,
    COALESCE(wa.regular_losses, 0) AS regular_losses,
    COALESCE(wa.regular_ties, 0) AS regular_ties,
    COALESCE(wa.playoff_wins, 0) AS playoff_wins,
    COALESCE(wa.playoff_losses, 0) AS playoff_losses,
    COALESCE(wa.playoff_ties, 0) AS playoff_ties,
    COALESCE(wa.consolation_wins, 0) AS consolation_wins,
    COALESCE(wa.consolation_losses, 0) AS consolation_losses,
    COALESCE(wa.consolation_ties, 0) AS consolation_ties,
    COALESCE(ap.all_play_wins, 0) AS all_play_wins,
    COALESCE(ap.all_play_losses, 0) AS all_play_losses,
    COALESCE(ap.all_play_ties, 0) AS all_play_ties,
    COALESCE(wa.games_played, 0) AS games_played,
    COALESCE(wa.regular_pf, 0) AS regular_pf,
    COALESCE(wa.regular_pa, 0) AS regular_pa,
    COALESCE(wa.playoff_pf, 0) AS playoff_pf,
    COALESCE(wa.playoff_pa, 0) AS playoff_pa,
    COALESCE(wa.total_pf, 0) AS total_pf,
    COALESCE(wa.total_pa, 0) AS total_pa,
    COALESCE(wa.avg_bench_points, 0) AS avg_bench_points,
    COALESCE(wa.total_bench_points, 0) AS total_bench_points,
    COALESCE(wa.total_effective_points, 0) AS total_effective_points,
    COALESCE(wa.total_optimal_points, 0) AS total_optimal_points,
    CASE
        WHEN COALESCE(wa.total_optimal_points, 0) > 0
            THEN ROUND(wa.total_effective_points / wa.total_optimal_points, 4)
        ELSE NULL
    END AS lineup_efficiency,
    st.regular_season_rank,
    st.final_standing,
    st.made_playoffs,
    st.is_champion
FROM season_teams st
JOIN leagues l
    ON l.league_id = st.league_id
LEFT JOIN managers m
    ON m.manager_id = st.manager_id
LEFT JOIN weekly_agg wa
    ON wa.league_id = st.league_id
   AND wa.roster_id = st.roster_id
LEFT JOIN all_play ap
    ON ap.league_id = st.league_id
   AND ap.roster_id = st.roster_id;

-- ============================================================================
-- 3. v_head_to_head_games
-- ============================================================================

CREATE VIEW IF NOT EXISTS v_head_to_head_games AS
SELECT
    m.league_id,
    l.season,
    l.is_supplemental,
    m.week,
    m.matchup_id,
    m.game_type,
    m.bracket_type,
    m.bracket_round,
    m.placement_rank,
    CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN m.team1_manager_id ELSE m.team2_manager_id END AS manager_a_id,
    CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN ma1.canonical_name ELSE ma2.canonical_name END AS manager_a_name,
    CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN m.team1_roster_id ELSE m.team2_roster_id END AS roster_a_id,
    CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN st1.team_name ELSE st2.team_name END AS team_a_name,
    CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN m.team1_points ELSE m.team2_points END AS manager_a_points,
    CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN m.team2_manager_id ELSE m.team1_manager_id END AS manager_b_id,
    CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN ma2.canonical_name ELSE ma1.canonical_name END AS manager_b_name,
    CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN m.team2_roster_id ELSE m.team1_roster_id END AS roster_b_id,
    CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN st2.team_name ELSE st1.team_name END AS team_b_name,
    CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN m.team2_points ELSE m.team1_points END AS manager_b_points,
    m.margin,
    ROUND(
        (CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN m.team1_points ELSE m.team2_points END) -
        (CASE WHEN m.team1_manager_id <= m.team2_manager_id THEN m.team2_points ELSE m.team1_points END),
        2
    ) AS margin_a_minus_b,
    m.is_tie,
    CASE WHEN m.winner_roster_id IS NOT NULL OR m.is_tie = 1 THEN 1 ELSE 0 END AS is_completed,
    CASE
        WHEN m.winner_roster_id = m.team1_roster_id THEN m.team1_manager_id
        WHEN m.winner_roster_id = m.team2_roster_id THEN m.team2_manager_id
        ELSE NULL
    END AS winner_manager_id,
    CASE
        WHEN m.winner_roster_id = m.team1_roster_id THEN ma1.canonical_name
        WHEN m.winner_roster_id = m.team2_roster_id THEN ma2.canonical_name
        ELSE NULL
    END AS winner_name,
    m.winner_roster_id,
    CASE
        WHEN m.loser_roster_id = m.team1_roster_id THEN m.team1_manager_id
        WHEN m.loser_roster_id = m.team2_roster_id THEN m.team2_manager_id
        ELSE NULL
    END AS loser_manager_id,
    m.loser_roster_id
FROM matchups m
JOIN leagues l
    ON l.league_id = m.league_id
LEFT JOIN managers ma1
    ON ma1.manager_id = m.team1_manager_id
LEFT JOIN managers ma2
    ON ma2.manager_id = m.team2_manager_id
LEFT JOIN season_teams st1
    ON st1.league_id = m.league_id
   AND st1.roster_id = m.team1_roster_id
LEFT JOIN season_teams st2
    ON st2.league_id = m.league_id
   AND st2.roster_id = m.team2_roster_id
WHERE m.team2_roster_id IS NOT NULL
  AND m.team1_manager_id IS NOT NULL
  AND m.team2_manager_id IS NOT NULL;

-- ============================================================================
-- 4. v_keeper_history
-- ============================================================================

CREATE VIEW IF NOT EXISTS v_keeper_history AS
WITH keeper_points AS (
    SELECT
        twp.league_id,
        twp.roster_id,
        twp.player_id,
        ROUND(COALESCE(SUM(twp.points), 0), 2) AS total_points,
        ROUND(COALESCE(SUM(CASE WHEN twp.is_starter = 1 THEN twp.points ELSE 0 END), 0), 2) AS starter_points,
        COUNT(*) AS weeks_rostered,
        COALESCE(SUM(twp.is_starter), 0) AS weeks_started
    FROM team_week_players twp
    JOIN team_weeks tw
        ON tw.league_id = twp.league_id
       AND tw.week = twp.week
       AND tw.roster_id = twp.roster_id
    WHERE tw.result != 'PENDING'
    GROUP BY twp.league_id, twp.roster_id, twp.player_id
)
SELECT
    dp.league_id,
    l.season,
    l.is_supplemental,
    l.name AS league_name,
    dp.draft_id,
    dp.roster_id,
    dp.manager_id,
    m.canonical_name AS manager_name,
    st.team_name,
    dp.round,
    dp.pick_no,
    dp.pick_in_round,
    dp.draft_slot,
    dp.player_id,
    COALESCE(p.full_name, dp.player_name_snapshot) AS player_name,
    COALESCE(dp.position_snapshot, p.position) AS position,
    COALESCE(dp.nfl_team_snapshot, p.nfl_team) AS nfl_team,
    COALESCE(kp.total_points, 0) AS total_points,
    COALESCE(kp.starter_points, 0) AS starter_points,
    COALESCE(kp.weeks_rostered, 0) AS weeks_rostered,
    COALESCE(kp.weeks_started, 0) AS weeks_started
FROM draft_picks dp
JOIN leagues l
    ON l.league_id = dp.league_id
LEFT JOIN managers m
    ON m.manager_id = dp.manager_id
LEFT JOIN season_teams st
    ON st.league_id = dp.league_id
   AND st.roster_id = dp.roster_id
LEFT JOIN players p
    ON p.player_id = dp.player_id
LEFT JOIN keeper_points kp
    ON kp.league_id = dp.league_id
   AND kp.roster_id = dp.roster_id
   AND kp.player_id = dp.player_id
WHERE dp.is_keeper = 1;

-- ============================================================================
-- 5. v_rule_changes
-- ============================================================================

CREATE VIEW IF NOT EXISTS v_rule_changes AS
SELECT
    l.league_id,
    l.season,
    l.is_supplemental,
    l.name AS league_name,
    'scoring' AS rule_category,
    lsr.stat_key AS rule_key,
    CAST(NULL AS INTEGER) AS is_starter,
    lsr.points_norm AS rule_value,
    lsr.points_raw AS rule_value_raw
FROM league_scoring_rules lsr
JOIN leagues l
    ON l.league_id = lsr.league_id
UNION ALL
SELECT
    l.league_id,
    l.season,
    l.is_supplemental,
    l.name AS league_name,
    'roster_slot' AS rule_category,
    lrs.slot_type AS rule_key,
    lrs.is_starter AS is_starter,
    CAST(COUNT(*) AS REAL) AS rule_value,
    CAST(COUNT(*) AS REAL) AS rule_value_raw
FROM league_roster_slots lrs
JOIN leagues l
    ON l.league_id = lrs.league_id
GROUP BY l.league_id, l.season, l.is_supplemental, l.name, lrs.slot_type, lrs.is_starter;

-- ============================================================================
-- 6. v_transactions_detailed
-- ============================================================================

CREATE VIEW IF NOT EXISTS v_transactions_detailed AS
SELECT
    t.transaction_id,
    t.league_id,
    l.season,
    l.is_supplemental,
    l.name AS league_name,
    t.week,
    t.leg,
    t.type,
    t.status,
    t.waiver_bid,
    t.waiver_seq,
    t.created_at,
    t.status_updated_at,
    t.notes,
    t.creator_user_id,
    t.creator_manager_id,
    cm.canonical_name AS creator_manager_name,
    ta.id AS asset_id,
    ta.asset_type,
    ta.direction,
    ta.roster_id,
    st.manager_id,
    m.canonical_name AS manager_name,
    st.team_name,
    ta.counterparty_roster_id,
    st_cp.manager_id AS counterparty_manager_id,
    m_cp.canonical_name AS counterparty_manager_name,
    ta.player_id,
    p.full_name AS player_name,
    p.position AS player_position,
    p.nfl_team AS player_nfl_team,
    ta.pick_season,
    ta.pick_round,
    ta.pick_original_roster_id,
    st_orig.manager_id AS pick_original_manager_id,
    m_orig.canonical_name AS pick_original_manager_name,
    ta.faab_amount
FROM transactions t
JOIN leagues l
    ON l.league_id = t.league_id
LEFT JOIN managers cm
    ON cm.manager_id = t.creator_manager_id
LEFT JOIN transaction_assets ta
    ON ta.transaction_id = t.transaction_id
LEFT JOIN season_teams st
    ON st.league_id = t.league_id
   AND st.roster_id = ta.roster_id
LEFT JOIN managers m
    ON m.manager_id = st.manager_id
LEFT JOIN season_teams st_cp
    ON st_cp.league_id = t.league_id
   AND st_cp.roster_id = ta.counterparty_roster_id
LEFT JOIN managers m_cp
    ON m_cp.manager_id = st_cp.manager_id
LEFT JOIN players p
    ON p.player_id = ta.player_id
LEFT JOIN season_teams st_orig
    ON st_orig.league_id = t.league_id
   AND st_orig.roster_id = ta.pick_original_roster_id
LEFT JOIN managers m_orig
    ON m_orig.manager_id = st_orig.manager_id;
