package analytics

import (
	"errors"
	"time"
)

var (
	// ErrNotFound indicates a requested entity (season, matchup, player, manager) does not exist.
	ErrNotFound = errors.New("not found")
	// ErrAmbiguousManager indicates a fuzzy manager query matched multiple managers equally closely.
	ErrAmbiguousManager = errors.New("ambiguous manager")
	// ErrAmbiguousPlayer indicates a player query matched multiple players equally closely.
	ErrAmbiguousPlayer = errors.New("ambiguous player")
	// ErrInvalidInput indicates invalid filter or parameter values.
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnsafeSQL indicates a read-only SQL query failed safety validation.
	ErrUnsafeSQL = errors.New("unsafe SQL statement")
)

// GameScope controls which game types are included in multi-season statistics.
type GameScope string

const (
	GameScopeRegular  GameScope = "regular"
	GameScopePlayoffs GameScope = "playoffs"
	GameScopeAll      GameScope = "all"
)

// ManagerInfo describes a resolved canonical manager and their Sleeper aliases.
type ManagerInfo struct {
	ManagerID     string         `json:"manager_id"`
	CanonicalName string         `json:"canonical_name"`
	Aliases       []ManagerAlias `json:"aliases,omitempty"`
}

// ManagerAlias represents a Sleeper user account linked to a canonical manager.
type ManagerAlias struct {
	SleeperUserID string `json:"sleeper_user_id"`
	DisplayName   string `json:"display_name"`
	Username      string `json:"username,omitempty"`
}

// ============================================================================
// Seasons & Rules
// ============================================================================

type ListSeasonsOptions struct {
	IncludeSupplemental bool
}

type SeasonSummary struct {
	LeagueID          string  `json:"league_id"`
	Season            int     `json:"season"`
	Name              string  `json:"name"`
	Status            string  `json:"status"`
	IsSupplemental    bool    `json:"is_supplemental"`
	TotalRosters      int     `json:"total_rosters"`
	DivisionsCount    int     `json:"divisions_count"`
	StartWeek         int     `json:"start_week"`
	PlayoffWeekStart  *int    `json:"playoff_week_start,omitempty"`
	FinalLeg          *int    `json:"final_leg,omitempty"`
	PlayoffTeams      *int    `json:"playoff_teams,omitempty"`
	MaxKeepers        *int    `json:"max_keepers,omitempty"`
	WaiverBudget      *int    `json:"waiver_budget,omitempty"`
	TradeDeadline     *int    `json:"trade_deadline,omitempty"`
	ChampionManagerID *string `json:"champion_manager_id,omitempty"`
	ChampionName      *string `json:"champion_name,omitempty"`
	ChampionTeamName  *string `json:"champion_team_name,omitempty"`
}

type LeagueRulesOptions struct {
	Season              int
	LeagueID            string
	CompareSeason       int
	CompareLeagueID     string
	IncludeSupplemental bool
}

type RuleItem struct {
	Category  string  `json:"category"` // "scoring" or "roster_slot"
	Key       string  `json:"key"`
	IsStarter *bool   `json:"is_starter,omitempty"`
	Value     float64 `json:"value"`
	RawValue  float64 `json:"raw_value"`
}

type SeasonRules struct {
	LeagueID         string             `json:"league_id"`
	Season           int                `json:"season"`
	LeagueName       string             `json:"league_name"`
	IsSupplemental   bool               `json:"is_supplemental"`
	TotalRosters     int                `json:"total_rosters"`
	PlayoffTeams     *int               `json:"playoff_teams,omitempty"`
	PlayoffWeekStart *int               `json:"playoff_week_start,omitempty"`
	MaxKeepers       *int               `json:"max_keepers,omitempty"`
	WaiverBudget     *int               `json:"waiver_budget,omitempty"`
	TradeDeadline    *int               `json:"trade_deadline,omitempty"`
	StarterSlots     map[string]int     `json:"starter_slots"`
	BenchSlots       int                `json:"bench_slots"`
	ScoringRules     map[string]float64 `json:"scoring_rules"`
	Rules            []RuleItem         `json:"rules"`
}

type RuleDiff struct {
	Category   string   `json:"category"` // "scoring", "roster_slot", "setting"
	Key        string   `json:"key"`
	ChangeType string   `json:"change_type"` // "added", "removed", "changed"
	FromValue  *float64 `json:"from_value,omitempty"`
	ToValue    *float64 `json:"to_value,omitempty"`
	Delta      *float64 `json:"delta,omitempty"`
}

type LeagueRulesResult struct {
	Season        SeasonRules  `json:"season"`
	CompareSeason *SeasonRules `json:"compare_season,omitempty"`
	Diffs         []RuleDiff   `json:"diffs,omitempty"`
}

// ============================================================================
// Manager Career Stats & All-Time Leaderboard
// ============================================================================

type ManagerCareerStatsOptions struct {
	Manager             string
	IncludeSupplemental bool
	GameScope           GameScope
}

type ManagerSeasonStat struct {
	LeagueID          string   `json:"league_id"`
	Season            int      `json:"season"`
	IsSupplemental    bool     `json:"is_supplemental"`
	LeagueName        string   `json:"league_name"`
	LeagueStatus      string   `json:"league_status"`
	RosterID          int      `json:"roster_id"`
	TeamName          string   `json:"team_name,omitempty"`
	Wins              int      `json:"wins"`
	Losses            int      `json:"losses"`
	Ties              int      `json:"ties"`
	WinPct            float64  `json:"win_pct"`
	RegularWins       int      `json:"regular_wins"`
	RegularLosses     int      `json:"regular_losses"`
	RegularTies       int      `json:"regular_ties"`
	PlayoffWins       int      `json:"playoff_wins"`
	PlayoffLosses     int      `json:"playoff_losses"`
	PlayoffTies       int      `json:"playoff_ties"`
	AllPlayWins       int      `json:"all_play_wins"`
	AllPlayLosses     int      `json:"all_play_losses"`
	AllPlayTies       int      `json:"all_play_ties"`
	AllPlayWinPct     float64  `json:"all_play_win_pct"`
	PointsFor         float64  `json:"points_for"`
	PointsAgainst     float64  `json:"points_against"`
	AvgBenchPoints    float64  `json:"avg_bench_points"`
	EffectivePoints   float64  `json:"effective_points"`
	OptimalPoints     float64  `json:"optimal_points"`
	LineupEfficiency  *float64 `json:"lineup_efficiency,omitempty"`
	RegularSeasonRank *int     `json:"regular_season_rank,omitempty"`
	FinalStanding     *int     `json:"final_standing,omitempty"`
	MadePlayoffs      *bool    `json:"made_playoffs,omitempty"`
	IsChampion        bool     `json:"is_champion"`
}

type ManagerCareerStats struct {
	Manager             ManagerInfo         `json:"manager"`
	IncludeSupplemental bool                `json:"include_supplemental"`
	GameScope           GameScope           `json:"game_scope"`
	SeasonsPlayed       int                 `json:"seasons_played"`
	CompletedSeasons    int                 `json:"completed_seasons"`
	Championships       int                 `json:"championships"`
	PlayoffAppearances  int                 `json:"playoff_appearances"`
	BestFinish          *int                `json:"best_finish,omitempty"`
	WorstFinish         *int                `json:"worst_finish,omitempty"`
	Wins                int                 `json:"wins"`
	Losses              int                 `json:"losses"`
	Ties                int                 `json:"ties"`
	WinPct              float64             `json:"win_pct"`
	RegularWins         int                 `json:"regular_wins"`
	RegularLosses       int                 `json:"regular_losses"`
	RegularTies         int                 `json:"regular_ties"`
	PlayoffWins         int                 `json:"playoff_wins"`
	PlayoffLosses       int                 `json:"playoff_losses"`
	PlayoffTies         int                 `json:"playoff_ties"`
	AllPlayWins         int                 `json:"all_play_wins"`
	AllPlayLosses       int                 `json:"all_play_losses"`
	AllPlayTies         int                 `json:"all_play_ties"`
	AllPlayWinPct       float64             `json:"all_play_win_pct"`
	PointsFor           float64             `json:"points_for"`
	PointsAgainst       float64             `json:"points_against"`
	PointsPerGame       float64             `json:"points_per_game"`
	AvgBenchPoints      float64             `json:"avg_bench_points"`
	LineupEfficiency    *float64            `json:"lineup_efficiency,omitempty"`
	Seasons             []ManagerSeasonStat `json:"seasons"`
}

type LeaderboardOptions struct {
	IncludeSupplemental bool
	GameScope           GameScope
	SortBy              string // wins, win_pct, fpts, ppg, championships, playoffs, all_play_win_pct, lineup_efficiency
	Limit               int
}

type LeaderboardEntry struct {
	Rank               int      `json:"rank"`
	ManagerID          string   `json:"manager_id"`
	CanonicalName      string   `json:"canonical_name"`
	SeasonsPlayed      int      `json:"seasons_played"`
	Championships      int      `json:"championships"`
	PlayoffAppearances int      `json:"playoff_appearances"`
	Wins               int      `json:"wins"`
	Losses             int      `json:"losses"`
	Ties               int      `json:"ties"`
	WinPct             float64  `json:"win_pct"`
	RegularWins        int      `json:"regular_wins"`
	RegularLosses      int      `json:"regular_losses"`
	RegularTies        int      `json:"regular_ties"`
	PlayoffWins        int      `json:"playoff_wins"`
	PlayoffLosses      int      `json:"playoff_losses"`
	PlayoffTies        int      `json:"playoff_ties"`
	AllPlayWins        int      `json:"all_play_wins"`
	AllPlayLosses      int      `json:"all_play_losses"`
	AllPlayTies        int      `json:"all_play_ties"`
	AllPlayWinPct      float64  `json:"all_play_win_pct"`
	PointsFor          float64  `json:"points_for"`
	PointsAgainst      float64  `json:"points_against"`
	PointsPerGame      float64  `json:"points_per_game"`
	AvgBenchPoints     float64  `json:"avg_bench_points"`
	LineupEfficiency   *float64 `json:"lineup_efficiency,omitempty"`
}

// ============================================================================
// Head-to-Head
// ============================================================================

type HeadToHeadOptions struct {
	ManagerA            string
	ManagerB            string
	IncludeSupplemental bool
	GameScope           GameScope
	Season              int
}

type HeadToHeadGame struct {
	LeagueID        string  `json:"league_id"`
	Season          int     `json:"season"`
	IsSupplemental  bool    `json:"is_supplemental"`
	Week            int     `json:"week"`
	MatchupID       int     `json:"matchup_id"`
	GameType        string  `json:"game_type"`
	BracketType     *string `json:"bracket_type,omitempty"`
	BracketRound    *int    `json:"bracket_round,omitempty"`
	ManagerAPoints  float64 `json:"manager_a_points"`
	ManagerBPoints  float64 `json:"manager_b_points"`
	Margin          float64 `json:"margin"`
	PointDiff       float64 `json:"point_diff"` // manager_a_points - manager_b_points
	WinnerManagerID *string `json:"winner_manager_id,omitempty"`
	WinnerName      *string `json:"winner_name,omitempty"`
	IsTie           bool    `json:"is_tie"`
}

type HeadToHeadResult struct {
	ManagerA            ManagerInfo      `json:"manager_a"`
	ManagerB            ManagerInfo      `json:"manager_b"`
	IncludeSupplemental bool             `json:"include_supplemental"`
	GameScope           GameScope        `json:"game_scope"`
	TotalGames          int              `json:"total_games"`
	ManagerAWins        int              `json:"manager_a_wins"`
	ManagerBWins        int              `json:"manager_b_wins"`
	Ties                int              `json:"ties"`
	ManagerAPoints      float64          `json:"manager_a_points"`
	ManagerBPoints      float64          `json:"manager_b_points"`
	AvgMargin           float64          `json:"avg_margin"`
	Games               []HeadToHeadGame `json:"games"`
}

// ============================================================================
// Standings & Playoff Brackets
// ============================================================================

type SeasonStandingsOptions struct {
	Season              int
	LeagueID            string
	IncludeSupplemental bool
}

type SeasonStandingRow struct {
	LeagueID          string   `json:"league_id"`
	Season            int      `json:"season"`
	IsSupplemental    bool     `json:"is_supplemental"`
	LeagueName        string   `json:"league_name"`
	DivisionID        *int     `json:"division_id,omitempty"`
	DivisionName      string   `json:"division_name,omitempty"`
	RosterID          int      `json:"roster_id"`
	ManagerID         string   `json:"manager_id,omitempty"`
	CanonicalName     string   `json:"canonical_name,omitempty"`
	TeamName          string   `json:"team_name,omitempty"`
	Wins              int      `json:"wins"`
	Losses            int      `json:"losses"`
	Ties              int      `json:"ties"`
	Fpts              float64  `json:"fpts"`
	FptsAgainst       float64  `json:"fpts_against"`
	Ppts              float64  `json:"ppts"`
	WaiverBudgetUsed  int      `json:"waiver_budget_used"`
	RegularSeasonRank *int     `json:"regular_season_rank,omitempty"`
	FinalStanding     *int     `json:"final_standing,omitempty"`
	MadePlayoffs      *bool    `json:"made_playoffs,omitempty"`
	IsChampion        bool     `json:"is_champion"`
	AllPlayWins       int      `json:"all_play_wins"`
	AllPlayLosses     int      `json:"all_play_losses"`
	AllPlayTies       int      `json:"all_play_ties"`
	AvgBenchPoints    float64  `json:"avg_bench_points"`
	LineupEfficiency  *float64 `json:"lineup_efficiency,omitempty"`
	RecordString      string   `json:"record_string,omitempty"`
	Streak            string   `json:"streak,omitempty"`
}

type SeasonStandingsResult struct {
	LeagueID       string              `json:"league_id"`
	Season         int                 `json:"season"`
	LeagueName     string              `json:"league_name"`
	LeagueStatus   string              `json:"league_status"`
	IsSupplemental bool                `json:"is_supplemental"`
	Standings      []SeasonStandingRow `json:"standings"`
}

type PlayoffBracketOptions struct {
	Season              int
	LeagueID            string
	BracketType         string // "", "winners", "losers"
	IncludeSupplemental bool
}

type BracketMatchView struct {
	BracketType      string   `json:"bracket_type"`
	MatchNum         int      `json:"match_num"`
	Round            int      `json:"round"`
	Week             *int     `json:"week,omitempty"`
	PlacementRank    *int     `json:"placement_rank,omitempty"`
	T1RosterID       *int     `json:"t1_roster_id,omitempty"`
	T1ManagerID      string   `json:"t1_manager_id,omitempty"`
	T1ManagerName    string   `json:"t1_manager_name,omitempty"`
	T1TeamName       string   `json:"t1_team_name,omitempty"`
	T1Points         *float64 `json:"t1_points,omitempty"`
	T2RosterID       *int     `json:"t2_roster_id,omitempty"`
	T2ManagerID      string   `json:"t2_manager_id,omitempty"`
	T2ManagerName    string   `json:"t2_manager_name,omitempty"`
	T2TeamName       string   `json:"t2_team_name,omitempty"`
	T2Points         *float64 `json:"t2_points,omitempty"`
	WinnerRosterID   *int     `json:"winner_roster_id,omitempty"`
	WinnerManager    string   `json:"winner_manager,omitempty"`
	LoserRosterID    *int     `json:"loser_roster_id,omitempty"`
	T1FromMatch      *int     `json:"t1_from_match,omitempty"`
	T1FromOutcome    *string  `json:"t1_from_outcome,omitempty"`
	T2FromMatch      *int     `json:"t2_from_match,omitempty"`
	T2FromOutcome    *string  `json:"t2_from_outcome,omitempty"`
	T1OriginalRoster *int     `json:"t1_original_roster_id,omitempty"`
	T2OriginalRoster *int     `json:"t2_original_roster_id,omitempty"`
}

type PlayoffBracketResult struct {
	LeagueID       string             `json:"league_id"`
	Season         int                `json:"season"`
	LeagueName     string             `json:"league_name"`
	LeagueStatus   string             `json:"league_status"`
	IsSupplemental bool               `json:"is_supplemental"`
	WinnersBracket []BracketMatchView `json:"winners_bracket,omitempty"`
	LosersBracket  []BracketMatchView `json:"losers_bracket,omitempty"`
}

// ============================================================================
// Weekly Matchups & Matchup Detail
// ============================================================================

type WeekMatchupsOptions struct {
	Season              int
	LeagueID            string
	Week                int
	IncludeSupplemental bool
}

type WeekMatchupSummary struct {
	MatchupID      int      `json:"matchup_id"`
	GameType       string   `json:"game_type"`
	BracketType    *string  `json:"bracket_type,omitempty"`
	BracketRound   *int     `json:"bracket_round,omitempty"`
	PlacementRank  *int     `json:"placement_rank,omitempty"`
	Team1RosterID  int      `json:"team1_roster_id"`
	Team1ManagerID string   `json:"team1_manager_id,omitempty"`
	Team1Manager   string   `json:"team1_manager,omitempty"`
	Team1TeamName  string   `json:"team1_team_name,omitempty"`
	Team1Points    float64  `json:"team1_points"`
	Team2RosterID  *int     `json:"team2_roster_id,omitempty"`
	Team2ManagerID string   `json:"team2_manager_id,omitempty"`
	Team2Manager   string   `json:"team2_manager,omitempty"`
	Team2TeamName  string   `json:"team2_team_name,omitempty"`
	Team2Points    *float64 `json:"team2_points,omitempty"`
	WinnerRosterID *int     `json:"winner_roster_id,omitempty"`
	WinnerManager  string   `json:"winner_manager,omitempty"`
	IsTie          bool     `json:"is_tie"`
	Margin         *float64 `json:"margin,omitempty"`
}

type ByeTeamSummary struct {
	RosterID        int     `json:"roster_id"`
	ManagerID       string  `json:"manager_id,omitempty"`
	ManagerName     string  `json:"manager_name,omitempty"`
	TeamName        string  `json:"team_name,omitempty"`
	EffectivePoints float64 `json:"effective_points"`
	BenchPoints     float64 `json:"bench_points"`
	OptimalPoints   float64 `json:"optimal_points"`
}

type WeekMatchupsResult struct {
	LeagueID       string               `json:"league_id"`
	Season         int                  `json:"season"`
	LeagueName     string               `json:"league_name"`
	IsSupplemental bool                 `json:"is_supplemental"`
	Week           int                  `json:"week"`
	Matchups       []WeekMatchupSummary `json:"matchups"`
	Byes           []ByeTeamSummary     `json:"byes,omitempty"`
}

type MatchupDetailOptions struct {
	Season              int
	LeagueID            string
	Week                int
	MatchupID           int
	Manager             string
	RosterID            int
	IncludeSupplemental bool
}

type LineupPlayer struct {
	PlayerID         string  `json:"player_id"`
	PlayerName       string  `json:"player_name"`
	Position         string  `json:"position,omitempty"`
	NFLTeam          string  `json:"nfl_team,omitempty"`
	Points           float64 `json:"points"`
	IsStarter        bool    `json:"is_starter"`
	StarterSlotIndex *int    `json:"starter_slot_index,omitempty"`
	StarterSlotType  string  `json:"starter_slot_type,omitempty"`
}

type MatchupTeamDetail struct {
	RosterID          int            `json:"roster_id"`
	ManagerID         string         `json:"manager_id,omitempty"`
	ManagerName       string         `json:"manager_name,omitempty"`
	TeamName          string         `json:"team_name,omitempty"`
	Result            string         `json:"result"`
	Points            float64        `json:"points"`
	CustomPoints      *float64       `json:"custom_points,omitempty"`
	EffectivePoints   float64        `json:"effective_points"`
	BenchPoints       float64        `json:"bench_points"`
	OptimalPoints     float64        `json:"optimal_points"`
	PointsLeftOnBench float64        `json:"points_left_on_bench"`
	LineupEfficiency  *float64       `json:"lineup_efficiency,omitempty"`
	Starters          []LineupPlayer `json:"starters"`
	Bench             []LineupPlayer `json:"bench"`
}

type MatchupDetailResult struct {
	LeagueID       string             `json:"league_id"`
	Season         int                `json:"season"`
	LeagueName     string             `json:"league_name"`
	IsSupplemental bool               `json:"is_supplemental"`
	Week           int                `json:"week"`
	MatchupID      int                `json:"matchup_id"`
	GameType       string             `json:"game_type"`
	Margin         *float64           `json:"margin,omitempty"`
	IsTie          bool               `json:"is_tie"`
	Team1          MatchupTeamDetail  `json:"team1"`
	Team2          *MatchupTeamDetail `json:"team2,omitempty"`
}

// ============================================================================
// Draft Recap & Keeper History
// ============================================================================

type DraftRecapOptions struct {
	Season              int
	LeagueID            string
	Round               int
	Manager             string
	KeepersOnly         bool
	IncludeSupplemental bool
}

type DraftSlotView struct {
	DraftSlot   int    `json:"draft_slot"`
	RosterID    *int   `json:"roster_id,omitempty"`
	ManagerID   string `json:"manager_id,omitempty"`
	ManagerName string `json:"manager_name,omitempty"`
	TeamName    string `json:"team_name,omitempty"`
}

type DraftPickView struct {
	PickNo        int     `json:"pick_no"`
	Round         int     `json:"round"`
	PickInRound   int     `json:"pick_in_round"`
	DraftSlot     int     `json:"draft_slot"`
	RosterID      int     `json:"roster_id"`
	ManagerID     string  `json:"manager_id,omitempty"`
	ManagerName   string  `json:"manager_name,omitempty"`
	TeamName      string  `json:"team_name,omitempty"`
	PlayerID      string  `json:"player_id"`
	PlayerName    string  `json:"player_name"`
	Position      string  `json:"position,omitempty"`
	NFLTeam       string  `json:"nfl_team,omitempty"`
	IsKeeper      bool    `json:"is_keeper"`
	SeasonPoints  float64 `json:"season_points"`
	StarterPoints float64 `json:"starter_points"`
}

type DraftRecapResult struct {
	DraftID        string          `json:"draft_id"`
	LeagueID       string          `json:"league_id"`
	Season         int             `json:"season"`
	LeagueName     string          `json:"league_name"`
	IsSupplemental bool            `json:"is_supplemental"`
	Status         string          `json:"status"`
	DraftType      string          `json:"draft_type"`
	Rounds         int             `json:"rounds"`
	Teams          int             `json:"teams"`
	Slots          []DraftSlotView `json:"slots"`
	Picks          []DraftPickView `json:"picks"`
}

type KeeperHistoryOptions struct {
	IncludeSupplemental bool
	Season              int
	Manager             string
	Player              string
}

type KeeperHistoryRow struct {
	LeagueID       string  `json:"league_id"`
	Season         int     `json:"season"`
	IsSupplemental bool    `json:"is_supplemental"`
	LeagueName     string  `json:"league_name"`
	DraftID        string  `json:"draft_id"`
	RosterID       int     `json:"roster_id"`
	ManagerID      string  `json:"manager_id,omitempty"`
	ManagerName    string  `json:"manager_name,omitempty"`
	TeamName       string  `json:"team_name,omitempty"`
	Round          int     `json:"round"`
	PickNo         int     `json:"pick_no"`
	PickInRound    int     `json:"pick_in_round"`
	PlayerID       string  `json:"player_id"`
	PlayerName     string  `json:"player_name"`
	Position       string  `json:"position,omitempty"`
	NFLTeam        string  `json:"nfl_team,omitempty"`
	TotalPoints    float64 `json:"total_points"`
	StarterPoints  float64 `json:"starter_points"`
	WeeksRostered  int     `json:"weeks_rostered"`
	WeeksStarted   int     `json:"weeks_started"`
}

// ============================================================================
// Transactions & FAAB
// ============================================================================

type TransactionsOptions struct {
	IncludeSupplemental bool
	IncludeFailed       bool
	Season              int
	Week                int
	Type                string // trade, waiver, free_agent, commissioner
	Manager             string
	Player              string
	Limit               int
}

type TransactionAssetView struct {
	AssetType               string `json:"asset_type"` // player, draft_pick, faab
	Direction               string `json:"direction"`  // add, drop
	RosterID                int    `json:"roster_id"`
	ManagerID               string `json:"manager_id,omitempty"`
	ManagerName             string `json:"manager_name,omitempty"`
	CounterpartyRosterID    *int   `json:"counterparty_roster_id,omitempty"`
	CounterpartyManagerID   string `json:"counterparty_manager_id,omitempty"`
	CounterpartyManagerName string `json:"counterparty_manager_name,omitempty"`
	PlayerID                string `json:"player_id,omitempty"`
	PlayerName              string `json:"player_name,omitempty"`
	PlayerPosition          string `json:"player_position,omitempty"`
	PlayerNFLTeam           string `json:"player_nfl_team,omitempty"`
	PickSeason              *int   `json:"pick_season,omitempty"`
	PickRound               *int   `json:"pick_round,omitempty"`
	PickOriginalRosterID    *int   `json:"pick_original_roster_id,omitempty"`
	PickOriginalManagerName string `json:"pick_original_manager_name,omitempty"`
	FAABAmount              *int   `json:"faab_amount,omitempty"`
}

type TransactionView struct {
	TransactionID      string                 `json:"transaction_id"`
	LeagueID           string                 `json:"league_id"`
	Season             int                    `json:"season"`
	IsSupplemental     bool                   `json:"is_supplemental"`
	Week               int                    `json:"week"`
	Type               string                 `json:"type"`
	Status             string                 `json:"status"`
	WaiverBid          *int                   `json:"waiver_bid,omitempty"`
	WaiverSeq          *int                   `json:"waiver_seq,omitempty"`
	CreatedAt          *int64                 `json:"created_at,omitempty"`
	Notes              string                 `json:"notes,omitempty"`
	CreatorManagerID   string                 `json:"creator_manager_id,omitempty"`
	CreatorManagerName string                 `json:"creator_manager_name,omitempty"`
	Assets             []TransactionAssetView `json:"assets"`
}

type FAABStatsOptions struct {
	IncludeSupplemental bool
	IncludeFailed       bool
	Season              int
	Manager             string
	TopBidsLimit        int
}

type ManagerFAABSummary struct {
	ManagerID      string  `json:"manager_id"`
	CanonicalName  string  `json:"canonical_name"`
	Seasons        int     `json:"seasons"`
	WinningBids    int     `json:"winning_bids"`
	TotalSpent     int     `json:"total_spent"`
	AvgWinningBid  float64 `json:"avg_winning_bid"`
	MaxWinningBid  int     `json:"max_winning_bid"`
	ZeroDollarAdds int     `json:"zero_dollar_adds"`
	FailedBids     int     `json:"failed_bids"`
	TotalFailedBid int     `json:"total_failed_bid"`
	MaxFailedBid   int     `json:"max_failed_bid"`
}

type FAABBidRecord struct {
	TransactionID  string `json:"transaction_id"`
	Season         int    `json:"season"`
	IsSupplemental bool   `json:"is_supplemental"`
	Week           int    `json:"week"`
	Status         string `json:"status"`
	WaiverBid      int    `json:"waiver_bid"`
	ManagerID      string `json:"manager_id,omitempty"`
	ManagerName    string `json:"manager_name,omitempty"`
	PlayerID       string `json:"player_id,omitempty"`
	PlayerName     string `json:"player_name,omitempty"`
	PlayerPosition string `json:"player_position,omitempty"`
	Notes          string `json:"notes,omitempty"`
}

type FAABStatsResult struct {
	IncludeSupplemental bool                 `json:"include_supplemental"`
	IncludeFailed       bool                 `json:"include_failed"`
	Season              int                  `json:"season,omitempty"`
	ManagerSummaries    []ManagerFAABSummary `json:"manager_summaries"`
	TopBids             []FAABBidRecord      `json:"top_bids"`
}

// ============================================================================
// Player League History
// ============================================================================

type PlayerHistoryOptions struct {
	Player              string
	IncludeSupplemental bool
	IncludeFailed       bool
	Season              int
}

type PlayerInfo struct {
	PlayerID     string `json:"player_id"`
	FullName     string `json:"full_name"`
	Position     string `json:"position,omitempty"`
	NFLTeam      string `json:"nfl_team,omitempty"`
	Status       string `json:"status,omitempty"`
	InjuryStatus string `json:"injury_status,omitempty"`
	Age          *int   `json:"age,omitempty"`
	YearsExp     *int   `json:"years_exp,omitempty"`
}

type PlayerDraftEvent struct {
	LeagueID       string `json:"league_id"`
	Season         int    `json:"season"`
	IsSupplemental bool   `json:"is_supplemental"`
	DraftID        string `json:"draft_id"`
	Round          int    `json:"round"`
	PickNo         int    `json:"pick_no"`
	PickInRound    int    `json:"pick_in_round"`
	RosterID       int    `json:"roster_id"`
	ManagerID      string `json:"manager_id,omitempty"`
	ManagerName    string `json:"manager_name,omitempty"`
	IsKeeper       bool   `json:"is_keeper"`
}

type PlayerTransactionEvent struct {
	TransactionID           string `json:"transaction_id"`
	LeagueID                string `json:"league_id"`
	Season                  int    `json:"season"`
	IsSupplemental          bool   `json:"is_supplemental"`
	Week                    int    `json:"week"`
	Type                    string `json:"type"`
	Status                  string `json:"status"`
	Direction               string `json:"direction"`
	RosterID                int    `json:"roster_id"`
	ManagerID               string `json:"manager_id,omitempty"`
	ManagerName             string `json:"manager_name,omitempty"`
	CounterpartyManagerName string `json:"counterparty_manager_name,omitempty"`
	WaiverBid               *int   `json:"waiver_bid,omitempty"`
	Notes                   string `json:"notes,omitempty"`
}

type PlayerWeeklyLog struct {
	LeagueID        string  `json:"league_id"`
	Season          int     `json:"season"`
	IsSupplemental  bool    `json:"is_supplemental"`
	Week            int     `json:"week"`
	GameType        string  `json:"game_type"`
	RosterID        int     `json:"roster_id"`
	ManagerID       string  `json:"manager_id,omitempty"`
	ManagerName     string  `json:"manager_name,omitempty"`
	Points          float64 `json:"points"`
	IsStarter       bool    `json:"is_starter"`
	StarterSlotType string  `json:"starter_slot_type,omitempty"`
}

type PlayerSeasonSummary struct {
	LeagueID       string   `json:"league_id"`
	Season         int      `json:"season"`
	IsSupplemental bool     `json:"is_supplemental"`
	Managers       []string `json:"managers"`
	WeeksRostered  int      `json:"weeks_rostered"`
	WeeksStarted   int      `json:"weeks_started"`
	TotalPoints    float64  `json:"total_points"`
	StarterPoints  float64  `json:"starter_points"`
	AvgPoints      float64  `json:"avg_points"`
}

type PlayerLeagueHistory struct {
	Player              PlayerInfo               `json:"player"`
	IncludeSupplemental bool                     `json:"include_supplemental"`
	IncludeFailed       bool                     `json:"include_failed"`
	Drafts              []PlayerDraftEvent       `json:"drafts"`
	Transactions        []PlayerTransactionEvent `json:"transactions"`
	SeasonSummaries     []PlayerSeasonSummary    `json:"season_summaries"`
	WeeklyLogs          []PlayerWeeklyLog        `json:"weekly_logs"`
}

// ============================================================================
// Read-Only SQL
// ============================================================================

const (
	DefaultTransactionsLimit = 100
	MaxTransactionsLimit     = 500
	DefaultReadOnlyMaxRows   = 200
	DefaultReadOnlyTimeout   = 5 * time.Second
	MaxReadOnlyTimeout       = 30 * time.Second
)

type ReadOnlySQLOptions struct {
	MaxRows int
	Timeout time.Duration
}

type SQLQueryResult struct {
	Columns   []string         `json:"columns"`
	Rows      []map[string]any `json:"rows"`
	RowCount  int              `json:"row_count"`
	Truncated bool             `json:"truncated"`
}
