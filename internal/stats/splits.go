// Package stats holds pure functions over league game data. No I/O.
package stats

import "math"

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
	Scope       string // regular, playoffs (winners bracket) or all
	AfterResult string // W or L: the result of the previous game in the same season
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

// Splits filters games and aggregates the matches. games must be in play order
// (season, then week). Only completed games (W, L, T) count; PENDING and BYE never do.
// "Previous game" for AfterResult is the completed game before it in the same
// season, whatever its scope: the first playoff game looks back to the last
// regular-season game.
func Splits(games []Game, f SplitFilter) Split {
	var s Split
	prevSeason, prevResult := 0, ""
	for _, g := range games {
		if !isCompleted(g.Result) {
			continue
		}
		previous := ""
		if g.Season == prevSeason {
			previous = prevResult
		}
		prevSeason, prevResult = g.Season, g.Result

		if !inScope(g.GameType, f.Scope) || !matches(g, previous, f) {
			continue
		}
		s.Matched = append(s.Matched, g)
		s.Games++
		s.AvgPF += g.PF
		s.AvgPA += g.PA
		switch g.Result {
		case "W":
			s.Wins++
		case "L":
			s.Losses++
		case "T":
			s.Ties++
		}
	}
	if s.Games > 0 {
		n := float64(s.Games)
		s.WinPct = (float64(s.Wins) + 0.5*float64(s.Ties)) / n
		s.AvgPF /= n
		s.AvgPA /= n
	}
	return s
}

func matches(g Game, previous string, f SplitFilter) bool {
	switch {
	case f.SeasonFrom != 0 && g.Season < f.SeasonFrom,
		f.SeasonTo != 0 && g.Season > f.SeasonTo,
		f.Week != 0 && g.Week != f.Week,
		f.OpponentID != "" && g.OpponentID != f.OpponentID,
		f.MaxMargin != 0 && !isClose(g.PF, g.PA, f.MaxMargin),
		f.AfterResult != "" && previous != f.AfterResult:
		return false
	}
	return true
}

// isClose reports whether a game was decided by less than threshold points.
// Scores have two decimals, so the margin is rounded to 2 dp first: otherwise
// 64.02 - 59.02 evaluates to 4.999999999999993 and a 5.00 margin counts as close.
func isClose(pf, pa, threshold float64) bool {
	margin := math.Round(math.Abs(pf-pa)*100) / 100
	return margin < threshold
}

func isCompleted(result string) bool {
	return result == "W" || result == "L" || result == "T"
}

// inScope applies the scope convention of analytics.gameScopeSQLCondition:
// playoffs is the winners bracket only; all adds losers bracket and consolation.
func inScope(gameType, scope string) bool {
	switch scope {
	case "playoffs":
		return gameType == "winners_bracket"
	case "all":
		switch gameType {
		case "regular", "winners_bracket", "losers_bracket", "consolation":
			return true
		}
		return false
	default:
		return gameType == "regular"
	}
}

// Cap returns at most the first n games and whether any were dropped.
func Cap(games []Game, n int) ([]Game, bool) {
	if len(games) <= n {
		return games, false
	}
	return games[:n], true
}
