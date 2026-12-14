package stats

// Metrics lists the leaderboard metrics Leaderboard accepts, in the order tools show them.
var Metrics = []string{
	"ppg",
	"best_season_pf",
	"win_pct",
	"luck",
	"points_left_on_table",
	"bottom_half_finishes",
	"close_game_win_pct",
}

// ManagerSeason is one manager's regular season in one league season.
type ManagerSeason struct {
	Season            int
	Wins              int
	Losses            int
	Ties              int
	PF                float64 // regular-season points for, completed games only
	OptimalPF         float64 // best possible lineup points over the same games
	RegularSeasonRank *int    // nil when the season has no standings yet
	FinalStanding     *int    // nil until the season is complete
}

// ManagerHistory is everything Leaderboard needs about one manager.
type ManagerHistory struct {
	ManagerID string
	Name      string
	Seasons   []ManagerSeason
	Games     []Game // every game, in play order; Leaderboard applies scope and status rules
}

// LeaderboardOptions selects the metric and the seasons. Zero season bounds mean "no bound".
type LeaderboardOptions struct {
	Metric      string
	SeasonFrom  int
	SeasonTo    int
	CloseMargin float64 // close_game_win_pct: a game is close when |PF-PA| < CloseMargin
}

// LeaderboardRow is one ranked manager. Fields a metric doesn't use are zero.
type LeaderboardRow struct {
	Rank           int // competition ranking: equal values share a rank (1, 1, 3)
	ManagerID      string
	Name           string
	Value          float64
	Wins           int // ppg, win_pct, close_game_win_pct
	Losses         int
	Ties           int
	Games          int
	Season         int // best_season_pf: the season the value comes from
	SeasonsCounted int // seasons that contributed to the value
}

// Leaderboard ranks managers by one metric. Not implemented yet ([red]).
func Leaderboard(managers []ManagerHistory, o LeaderboardOptions) ([]LeaderboardRow, error) {
	return nil, nil
}
