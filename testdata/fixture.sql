-- testdata/fixture.sql
--
-- A tiny, hand-checkable league for tests. Load AFTER migrations 002 (silver)
-- and 003 (gold views), with PRAGMA foreign_keys = ON.
--
-- 4 managers, 2 seasons, 4-team league, round-robin over 3 regular weeks.
--   2025: complete. Week 4 = playoffs (winners final + losers game).
--   2026: in season. Week 4 is PENDING (0-0, no winner) and must be excluded.
--   Scoring switch: rec is 0.5 PPR in 2025 and 1.0 PPR in 2026.
--
-- Every expected value used in a test is worked out in the "EXPECTED" block at
-- the bottom. If you change a score, update that block in the same commit.

-- ============================================================================
-- Managers and Sleeper aliases
-- ============================================================================
-- Michael has two Sleeper accounts (merged identity): 2025 used u_mike_old.
-- "Da" is deliberately ambiguous: it matches Dave and Daniel ("Dan the Man").

INSERT INTO managers (manager_id, canonical_name) VALUES
    ('mgr_michael', 'Michael'),
    ('mgr_dave',    'Dave'),
    ('mgr_daniel',  'Daniel'),
    ('mgr_chris',   'Chris');

INSERT INTO manager_sleeper_aliases (sleeper_user_id, manager_id, display_name, username) VALUES
    ('u_mike',     'mgr_michael', 'MikeT',       'miket'),
    ('u_mike_old', 'mgr_michael', 'mikey2019',   'mikey2019'),
    ('u_dave',     'mgr_dave',    'DaveTheWave', 'davethewave'),
    ('u_dan',      'mgr_daniel',  'Dan the Man', 'danman'),
    ('u_chris',    'mgr_chris',   'ChrisP',      'chrisp');

-- ============================================================================
-- Players
-- ============================================================================

INSERT INTO players (player_id, full_name, first_name, last_name, position, nfl_team, status, active) VALUES
    ('p_keeper', 'Sam Keeper',  'Sam',  'Keeper', 'RB', 'TOR', 'Active', 1),
    ('p_kept',   'Kyle Kept',   'Kyle', 'Kept',   'WR', 'MTL', 'Active', 1),
    ('p_wade',   'Wade Waiver', 'Wade', 'Waiver', 'WR', 'OTT', 'Active', 1),
    ('p_fred',   'Fred Faab',   'Fred', 'Faab',   'TE', 'CGY', 'Active', 1),
    ('p_free',   'Frank Free',  'Frank','Free',   'RB', 'EDM', 'Active', 1),
    -- Drafted players (see "Draft analysis" below)
    ('p_ryan',    'Ryan Runner',   'Ryan',    'Runner',   'RB', 'TOR', 'Active', 1),
    ('p_quinn',   'Quinn Passer',  'Quinn',   'Passer',   'QB', 'MTL', 'Active', 1),
    ('p_wally',   'Wally Wideout', 'Wally',   'Wideout',  'WR', 'OTT', 'Active', 1),
    ('p_rex',     'Rex Rusher',    'Rex',     'Rusher',   'RB', 'CGY', 'Active', 1),
    ('p_willy',   'Willy Wing',    'Willy',   'Wing',     'WR', 'EDM', 'Active', 1),
    ('p_quentin', 'Quentin Arm',   'Quentin', 'Arm',      'QB', 'WPG', 'Active', 1),
    ('p_ricky',   'Ricky Reserve', 'Ricky',   'Reserve',  'RB', 'BC',  'Active', 1),
    ('p_walt',    'Walt Slot',     'Walt',    'Slot',     'WR', 'SSK', 'Active', 1),
    ('p_larry',   'Larry Late',    'Larry',   'Late',     'RB', 'HAM', 'Active', 1),
    ('p_wes',     'Wes Late',      'Wes',     'Late',     'WR', 'TOR', 'Active', 1),
    ('p_quincy',  'Quincy Backup', 'Quincy',  'Backup',   'QB', 'MTL', 'Active', 1);

-- ============================================================================
-- Leagues, roster slots, scoring rules
-- ============================================================================

INSERT INTO leagues (league_id, season, name, status, previous_league_id, is_supplemental,
                     total_rosters, start_week, playoff_week_start, playoff_teams,
                     max_keepers, waiver_type, waiver_budget) VALUES
    ('L2025', 2025, 'Fixture League', 'complete',  NULL,    0, 4, 1, 4, 2, 1, 2, 100),
    ('L2026', 2026, 'Fixture League', 'in_season', 'L2025', 0, 4, 1, 4, 2, 1, 2, 100);

INSERT INTO league_roster_slots (league_id, slot_index, slot_type, is_starter) VALUES
    ('L2025', 0, 'QB', 1), ('L2025', 1, 'RB', 1), ('L2025', 2, 'FLEX', 1), ('L2025', 3, 'BN', 0),
    ('L2026', 0, 'QB', 1), ('L2026', 1, 'RB', 1), ('L2026', 2, 'FLEX', 1), ('L2026', 3, 'BN', 0);

-- The scoring switch: rec 0.5 -> 1.0. pass_td unchanged.
INSERT INTO league_scoring_rules (league_id, stat_key, points_norm, points_raw) VALUES
    ('L2025', 'rec',     0.5, 0.5),
    ('L2025', 'pass_td', 4.0, 4.0),
    ('L2026', 'rec',     1.0, 1.0),
    ('L2026', 'pass_td', 4.0, 4.0);

-- ============================================================================
-- Season teams (roster_id: 1 Michael, 2 Dave, 3 Daniel, 4 Chris)
-- ============================================================================
-- fpts / fpts_against are regular season only (Sleeper convention).
-- ppts = fpts + 3 weeks x points-left-on-table (Michael 0, Dave 5, Daniel 10, Chris 20).

INSERT INTO season_teams (league_id, roster_id, owner_user_id, manager_id, team_name,
                          wins, losses, ties, fpts, fpts_against, ppts, waiver_budget_used,
                          regular_season_rank, final_standing, made_playoffs, is_champion, record_string) VALUES
    ('L2025', 1, 'u_mike_old', 'mgr_michael', 'Mike''s 2025 Squad', 1, 1, 1, 310.0, 280.0, 310.0,  0, 3, 3, 0, 0, 'LWT'),
    ('L2025', 2, 'u_dave',     'mgr_dave',    'Wave Riders',        2, 1, 0, 316.0, 307.0, 331.0, 30, 1, 1, 1, 1, 'WWL'),
    ('L2025', 3, 'u_dan',      'mgr_daniel',  'Dan''s Dynasty',     2, 1, 0, 283.0, 317.0, 313.0,  0, 2, 2, 1, 0, 'WLW'),
    ('L2025', 4, 'u_chris',    'mgr_chris',   'Chris Cross',        0, 2, 1, 281.0, 286.0, 341.0,  0, 4, 4, 0, 0, 'LLT'),
    ('L2026', 1, 'u_mike',     'mgr_michael', 'Mike''s 2026 Squad', 2, 1, 0, 366.0, 299.0, 366.0,  0, 1, NULL, NULL, 0, 'WLW'),
    ('L2026', 2, 'u_dave',     'mgr_dave',    'Wave Riders',        2, 1, 0, 317.0, 344.5, 332.0,  0, 2, NULL, NULL, 0, 'LWW'),
    ('L2026', 3, 'u_dan',      'mgr_daniel',  'Dan''s Dynasty',     1, 2, 0, 283.0, 302.0, 313.0,  0, 4, NULL, NULL, 0, 'LWL'),
    ('L2026', 4, 'u_chris',    'mgr_chris',   'Chris Cross',        1, 2, 0, 328.5, 349.0, 388.5,  5, 3, NULL, NULL, 0, 'WLL');

-- ============================================================================
-- Playoff bracket (2025 only)
-- ============================================================================

INSERT INTO bracket_matches (league_id, bracket_type, match_num, round, week,
                             t1_roster_id, t2_roster_id, winner_roster_id, loser_roster_id, placement_rank) VALUES
    ('L2025', 'winners', 1, 1, 4, 2, 3, 2, 3, 1),
    ('L2025', 'losers',  1, 1, 4, 1, 4, 1, 4, NULL);

-- ============================================================================
-- Matchups (margin is absolute, matching the real pipeline)
-- ============================================================================
-- Schedule each season: W1 1v2, 3v4 | W2 1v3, 2v4 | W3 1v4, 2v3

INSERT INTO matchups (league_id, week, matchup_id, game_type, bracket_type, bracket_round, bracket_match_num,
                      team1_roster_id, team1_manager_id, team1_points,
                      team2_roster_id, team2_manager_id, team2_points,
                      winner_roster_id, loser_roster_id, is_tie, margin) VALUES
    -- 2025 regular
    ('L2025', 1, 1, 'regular', NULL, NULL, NULL, 1, 'mgr_michael', 100.0, 2, 'mgr_dave',   110.0, 2, 1, 0, 10.0),
    ('L2025', 1, 2, 'regular', NULL, NULL, NULL, 3, 'mgr_daniel',   95.0, 4, 'mgr_chris',   92.0, 3, 4, 0,  3.0),
    ('L2025', 2, 1, 'regular', NULL, NULL, NULL, 1, 'mgr_michael', 120.0, 3, 'mgr_daniel',  80.0, 1, 3, 0, 40.0),
    ('L2025', 2, 2, 'regular', NULL, NULL, NULL, 2, 'mgr_dave',    101.0, 4, 'mgr_chris',   99.0, 2, 4, 0,  2.0),
    ('L2025', 3, 1, 'regular', NULL, NULL, NULL, 1, 'mgr_michael',  90.0, 4, 'mgr_chris',   90.0, NULL, NULL, 1, 0.0),
    ('L2025', 3, 2, 'regular', NULL, NULL, NULL, 2, 'mgr_dave',    105.0, 3, 'mgr_daniel', 108.0, 3, 2, 0,  3.0),
    -- 2025 playoffs (week 4)
    ('L2025', 4, 1, 'winners_bracket', 'winners', 1, 1, 2, 'mgr_dave',    130.0, 3, 'mgr_daniel', 125.0, 2, 3, 0,  5.0),
    ('L2025', 4, 2, 'losers_bracket',  'losers',  1, 1, 1, 'mgr_michael', 115.0, 4, 'mgr_chris',   85.0, 1, 4, 0, 30.0),
    -- 2026 regular
    ('L2026', 1, 1, 'regular', NULL, NULL, NULL, 1, 'mgr_michael', 130.0, 2, 'mgr_dave',   100.0, 1, 2, 0, 30.0),
    ('L2026', 1, 2, 'regular', NULL, NULL, NULL, 3, 'mgr_daniel',   88.0, 4, 'mgr_chris',  110.0, 4, 3, 0, 22.0),
    ('L2026', 2, 1, 'regular', NULL, NULL, NULL, 1, 'mgr_michael',  95.0, 3, 'mgr_daniel',  99.0, 3, 1, 0,  4.0),
    ('L2026', 2, 2, 'regular', NULL, NULL, NULL, 2, 'mgr_dave',    120.0, 4, 'mgr_chris',  118.5, 2, 4, 0,  1.5),
    ('L2026', 3, 1, 'regular', NULL, NULL, NULL, 1, 'mgr_michael', 141.0, 4, 'mgr_chris',  100.0, 1, 4, 0, 41.0),
    ('L2026', 3, 2, 'regular', NULL, NULL, NULL, 2, 'mgr_dave',     97.0, 3, 'mgr_daniel',  96.0, 2, 3, 0,  1.0),
    -- 2026 week 4: not played yet
    ('L2026', 4, 1, 'regular', NULL, NULL, NULL, 1, 'mgr_michael',   0.0, 2, 'mgr_dave',     0.0, NULL, NULL, 0, NULL),
    ('L2026', 4, 2, 'regular', NULL, NULL, NULL, 3, 'mgr_daniel',    0.0, 4, 'mgr_chris',    0.0, NULL, NULL, 0, NULL);

-- ============================================================================
-- Team weeks (one row per team per week)
-- ============================================================================
-- optimal_points - points = points left on the table:
--   Michael 0, Dave 5, Daniel 10, Chris 20 every completed week.
-- bench_points is a flat 40 for everyone, so tests can prove "bench points"
-- and "points left on the table" are different metrics.

INSERT INTO team_weeks (league_id, week, roster_id, manager_id, matchup_id, game_type,
                        opponent_roster_id, opponent_manager_id, points, effective_points,
                        opponent_points, result, bench_points, optimal_points) VALUES
    -- 2025 W1
    ('L2025', 1, 1, 'mgr_michael', 1, 'regular', 2, 'mgr_dave',    100.0, 100.0, 110.0, 'L', 40, 100.0),
    ('L2025', 1, 2, 'mgr_dave',    1, 'regular', 1, 'mgr_michael', 110.0, 110.0, 100.0, 'W', 40, 115.0),
    ('L2025', 1, 3, 'mgr_daniel',  2, 'regular', 4, 'mgr_chris',    95.0,  95.0,  92.0, 'W', 40, 105.0),
    ('L2025', 1, 4, 'mgr_chris',   2, 'regular', 3, 'mgr_daniel',   92.0,  92.0,  95.0, 'L', 40, 112.0),
    -- 2025 W2
    ('L2025', 2, 1, 'mgr_michael', 1, 'regular', 3, 'mgr_daniel',  120.0, 120.0,  80.0, 'W', 40, 120.0),
    ('L2025', 2, 3, 'mgr_daniel',  1, 'regular', 1, 'mgr_michael',  80.0,  80.0, 120.0, 'L', 40,  90.0),
    ('L2025', 2, 2, 'mgr_dave',    2, 'regular', 4, 'mgr_chris',   101.0, 101.0,  99.0, 'W', 40, 106.0),
    ('L2025', 2, 4, 'mgr_chris',   2, 'regular', 2, 'mgr_dave',     99.0,  99.0, 101.0, 'L', 40, 119.0),
    -- 2025 W3
    ('L2025', 3, 1, 'mgr_michael', 1, 'regular', 4, 'mgr_chris',    90.0,  90.0,  90.0, 'T', 40,  90.0),
    ('L2025', 3, 4, 'mgr_chris',   1, 'regular', 1, 'mgr_michael',  90.0,  90.0,  90.0, 'T', 40, 110.0),
    ('L2025', 3, 2, 'mgr_dave',    2, 'regular', 3, 'mgr_daniel',  105.0, 105.0, 108.0, 'L', 40, 110.0),
    ('L2025', 3, 3, 'mgr_daniel',  2, 'regular', 2, 'mgr_dave',    108.0, 108.0, 105.0, 'W', 40, 118.0),
    -- 2025 W4 playoffs
    ('L2025', 4, 2, 'mgr_dave',    1, 'winners_bracket', 3, 'mgr_daniel',  130.0, 130.0, 125.0, 'W', 40, 135.0),
    ('L2025', 4, 3, 'mgr_daniel',  1, 'winners_bracket', 2, 'mgr_dave',    125.0, 125.0, 130.0, 'L', 40, 135.0),
    ('L2025', 4, 1, 'mgr_michael', 2, 'losers_bracket',  4, 'mgr_chris',   115.0, 115.0,  85.0, 'W', 40, 115.0),
    ('L2025', 4, 4, 'mgr_chris',   2, 'losers_bracket',  1, 'mgr_michael',  85.0,  85.0, 115.0, 'L', 40, 105.0),
    -- 2026 W1
    ('L2026', 1, 1, 'mgr_michael', 1, 'regular', 2, 'mgr_dave',    130.0, 130.0, 100.0, 'W', 40, 130.0),
    ('L2026', 1, 2, 'mgr_dave',    1, 'regular', 1, 'mgr_michael', 100.0, 100.0, 130.0, 'L', 40, 105.0),
    ('L2026', 1, 3, 'mgr_daniel',  2, 'regular', 4, 'mgr_chris',    88.0,  88.0, 110.0, 'L', 40,  98.0),
    ('L2026', 1, 4, 'mgr_chris',   2, 'regular', 3, 'mgr_daniel',  110.0, 110.0,  88.0, 'W', 40, 130.0),
    -- 2026 W2
    ('L2026', 2, 1, 'mgr_michael', 1, 'regular', 3, 'mgr_daniel',   95.0,  95.0,  99.0, 'L', 40,  95.0),
    ('L2026', 2, 3, 'mgr_daniel',  1, 'regular', 1, 'mgr_michael',  99.0,  99.0,  95.0, 'W', 40, 109.0),
    ('L2026', 2, 2, 'mgr_dave',    2, 'regular', 4, 'mgr_chris',   120.0, 120.0, 118.5, 'W', 40, 125.0),
    ('L2026', 2, 4, 'mgr_chris',   2, 'regular', 2, 'mgr_dave',    118.5, 118.5, 120.0, 'L', 40, 138.5),
    -- 2026 W3
    ('L2026', 3, 1, 'mgr_michael', 1, 'regular', 4, 'mgr_chris',   141.0, 141.0, 100.0, 'W', 40, 141.0),
    ('L2026', 3, 4, 'mgr_chris',   1, 'regular', 1, 'mgr_michael', 100.0, 100.0, 141.0, 'L', 40, 120.0),
    ('L2026', 3, 2, 'mgr_dave',    2, 'regular', 3, 'mgr_daniel',   97.0,  97.0,  96.0, 'W', 40, 102.0),
    ('L2026', 3, 3, 'mgr_daniel',  2, 'regular', 2, 'mgr_dave',     96.0,  96.0,  97.0, 'L', 40, 106.0),
    -- 2026 W4 PENDING: must never count toward any record or average
    ('L2026', 4, 1, 'mgr_michael', 1, 'regular', 2, 'mgr_dave',      0.0,   0.0,   0.0, 'PENDING', 0, 0),
    ('L2026', 4, 2, 'mgr_dave',    1, 'regular', 1, 'mgr_michael',   0.0,   0.0,   0.0, 'PENDING', 0, 0),
    ('L2026', 4, 3, 'mgr_daniel',  2, 'regular', 4, 'mgr_chris',     0.0,   0.0,   0.0, 'PENDING', 0, 0),
    ('L2026', 4, 4, 'mgr_chris',   2, 'regular', 3, 'mgr_daniel',    0.0,   0.0,   0.0, 'PENDING', 0, 0);

-- Sam Keeper's weekly points on Michael's roster (feeds v_keeper_history).
INSERT INTO team_week_players (league_id, week, roster_id, player_id, points, is_starter, starter_slot_index, starter_slot_type) VALUES
    ('L2025', 1, 1, 'p_keeper', 15.0, 1, 1, 'RB'),
    ('L2025', 2, 1, 'p_keeper', 20.0, 1, 1, 'RB'),
    ('L2025', 3, 1, 'p_keeper', 10.0, 1, 1, 'RB'),
    ('L2025', 4, 1, 'p_keeper', 12.0, 1, 1, 'RB'),
    ('L2026', 1, 1, 'p_keeper', 18.0, 1, 1, 'RB'),
    ('L2026', 2, 1, 'p_keeper', 22.0, 1, 1, 'RB'),
    ('L2026', 3, 1, 'p_keeper', 25.0, 1, 1, 'RB'),
    ('L2026', 4, 1, 'p_keeper',  0.0, 1, 1, 'RB'),   -- PENDING week, excluded
    -- Draft analysis: each 2025 drafted player's regular-season points sit in week 1
    -- on the drafting roster, except where noted.
    ('L2025', 1, 1, 'p_ryan',    60.0, 1, 1, 'RB'),
    ('L2025', 4, 1, 'p_ryan',    12.0, 1, 1, 'RB'),   -- W4 losers bracket: playoff, not counted
    ('L2025', 1, 2, 'p_quinn',   90.0, 1, 0, 'QB'),
    ('L2025', 1, 3, 'p_wally',   50.0, 1, 2, 'FLEX'),
    ('L2025', 1, 4, 'p_rex',     30.0, 1, 1, 'RB'),
    ('L2025', 1, 4, 'p_willy',   45.0, 1, 2, 'FLEX'),
    ('L2025', 1, 3, 'p_quentin', 70.0, 1, 0, 'QB'),
    ('L2025', 1, 2, 'p_ricky',   40.0, 1, 1, 'RB'),
    ('L2025', 1, 1, 'p_walt',    20.0, 1, 2, 'FLEX'),
    ('L2025', 1, 2, 'p_larry',   30.0, 0, NULL, NULL), -- on Dave's bench in W1 ...
    ('L2025', 2, 4, 'p_larry',   45.0, 1, 1, 'RB'),    -- ... then on Chris's roster in W2
    ('L2025', 1, 3, 'p_wes',     55.0, 0, NULL, NULL),
    ('L2025', 1, 4, 'p_quincy',  30.0, 0, NULL, NULL);

-- ============================================================================
-- Drafts and keepers
-- ============================================================================
-- Michael keeps Sam Keeper in BOTH seasons (round 3, then round 2).
-- Dave keeps Kyle Kept in 2026 only.

INSERT INTO drafts (draft_id, league_id, season, status, draft_type, rounds, teams) VALUES
    ('D2025', 'L2025', 2025, 'complete', 'snake', 3, 4),
    ('D2026', 'L2026', 2026, 'complete', 'snake', 3, 4);

INSERT INTO draft_picks (draft_id, pick_no, league_id, round, draft_slot, pick_in_round, roster_id,
                         picked_by_user_id, manager_id, player_id, is_keeper,
                         player_name_snapshot, position_snapshot, nfl_team_snapshot) VALUES
    ('D2025',  9, 'L2025', 3, 1, 1, 1, 'u_mike_old', 'mgr_michael', 'p_keeper', 1, 'Sam Keeper', 'RB', 'TOR'),
    ('D2026',  8, 'L2026', 2, 1, 4, 1, 'u_mike',     'mgr_michael', 'p_keeper', 1, 'Sam Keeper', 'RB', 'TOR'),
    ('D2026', 10, 'L2026', 3, 2, 2, 2, 'u_dave',     'mgr_dave',    'p_kept',   1, 'Kyle Kept',  'WR', 'MTL'),
    -- Draft analysis: the rest of the 2025 snake draft (R1 slots 1-4, R2 4-1, R3 1-4) ...
    ('D2025',  1, 'L2025', 1, 1, 1, 1, 'u_mike_old', 'mgr_michael', 'p_ryan',    0, 'Ryan Runner',   'RB', 'TOR'),
    ('D2025',  2, 'L2025', 1, 2, 2, 2, 'u_dave',     'mgr_dave',    'p_quinn',   0, 'Quinn Passer',  'QB', 'MTL'),
    ('D2025',  3, 'L2025', 1, 3, 3, 3, 'u_dan',      'mgr_daniel',  'p_wally',   0, 'Wally Wideout', 'WR', 'OTT'),
    ('D2025',  4, 'L2025', 1, 4, 4, 4, 'u_chris',    'mgr_chris',   'p_rex',     0, 'Rex Rusher',    'RB', 'CGY'),
    ('D2025',  5, 'L2025', 2, 4, 1, 4, 'u_chris',    'mgr_chris',   'p_willy',   0, 'Willy Wing',    'WR', 'EDM'),
    ('D2025',  6, 'L2025', 2, 3, 2, 3, 'u_dan',      'mgr_daniel',  'p_quentin', 0, 'Quentin Arm',   'QB', 'WPG'),
    ('D2025',  7, 'L2025', 2, 2, 3, 2, 'u_dave',     'mgr_dave',    'p_ricky',   0, 'Ricky Reserve', 'RB', 'BC'),
    ('D2025',  8, 'L2025', 2, 1, 4, 1, 'u_mike_old', 'mgr_michael', 'p_walt',    0, 'Walt Slot',     'WR', 'SSK'),
    ('D2025', 10, 'L2025', 3, 2, 2, 2, 'u_dave',     'mgr_dave',    'p_larry',   0, 'Larry Late',    'RB', 'HAM'),
    ('D2025', 11, 'L2025', 3, 3, 3, 3, 'u_dan',      'mgr_daniel',  'p_wes',     0, 'Wes Late',      'WR', 'TOR'),
    ('D2025', 12, 'L2025', 3, 4, 4, 4, 'u_chris',    'mgr_chris',   'p_quincy',  0, 'Quincy Backup', 'QB', 'MTL'),
    -- ... and two 2026 picks of players drafted in 2025 (no 2026 points).
    ('D2026',  2, 'L2026', 1, 2, 2, 2, 'u_dave',     'mgr_dave',    'p_quinn',   0, 'Quinn Passer',  'QB', 'MTL'),
    ('D2026',  4, 'L2026', 1, 4, 4, 4, 'u_chris',    'mgr_chris',   'p_ryan',    0, 'Ryan Runner',   'RB', 'TOR');

-- ============================================================================
-- Transactions (waivers and free agents)
-- ============================================================================
-- 2025 W2: three bids on Wade Waiver. Dave wins at 30; runner-up Chris bid 22.
--          Overbid for Dave = 30 - 22 = 8.
-- 2026 W3: Chris claims Fred Faab for 5, uncontested -> overbid is undefined (no runner-up).
-- 2026 W1: Daniel adds Frank Free as a free agent (no bid).

INSERT INTO transactions (transaction_id, league_id, week, leg, type, status,
                          creator_user_id, creator_manager_id, waiver_bid, created_at) VALUES
    ('tx_wade_dave',  'L2025', 2, 2, 'waiver',     'complete', 'u_dave',     'mgr_dave',    30, 1757000000000),
    ('tx_wade_chris', 'L2025', 2, 2, 'waiver',     'failed',   'u_chris',    'mgr_chris',   22, 1757000000001),
    ('tx_wade_mike',  'L2025', 2, 2, 'waiver',     'failed',   'u_mike_old', 'mgr_michael', 10, 1757000000002),
    ('tx_fred_chris', 'L2026', 3, 3, 'waiver',     'complete', 'u_chris',    'mgr_chris',    5, 1789000000000),
    ('tx_frank_dan',  'L2026', 1, 1, 'free_agent', 'complete', 'u_dan',      'mgr_daniel', NULL, 1788000000000);

INSERT INTO transaction_rosters (transaction_id, roster_id, consented) VALUES
    ('tx_wade_dave', 2, 1), ('tx_wade_chris', 4, 1), ('tx_wade_mike', 1, 1),
    ('tx_fred_chris', 4, 1), ('tx_frank_dan', 3, 1);

INSERT INTO transaction_assets (transaction_id, asset_type, direction, roster_id, player_id) VALUES
    ('tx_wade_dave',  'player', 'add', 2, 'p_wade'),
    ('tx_wade_chris', 'player', 'add', 4, 'p_wade'),
    ('tx_wade_mike',  'player', 'add', 1, 'p_wade'),
    ('tx_fred_chris', 'player', 'add', 4, 'p_fred'),
    ('tx_frank_dan',  'player', 'add', 3, 'p_free');

-- ============================================================================
-- EXPECTED (regular season, completed games only, unless stated)
-- ============================================================================
-- Records          2025          2026 (wk 1-3)   Career
--   Michael        1-1-1         2-1             3-2-1  win% = (3 + 0.5) / 6 = .583
--   Dave           2-1           2-1             4-2    .667
--   Daniel         2-1           1-2             3-3    .500
--   Chris          0-2-1         1-2             1-4-1  (1 + 0.5) / 6 = .250
--
-- Points per game (career PF / 6 games)
--   Michael 676.0 / 6 = 112.67  (highest)
--   Dave    633.0 / 6 = 105.50
--   Chris   609.5 / 6 = 101.58
--   Daniel  566.0 / 6 =  94.33  (lowest)
--
-- Highest PF in a season after the scoring switch (2026+): Michael, 366.0
-- Highest PF in a season before it (2025):                 Dave,    316.0
--
-- Luck (PF rank vs regular_season_rank)
--   2025: Michael PF 2nd, finished 3rd -> unlucky. Daniel PF 3rd, finished 2nd -> lucky.
--   2026: Chris PF 2nd (328.5), finished 3rd -> unlucky.
--
-- Points left on the table (optimal - points), career, 6 games
--   Michael 0 (best lineup setter), Dave 30, Daniel 60, Chris 120 (worst)
--   Bench points: 240 for everyone (40 x 6), so it must NOT rank anyone.
--
-- Never finished in the bottom half (completed seasons only; 2026 has no final_standing):
--   Dave (1st), Daniel (2nd). Michael (3rd) and Chris (4th) did.
--
-- After a loss (next regular game in the same season)
--   Michael: lost 2025 W1 -> won W2; lost 2026 W2 -> won W3. Record after a loss: 2-0.
--
-- Week filters
--   Chris has never won a week 2 game (2025 L, 2026 L).
--   Michael in week 1: 1-1 (2025 L, 2026 W).
--
-- Close games (|margin| < 5.0; the 2025 W3 tie at margin 0 counts as close)
--   Michael 0-1-1 | Dave 3-1 | Daniel 3-1 | Chris 0-3-1
--
-- Head to head vs Michael (regular season)
--   Dave   1-1, point diff for Dave  (110-100) + (100-130) = -20
--   Daniel 1-1, point diff for Daniel (80-120) + (99-95)  = -36
--   Chris  0-1-1 (Michael is unbeaten against Chris)
--   "Who does best against Michael": Dave (tied record, better point diff).
--   Including playoffs (scope=all): Michael vs Chris becomes 2-0-1 (2025 W4 losers bracket).
--
-- Biggest single-game margin: 41.0, Michael over Chris, 2026 W3.
--   (2025 W2 Michael over Daniel is 40.0 — close second, catches off-by-one sorting.)
--
-- Keepers
--   Sam Keeper kept by Michael in 2025 (rd 3) and 2026 (rd 2).
--   v_keeper_history total_points: 2025 = 15+20+10+12 = 57.0 (playoff week counts),
--                                  2026 = 18+22+25    = 65.0 (PENDING week excluded).
--
-- Waivers
--   Wade Waiver 2025 W2: Dave won at 30, runner-up 22 -> overbid 8.
--   Michael lost a waiver once (bid 10). Chris lost once (bid 22).
--   FAAB spent: Dave 30 (2025), Chris 5 (2026), others 0.
--   Waiver bids placed (complete + failed): Chris 2, Dave 1, Michael 1, Daniel 0.
--
-- Draft analysis (main league, keepers left out unless include_keepers)
--   A pick's value = the player's regular-season points that season on ANY roster.
--   Ryan Runner 2025 = 60 (the 12 in the W4 playoff do not count).
--   Larry Late  2025 = 30 (Dave, W1) + 45 (Chris, W2) = 75.
--   Sam Keeper  2025 = 15 + 20 + 10 = 45 (keeper; W4 playoff 12 excluded).
--
--   2025 non-keeper picks by position (draft order -> finish rank):
--     RB: Ryan p1 Michael 60 (2nd) | Rex p4 Chris 30 (4th) | Ricky p7 Dave 40 (3rd) | Larry p10 Dave 75 (1st)
--     QB: Quinn p2 Dave 90 (1st)   | Quentin p6 Daniel 70 (2nd) | Quincy p12 Chris 30 (3rd)
--     WR: Wally p3 Daniel 50 (2nd) | Willy p5 Chris 45 (3rd) | Walt p8 Michael 20 (4th) | Wes p11 Daniel 55 (1st)
--
--   Most drafted (non-keeper picks, all seasons):
--     Ryan Runner: 2 managers (Michael 2025, Chris 2026), 2 times -> 1st
--     Quinn Passer: 1 manager (Dave 2025, 2026), 2 times -> 2nd
--     Everyone else: 1 manager, 1 time. Sam Keeper appears only with include_keepers
--     (1 manager, 2 times).
--
--   Late hits, 2025, after_round 2 (round 3 only), hit_rank 2:
--     Dave   1 of 1 (Larry Late, RB1)
--     Daniel 1 of 1 (Wes Late, WR1)
--     Chris  0 of 1 (Quincy Backup finished QB3)
--     Michael has no late picks (his round-3 pick is a keeper).
--   hit_rank omitted -> teams in the draft = 4, so Quincy (QB3) is a hit too: Chris 1 of 1.
--
--   Position value (S5), 2025: expected = points of the k-th best finisher, where k = draft order.
--     RB: Ryan 60-75 = -15 | Rex 30-60 = -30 | Ricky 40-40 = 0 | Larry 75-30 = +45
--         Dave (0+45)/2 = +22.5, Michael -15, Chris -30
--     QB: Quinn 90-90, Quentin 70-70, Quincy 30-30: all 0
--     WR: Wally 50-55 = -5 | Willy 45-50 = -5 | Walt 20-45 = -25 | Wes 55-20 = +35
--         Daniel (-5+35)/2 = +15, Chris -5, Michael -25
--
--   Misses (S5), 2025: regret = best later same-position pick's points - this pick's points.
--     Ryan->Larry 15, Rex->Larry 45, Ricky->Larry 35, Wally->Wes 5, Willy->Wes 10, Walt->Wes 35.
--     Michael 50/2 = 25.00 per pick | Chris 55/3 = 18.33 | Dave 35/3 = 11.67 | Daniel 5/3 = 1.67
--     Biggest single miss: Chris, Rex Rusher -> Larry Late, 45.
--
-- Name resolution
--   "Mike", "MikeT", "mikey2019" -> mgr_michael
--   "Da" -> ambiguous: Dave, Daniel
--   "Zed" -> not found
