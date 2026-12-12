-- Silver Layer: Normalized relational schema derived deterministically from raw_sleeper_payloads.

-- ============================================================================
-- 1. Identity
-- ============================================================================

CREATE TABLE IF NOT EXISTS managers (
    manager_id TEXT PRIMARY KEY,
    canonical_name TEXT NOT NULL,
    notes TEXT
);

CREATE TABLE IF NOT EXISTS manager_sleeper_aliases (
    sleeper_user_id TEXT PRIMARY KEY,
    manager_id TEXT NOT NULL REFERENCES managers(manager_id) ON DELETE CASCADE,
    display_name TEXT NOT NULL,
    username TEXT,
    avatar TEXT
);

CREATE INDEX IF NOT EXISTS idx_manager_sleeper_aliases_manager_id
    ON manager_sleeper_aliases(manager_id);

-- ============================================================================
-- 2. Players Dictionary
-- ============================================================================

CREATE TABLE IF NOT EXISTS players (
    player_id TEXT PRIMARY KEY,
    full_name TEXT NOT NULL,
    first_name TEXT,
    last_name TEXT,
    position TEXT,
    fantasy_positions_json TEXT,
    nfl_team TEXT,
    status TEXT,
    active INTEGER NOT NULL DEFAULT 0,
    is_defense INTEGER NOT NULL DEFAULT 0,
    injury_status TEXT,
    age INTEGER,
    years_exp INTEGER,
    jersey_number INTEGER,
    college TEXT,
    search_rank INTEGER,
    search_full_name TEXT
);

CREATE INDEX IF NOT EXISTS idx_players_position
    ON players(position);

CREATE INDEX IF NOT EXISTS idx_players_nfl_team
    ON players(nfl_team);

CREATE INDEX IF NOT EXISTS idx_players_full_name
    ON players(full_name);

CREATE INDEX IF NOT EXISTS idx_players_status
    ON players(status);

-- ============================================================================
-- 3. League & Rules
-- ============================================================================

CREATE TABLE IF NOT EXISTS leagues (
    league_id TEXT PRIMARY KEY,
    season INTEGER NOT NULL,
    name TEXT NOT NULL,
    status TEXT NOT NULL,
    league_type INTEGER,
    previous_league_id TEXT,
    is_supplemental INTEGER NOT NULL DEFAULT 0,
    total_rosters INTEGER NOT NULL,
    divisions_count INTEGER NOT NULL DEFAULT 0,
    start_week INTEGER NOT NULL DEFAULT 1,
    playoff_week_start INTEGER,
    final_leg INTEGER,
    playoff_teams INTEGER,
    playoff_type INTEGER,
    max_keepers INTEGER,
    waiver_type INTEGER,
    waiver_budget INTEGER,
    trade_deadline INTEGER,
    settings_json TEXT,
    metadata_json TEXT
);

CREATE INDEX IF NOT EXISTS idx_leagues_season
    ON leagues(season);

CREATE INDEX IF NOT EXISTS idx_leagues_status
    ON leagues(status);

CREATE TABLE IF NOT EXISTS league_divisions (
    league_id TEXT NOT NULL REFERENCES leagues(league_id) ON DELETE CASCADE,
    division_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (league_id, division_id)
);

CREATE TABLE IF NOT EXISTS league_roster_slots (
    league_id TEXT NOT NULL REFERENCES leagues(league_id) ON DELETE CASCADE,
    slot_index INTEGER NOT NULL,
    slot_type TEXT NOT NULL,
    is_starter INTEGER NOT NULL CHECK (is_starter IN (0, 1)),
    PRIMARY KEY (league_id, slot_index)
);

CREATE TABLE IF NOT EXISTS league_scoring_rules (
    league_id TEXT NOT NULL REFERENCES leagues(league_id) ON DELETE CASCADE,
    stat_key TEXT NOT NULL,
    points_norm REAL NOT NULL,
    points_raw REAL NOT NULL,
    PRIMARY KEY (league_id, stat_key)
);

CREATE INDEX IF NOT EXISTS idx_league_scoring_rules_stat_key
    ON league_scoring_rules(stat_key);

-- ============================================================================
-- 4. Season Teams (Franchise Seats vs Managers)
-- ============================================================================

CREATE TABLE IF NOT EXISTS season_teams (
    league_id TEXT NOT NULL REFERENCES leagues(league_id) ON DELETE CASCADE,
    roster_id INTEGER NOT NULL,
    owner_user_id TEXT REFERENCES manager_sleeper_aliases(sleeper_user_id),
    manager_id TEXT REFERENCES managers(manager_id),
    division_id INTEGER,
    team_name TEXT,
    is_commissioner INTEGER NOT NULL DEFAULT 0 CHECK (is_commissioner IN (0, 1)),
    wins INTEGER NOT NULL DEFAULT 0,
    losses INTEGER NOT NULL DEFAULT 0,
    ties INTEGER NOT NULL DEFAULT 0,
    fpts REAL NOT NULL DEFAULT 0,
    fpts_against REAL NOT NULL DEFAULT 0,
    ppts REAL NOT NULL DEFAULT 0,
    waiver_budget_used INTEGER NOT NULL DEFAULT 0,
    regular_season_rank INTEGER,
    final_standing INTEGER,
    made_playoffs INTEGER CHECK (made_playoffs IS NULL OR made_playoffs IN (0, 1)),
    is_champion INTEGER NOT NULL DEFAULT 0 CHECK (is_champion IN (0, 1)),
    record_string TEXT,
    streak TEXT,
    PRIMARY KEY (league_id, roster_id)
);

CREATE INDEX IF NOT EXISTS idx_season_teams_manager_id
    ON season_teams(manager_id);

CREATE INDEX IF NOT EXISTS idx_season_teams_owner_user_id
    ON season_teams(owner_user_id);

CREATE TABLE IF NOT EXISTS season_team_co_owners (
    league_id TEXT NOT NULL,
    roster_id INTEGER NOT NULL,
    sleeper_user_id TEXT NOT NULL REFERENCES manager_sleeper_aliases(sleeper_user_id),
    manager_id TEXT NOT NULL REFERENCES managers(manager_id),
    PRIMARY KEY (league_id, roster_id, sleeper_user_id),
    FOREIGN KEY (league_id, roster_id) REFERENCES season_teams(league_id, roster_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_season_team_co_owners_manager_id
    ON season_team_co_owners(manager_id);

-- ============================================================================
-- 5. Playoff Brackets
-- ============================================================================

CREATE TABLE IF NOT EXISTS bracket_matches (
    league_id TEXT NOT NULL REFERENCES leagues(league_id) ON DELETE CASCADE,
    bracket_type TEXT NOT NULL CHECK (bracket_type IN ('winners', 'losers')),
    match_num INTEGER NOT NULL,
    round INTEGER NOT NULL,
    week INTEGER,
    t1_roster_id INTEGER,
    t2_roster_id INTEGER,
    winner_roster_id INTEGER,
    loser_roster_id INTEGER,
    placement_rank INTEGER,
    t1_from_match INTEGER,
    t1_from_outcome TEXT CHECK (t1_from_outcome IS NULL OR t1_from_outcome IN ('w', 'l')),
    t2_from_match INTEGER,
    t2_from_outcome TEXT CHECK (t2_from_outcome IS NULL OR t2_from_outcome IN ('w', 'l')),
    t1_original_roster_id INTEGER,
    t2_original_roster_id INTEGER,
    PRIMARY KEY (league_id, bracket_type, match_num),
    FOREIGN KEY (league_id, t1_roster_id) REFERENCES season_teams(league_id, roster_id),
    FOREIGN KEY (league_id, t2_roster_id) REFERENCES season_teams(league_id, roster_id),
    FOREIGN KEY (league_id, winner_roster_id) REFERENCES season_teams(league_id, roster_id),
    FOREIGN KEY (league_id, loser_roster_id) REFERENCES season_teams(league_id, roster_id),
    FOREIGN KEY (league_id, t1_original_roster_id) REFERENCES season_teams(league_id, roster_id),
    FOREIGN KEY (league_id, t2_original_roster_id) REFERENCES season_teams(league_id, roster_id)
);

CREATE INDEX IF NOT EXISTS idx_bracket_matches_league_week
    ON bracket_matches(league_id, week);

CREATE INDEX IF NOT EXISTS idx_bracket_matches_league_type_round
    ON bracket_matches(league_id, bracket_type, round);

-- ============================================================================
-- 6. Matchups & Weekly Lineups
-- ============================================================================

CREATE TABLE IF NOT EXISTS matchups (
    league_id TEXT NOT NULL REFERENCES leagues(league_id) ON DELETE CASCADE,
    week INTEGER NOT NULL,
    matchup_id INTEGER NOT NULL,
    game_type TEXT NOT NULL CHECK (game_type IN ('regular', 'winners_bracket', 'losers_bracket', 'consolation')),
    bracket_type TEXT CHECK (bracket_type IS NULL OR bracket_type IN ('winners', 'losers')),
    bracket_round INTEGER,
    bracket_match_num INTEGER,
    placement_rank INTEGER,
    team1_roster_id INTEGER NOT NULL,
    team1_manager_id TEXT REFERENCES managers(manager_id),
    team1_points REAL NOT NULL,
    team2_roster_id INTEGER,
    team2_manager_id TEXT REFERENCES managers(manager_id),
    team2_points REAL,
    winner_roster_id INTEGER,
    loser_roster_id INTEGER,
    is_tie INTEGER NOT NULL DEFAULT 0 CHECK (is_tie IN (0, 1)),
    margin REAL,
    PRIMARY KEY (league_id, week, matchup_id),
    FOREIGN KEY (league_id, team1_roster_id) REFERENCES season_teams(league_id, roster_id) ON DELETE CASCADE,
    FOREIGN KEY (league_id, team2_roster_id) REFERENCES season_teams(league_id, roster_id),
    FOREIGN KEY (league_id, winner_roster_id) REFERENCES season_teams(league_id, roster_id),
    FOREIGN KEY (league_id, loser_roster_id) REFERENCES season_teams(league_id, roster_id),
    FOREIGN KEY (league_id, bracket_type, bracket_match_num) REFERENCES bracket_matches(league_id, bracket_type, match_num)
);

CREATE INDEX IF NOT EXISTS idx_matchups_league_week
    ON matchups(league_id, week);

CREATE INDEX IF NOT EXISTS idx_matchups_team1_manager_id
    ON matchups(team1_manager_id);

CREATE INDEX IF NOT EXISTS idx_matchups_team2_manager_id
    ON matchups(team2_manager_id);

CREATE TABLE IF NOT EXISTS team_weeks (
    league_id TEXT NOT NULL REFERENCES leagues(league_id) ON DELETE CASCADE,
    week INTEGER NOT NULL,
    roster_id INTEGER NOT NULL,
    manager_id TEXT REFERENCES managers(manager_id),
    matchup_id INTEGER,
    game_type TEXT NOT NULL CHECK (game_type IN ('regular', 'winners_bracket', 'losers_bracket', 'consolation', 'bye')),
    opponent_roster_id INTEGER,
    opponent_manager_id TEXT REFERENCES managers(manager_id),
    points REAL NOT NULL,
    custom_points REAL,
    effective_points REAL NOT NULL,
    opponent_points REAL,
    result TEXT NOT NULL CHECK (result IN ('W', 'L', 'T', 'BYE', 'PENDING')),
    bench_points REAL NOT NULL DEFAULT 0,
    optimal_points REAL NOT NULL DEFAULT 0,
    PRIMARY KEY (league_id, week, roster_id),
    FOREIGN KEY (league_id, roster_id) REFERENCES season_teams(league_id, roster_id) ON DELETE CASCADE,
    FOREIGN KEY (league_id, opponent_roster_id) REFERENCES season_teams(league_id, roster_id),
    FOREIGN KEY (league_id, week, matchup_id) REFERENCES matchups(league_id, week, matchup_id)
);

CREATE INDEX IF NOT EXISTS idx_team_weeks_league_week
    ON team_weeks(league_id, week);

CREATE INDEX IF NOT EXISTS idx_team_weeks_manager_id
    ON team_weeks(manager_id);

CREATE INDEX IF NOT EXISTS idx_team_weeks_opponent_manager_id
    ON team_weeks(opponent_manager_id);

CREATE TABLE IF NOT EXISTS team_week_players (
    league_id TEXT NOT NULL,
    week INTEGER NOT NULL,
    roster_id INTEGER NOT NULL,
    player_id TEXT NOT NULL REFERENCES players(player_id),
    points REAL NOT NULL DEFAULT 0,
    is_starter INTEGER NOT NULL CHECK (is_starter IN (0, 1)),
    starter_slot_index INTEGER,
    starter_slot_type TEXT,
    PRIMARY KEY (league_id, week, roster_id, player_id),
    FOREIGN KEY (league_id, week, roster_id) REFERENCES team_weeks(league_id, week, roster_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_team_week_players_league_week
    ON team_week_players(league_id, week);

CREATE INDEX IF NOT EXISTS idx_team_week_players_player_id
    ON team_week_players(player_id);

-- ============================================================================
-- 7. Drafts & Keepers
-- ============================================================================

CREATE TABLE IF NOT EXISTS drafts (
    draft_id TEXT PRIMARY KEY,
    league_id TEXT NOT NULL REFERENCES leagues(league_id) ON DELETE CASCADE,
    season INTEGER NOT NULL,
    status TEXT NOT NULL,
    draft_type TEXT NOT NULL,
    rounds INTEGER NOT NULL,
    teams INTEGER NOT NULL,
    reversal_round INTEGER NOT NULL DEFAULT 0,
    pick_timer INTEGER,
    start_time INTEGER,
    last_picked INTEGER,
    settings_json TEXT,
    metadata_json TEXT
);

CREATE INDEX IF NOT EXISTS idx_drafts_league_id
    ON drafts(league_id);

CREATE INDEX IF NOT EXISTS idx_drafts_status
    ON drafts(status);

CREATE TABLE IF NOT EXISTS draft_slots (
    draft_id TEXT NOT NULL REFERENCES drafts(draft_id) ON DELETE CASCADE,
    draft_slot INTEGER NOT NULL,
    roster_id INTEGER,
    sleeper_user_id TEXT REFERENCES manager_sleeper_aliases(sleeper_user_id),
    manager_id TEXT REFERENCES managers(manager_id),
    PRIMARY KEY (draft_id, draft_slot)
);

CREATE INDEX IF NOT EXISTS idx_draft_slots_manager_id
    ON draft_slots(manager_id);

CREATE TABLE IF NOT EXISTS draft_picks (
    draft_id TEXT NOT NULL REFERENCES drafts(draft_id) ON DELETE CASCADE,
    pick_no INTEGER NOT NULL,
    league_id TEXT NOT NULL REFERENCES leagues(league_id) ON DELETE CASCADE,
    round INTEGER NOT NULL,
    draft_slot INTEGER NOT NULL,
    pick_in_round INTEGER NOT NULL,
    roster_id INTEGER NOT NULL,
    picked_by_user_id TEXT REFERENCES manager_sleeper_aliases(sleeper_user_id),
    manager_id TEXT REFERENCES managers(manager_id),
    player_id TEXT NOT NULL REFERENCES players(player_id),
    is_keeper INTEGER NOT NULL DEFAULT 0 CHECK (is_keeper IN (0, 1)),
    player_name_snapshot TEXT,
    position_snapshot TEXT,
    nfl_team_snapshot TEXT,
    years_exp_snapshot INTEGER,
    PRIMARY KEY (draft_id, pick_no),
    FOREIGN KEY (league_id, roster_id) REFERENCES season_teams(league_id, roster_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_draft_picks_league_id
    ON draft_picks(league_id);

CREATE INDEX IF NOT EXISTS idx_draft_picks_manager_id
    ON draft_picks(manager_id);

CREATE INDEX IF NOT EXISTS idx_draft_picks_player_id
    ON draft_picks(player_id);

CREATE INDEX IF NOT EXISTS idx_draft_picks_is_keeper
    ON draft_picks(league_id, is_keeper);

-- ============================================================================
-- 8. Transactions & Traded Picks
-- ============================================================================

CREATE TABLE IF NOT EXISTS transactions (
    transaction_id TEXT PRIMARY KEY,
    league_id TEXT NOT NULL REFERENCES leagues(league_id) ON DELETE CASCADE,
    week INTEGER NOT NULL,
    leg INTEGER,
    type TEXT NOT NULL,
    status TEXT NOT NULL,
    creator_user_id TEXT REFERENCES manager_sleeper_aliases(sleeper_user_id),
    creator_manager_id TEXT REFERENCES managers(manager_id),
    waiver_bid INTEGER,
    waiver_seq INTEGER,
    created_at INTEGER,
    status_updated_at INTEGER,
    notes TEXT
);

CREATE INDEX IF NOT EXISTS idx_transactions_league_week
    ON transactions(league_id, week);

CREATE INDEX IF NOT EXISTS idx_transactions_status
    ON transactions(status);

CREATE INDEX IF NOT EXISTS idx_transactions_type
    ON transactions(type);

CREATE INDEX IF NOT EXISTS idx_transactions_creator_manager_id
    ON transactions(creator_manager_id);

CREATE TABLE IF NOT EXISTS transaction_rosters (
    transaction_id TEXT NOT NULL REFERENCES transactions(transaction_id) ON DELETE CASCADE,
    roster_id INTEGER NOT NULL,
    consented INTEGER NOT NULL DEFAULT 0 CHECK (consented IN (0, 1)),
    PRIMARY KEY (transaction_id, roster_id)
);

CREATE INDEX IF NOT EXISTS idx_transaction_rosters_roster_id
    ON transaction_rosters(roster_id);

CREATE TABLE IF NOT EXISTS transaction_assets (
    id INTEGER PRIMARY KEY,
    transaction_id TEXT NOT NULL REFERENCES transactions(transaction_id) ON DELETE CASCADE,
    asset_type TEXT NOT NULL CHECK (asset_type IN ('player', 'draft_pick', 'faab')),
    direction TEXT NOT NULL CHECK (direction IN ('add', 'drop')),
    roster_id INTEGER NOT NULL,
    counterparty_roster_id INTEGER,
    player_id TEXT REFERENCES players(player_id),
    pick_season INTEGER,
    pick_round INTEGER,
    pick_original_roster_id INTEGER,
    faab_amount INTEGER
);

CREATE INDEX IF NOT EXISTS idx_transaction_assets_transaction_id
    ON transaction_assets(transaction_id);

CREATE INDEX IF NOT EXISTS idx_transaction_assets_player_id
    ON transaction_assets(player_id);

CREATE INDEX IF NOT EXISTS idx_transaction_assets_roster_id
    ON transaction_assets(roster_id);

CREATE INDEX IF NOT EXISTS idx_transaction_assets_type
    ON transaction_assets(asset_type);

CREATE TABLE IF NOT EXISTS traded_picks (
    league_id TEXT NOT NULL REFERENCES leagues(league_id) ON DELETE CASCADE,
    season INTEGER NOT NULL,
    round INTEGER NOT NULL,
    original_roster_id INTEGER NOT NULL,
    owner_roster_id INTEGER NOT NULL,
    previous_owner_roster_id INTEGER,
    owner_manager_id TEXT REFERENCES managers(manager_id),
    original_manager_id TEXT REFERENCES managers(manager_id),
    PRIMARY KEY (league_id, season, round, original_roster_id),
    FOREIGN KEY (league_id, original_roster_id) REFERENCES season_teams(league_id, roster_id) ON DELETE CASCADE,
    FOREIGN KEY (league_id, owner_roster_id) REFERENCES season_teams(league_id, roster_id),
    FOREIGN KEY (league_id, previous_owner_roster_id) REFERENCES season_teams(league_id, roster_id)
);

CREATE INDEX IF NOT EXISTS idx_traded_picks_owner_manager_id
    ON traded_picks(owner_manager_id);

CREATE INDEX IF NOT EXISTS idx_traded_picks_original_manager_id
    ON traded_picks(original_manager_id);
