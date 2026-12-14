// Package stats holds pure functions over league game data. No I/O.
package stats

// Game is one game from one manager's point of view.
type Game struct {
	Season       int
	Week         int
	GameType     string // regular, winners_bracket, losers_bracket, consolation
	OpponentID   string
	OpponentName string
	Result       string // W, L, T, PENDING or BYE
	PF           float64
	PA           float64
}

// SplitFilter selects games. Zero values mean "no filter"; an empty Scope means regular.
type SplitFilter struct {
	SeasonFrom  int
	SeasonTo    int
	Week        int
	Scope       string  // regular, playoffs (winners bracket) or all
	AfterResult string  // W or L: the result of the previous game in the same season
	OpponentID  string
	MaxMargin   float64 // keep games with |PF-PA| < MaxMargin
}

// Split is the record and averages of the games a filter matched.
type Split struct {
	Wins    int
	Losses  int
	Ties    int
	Games   int
	WinPct  float64
	AvgPF   float64
	AvgPA   float64
	Matched []Game
}

// Splits filters games and aggregates the matches.
// Not implemented yet (TASKS.md ticket 3, red checkpoint).
func Splits(games []Game, f SplitFilter) Split {
	return Split{}
}

// Cap returns at most n games and whether any were dropped.
// Not implemented yet (TASKS.md ticket 3, red checkpoint).
func Cap(games []Game, n int) ([]Game, bool) {
	return nil, false
}
