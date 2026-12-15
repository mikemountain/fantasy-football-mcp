package stats

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
)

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

// LowerIsBetter reports whether a metric ranks its smallest value first.
func LowerIsBetter(metric string) bool {
	return metric == "points_left_on_table" || metric == "bottom_half_finishes"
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

func (s ManagerSeason) games() int { return s.Wins + s.Losses + s.Ties }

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

func (o LeaderboardOptions) inRange(season int) bool {
	return (o.SeasonFrom == 0 || season >= o.SeasonFrom) && (o.SeasonTo == 0 || season <= o.SeasonTo)
}

// LeaderboardRow is one ranked manager. Fields a metric doesn't use are zero.
type LeaderboardRow struct {
	Rank            int // competition ranking: equal values share a rank (1, 1, 3)
	ManagerID       string
	Name            string
	Value           float64
	Wins            int // ppg, win_pct, best_season_pf (that season), close_game_win_pct
	Losses          int
	Ties            int
	Games           int
	Season          int     // best_season_pf: the season the value comes from
	SeasonsCounted  int     // seasons that contributed to the value
	TotalPointsLeft float64 // points_left_on_table: optimal minus actual over all counted games
}

// valueTolerance treats values this close as equal when ranking.
const valueTolerance = 1e-9

// Leaderboard ranks managers by one metric over the regular season. Managers with
// nothing to measure (no games, no close games, no judged season) are left out.
// Rows are sorted best first; equal values share a rank and are ordered by name.
func Leaderboard(managers []ManagerHistory, o LeaderboardOptions) ([]LeaderboardRow, error) {
	var rows []LeaderboardRow
	switch o.Metric {
	case "ppg", "win_pct", "points_left_on_table":
		rows = seasonTotalRows(managers, o)
	case "best_season_pf":
		rows = bestSeasonRows(managers, o)
	case "luck":
		rows = luckRows(managers, o)
	case "bottom_half_finishes":
		rows = bottomHalfRows(managers, o)
	case "close_game_win_pct":
		rows = closeGameRows(managers, o)
	default:
		return nil, fmt.Errorf("unknown metric %q: use one of %s", o.Metric, strings.Join(Metrics, ", "))
	}
	rankRows(rows, o.Metric)
	return rows, nil
}

// RoundValue rounds a metric value to the precision tools show it at:
// percentages to 3 dp, points to 2 dp (luck and counts are already whole).
// Ranking uses the same precision, so values that read the same share a rank.
func RoundValue(metric string, v float64) float64 {
	p := 100.0
	if metric == "win_pct" || metric == "close_game_win_pct" {
		p = 1000.0
	}
	return math.Round(v*p) / p
}

// seasonTotalRows sums each manager's in-range seasons for ppg, win_pct and points_left_on_table.
func seasonTotalRows(managers []ManagerHistory, o LeaderboardOptions) []LeaderboardRow {
	var rows []LeaderboardRow
	for _, m := range managers {
		r := LeaderboardRow{ManagerID: m.ManagerID, Name: m.Name}
		var pf, left float64
		for _, s := range m.Seasons {
			if !o.inRange(s.Season) || s.games() == 0 {
				continue
			}
			r.Wins += s.Wins
			r.Losses += s.Losses
			r.Ties += s.Ties
			r.Games += s.games()
			r.SeasonsCounted++
			pf += s.PF
			left += s.OptimalPF - s.PF
		}
		if r.Games == 0 {
			continue
		}
		switch o.Metric {
		case "ppg":
			r.Value = pf / float64(r.Games)
		case "win_pct":
			r.Value = winPct(r.Wins, r.Ties, r.Games)
		case "points_left_on_table":
			r.TotalPointsLeft = left
			r.Value = left / float64(r.Games)
		}
		rows = append(rows, r)
	}
	return rows
}

// bestSeasonRows gives each manager one row: their highest-PF in-range season,
// the earliest one when seasons tie.
func bestSeasonRows(managers []ManagerHistory, o LeaderboardOptions) []LeaderboardRow {
	var rows []LeaderboardRow
	for _, m := range managers {
		var best *ManagerSeason
		counted := 0
		for i := range m.Seasons {
			s := &m.Seasons[i]
			if !o.inRange(s.Season) || s.games() == 0 {
				continue
			}
			counted++
			if best == nil || s.PF > best.PF || (s.PF == best.PF && s.Season < best.Season) {
				best = s
			}
		}
		if best == nil {
			continue
		}
		rows = append(rows, LeaderboardRow{
			ManagerID: m.ManagerID, Name: m.Name, Value: best.PF,
			Wins: best.Wins, Losses: best.Losses, Ties: best.Ties, Games: best.games(),
			Season: best.Season, SeasonsCounted: counted,
		})
	}
	return rows
}

// seasonEntry is one manager's season, kept with its manager for per-season comparisons.
type seasonEntry struct {
	manager int // index into managers
	season  ManagerSeason
}

// seasonsByYear groups the in-range seasons of every manager by year.
func seasonsByYear(managers []ManagerHistory, o LeaderboardOptions) map[int][]seasonEntry {
	byYear := make(map[int][]seasonEntry)
	for i, m := range managers {
		for _, s := range m.Seasons {
			if o.inRange(s.Season) {
				byYear[s.Season] = append(byYear[s.Season], seasonEntry{manager: i, season: s})
			}
		}
	}
	return byYear
}

// luckRows sums PF rank minus regular-season rank over the seasons that have standings.
// PF rank 1 is the most PF; equal PF shares the better rank.
func luckRows(managers []ManagerHistory, o LeaderboardOptions) []LeaderboardRow {
	luck := make([]int, len(managers))
	counted := make([]int, len(managers))
	for _, entries := range seasonsByYear(managers, o) {
		ranked := slices.DeleteFunc(slices.Clone(entries), func(e seasonEntry) bool {
			return e.season.RegularSeasonRank == nil
		})
		for _, e := range ranked {
			pfRank := 1
			for _, other := range ranked {
				if other.season.PF > e.season.PF+valueTolerance {
					pfRank++
				}
			}
			luck[e.manager] += pfRank - *e.season.RegularSeasonRank
			counted[e.manager]++
		}
	}
	var rows []LeaderboardRow
	for i, m := range managers {
		if counted[i] == 0 {
			continue
		}
		rows = append(rows, LeaderboardRow{ManagerID: m.ManagerID, Name: m.Name,
			Value: float64(luck[i]), SeasonsCounted: counted[i]})
	}
	return rows
}

// bottomHalfRows counts completed seasons finishing below the top ceil(teams/2),
// where teams is the number of managers with that season. In an odd-sized league
// the middle finisher is not bottom half.
func bottomHalfRows(managers []ManagerHistory, o LeaderboardOptions) []LeaderboardRow {
	bottom := make([]int, len(managers))
	counted := make([]int, len(managers))
	for _, entries := range seasonsByYear(managers, o) {
		topHalf := (len(entries) + 1) / 2
		for _, e := range entries {
			if e.season.FinalStanding == nil {
				continue
			}
			counted[e.manager]++
			if *e.season.FinalStanding > topHalf {
				bottom[e.manager]++
			}
		}
	}
	var rows []LeaderboardRow
	for i, m := range managers {
		if counted[i] == 0 {
			continue
		}
		rows = append(rows, LeaderboardRow{ManagerID: m.ManagerID, Name: m.Name,
			Value: float64(bottom[i]), SeasonsCounted: counted[i]})
	}
	return rows
}

// closeGameRows records each manager's completed regular-season games with
// |PF-PA| < CloseMargin. A tie (margin 0) is close and counts as half a win.
func closeGameRows(managers []ManagerHistory, o LeaderboardOptions) []LeaderboardRow {
	var rows []LeaderboardRow
	for _, m := range managers {
		r := LeaderboardRow{ManagerID: m.ManagerID, Name: m.Name}
		seasons := make(map[int]bool)
		for _, g := range m.Games {
			if !isCompleted(g.Result) || !inScope(g.GameType, "regular") || !o.inRange(g.Season) ||
				!isClose(g.PF, g.PA, o.CloseMargin) {
				continue
			}
			switch g.Result {
			case "W":
				r.Wins++
			case "L":
				r.Losses++
			case "T":
				r.Ties++
			}
			r.Games++
			seasons[g.Season] = true
		}
		if r.Games == 0 {
			continue
		}
		r.Value = winPct(r.Wins, r.Ties, r.Games)
		r.SeasonsCounted = len(seasons)
		rows = append(rows, r)
	}
	return rows
}

func winPct(wins, ties, games int) float64 {
	return (float64(wins) + 0.5*float64(ties)) / float64(games)
}

// rankRows sorts rows best first and assigns competition ranks (1, 1, 3),
// comparing values at the precision RoundValue shows them.
func rankRows(rows []LeaderboardRow, metric string) {
	ascending := LowerIsBetter(metric)
	shown := func(r LeaderboardRow) float64 { return RoundValue(metric, r.Value) }
	slices.SortStableFunc(rows, func(a, b LeaderboardRow) int {
		if av, bv := shown(a), shown(b); math.Abs(av-bv) > valueTolerance {
			if ascending {
				return cmp.Compare(av, bv)
			}
			return cmp.Compare(bv, av)
		}
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.ManagerID, b.ManagerID)
	})
	for i := range rows {
		if i > 0 && math.Abs(shown(rows[i])-shown(rows[i-1])) <= valueTolerance {
			rows[i].Rank = rows[i-1].Rank
		} else {
			rows[i].Rank = i + 1
		}
	}
}
