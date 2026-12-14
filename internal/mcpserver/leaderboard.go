package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"ffmcp/internal/analytics"
	"ffmcp/internal/stats"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const getLeaderboardDescription = `Answers "who is best (or worst) at X across the league?": ranks every manager by one metric
over the regular season (completed games only; PENDING and bye weeks never count).
Metrics: ppg (points per game, high first), best_season_pf (each manager's best single-season points for,
with the season, high first), win_pct (ties count half, high first), luck (sum over seasons of PF rank minus
regular-season finish rank; positive = finished better than their scoring deserved, luckiest first),
points_left_on_table (optimal lineup points minus actual per completed game, fewest first;
rows also give total_points_left), bottom_half_finishes (completed
seasons finishing below the top ceil(teams/2), fewest first), close_game_win_pct (games with |margin| <
close_margin, ties count as close and as half a win, high first).
season_from/season_to are inclusive (default all seasons). limit defaults to 10 (max 100); close_margin
defaults to 5.0. Equal values share a rank. truncated and total_managers say when rows were cut.
Example: "Who scores the most points per game?" -> get_leaderboard(metric: "ppg").`

type getLeaderboardInput struct {
	Metric      string   `json:"metric" jsonschema:"one of ppg, best_season_pf, win_pct, luck, points_left_on_table, bottom_half_finishes, close_game_win_pct"`
	SeasonFrom  *int     `json:"season_from,omitempty" jsonschema:"first season to include, e.g. 2026"`
	SeasonTo    *int     `json:"season_to,omitempty" jsonschema:"last season to include"`
	Limit       *int     `json:"limit,omitempty" jsonschema:"rows to return, 1 to 100; default 10"`
	CloseMargin *float64 `json:"close_margin,omitempty" jsonschema:"close_game_win_pct only: a game is close when |margin| is below this; default 5"`
}

type leaderboardFilters struct {
	SeasonFrom  *int     `json:"season_from,omitempty"`
	SeasonTo    *int     `json:"season_to,omitempty"`
	Limit       int      `json:"limit"`
	CloseMargin *float64 `json:"close_margin,omitempty" jsonschema:"set for close_game_win_pct only"`
}

type leaderboardRow struct {
	Rank            int      `json:"rank" jsonschema:"equal values share a rank (1, 1, 3)"`
	ManagerID       string   `json:"manager_id"`
	Manager         string   `json:"manager"`
	Value           float64  `json:"value" jsonschema:"the metric: points 2 decimals, percentages 3 decimals, luck and counts whole numbers"`
	Wins            int      `json:"wins,omitempty"`
	Losses          int      `json:"losses,omitempty"`
	Ties            int      `json:"ties,omitempty"`
	Games           int      `json:"games,omitempty"`
	Season          int      `json:"season,omitempty" jsonschema:"best_season_pf: the season the value comes from"`
	SeasonsCounted  int      `json:"seasons_counted,omitempty" jsonschema:"seasons that contributed to the value"`
	TotalPointsLeft *float64 `json:"total_points_left,omitempty" jsonschema:"points_left_on_table only: optimal minus actual over all counted games, 2 decimals"`
}

type getLeaderboardOutput struct {
	Metric        string             `json:"metric"`
	Order         string             `json:"order" jsonschema:"desc when higher is better, asc when lower is better"`
	ValueMeaning  string             `json:"value_meaning"`
	Filters       leaderboardFilters `json:"filters" jsonschema:"the filters applied, defaults included"`
	Rows          []leaderboardRow   `json:"rows" jsonschema:"ranked managers, best first, at most limit"`
	TotalManagers int                `json:"total_managers" jsonschema:"how many managers had a value before limit"`
	Truncated     bool               `json:"truncated" jsonschema:"true when rows was cut to limit"`
	Note          string             `json:"note,omitempty"`
}

const (
	defaultLeaderboardLimit = 10
	maxLeaderboardLimit     = 100
	defaultCloseMargin      = 5.0
)

// valueMeanings explains each metric's value in one line for the output.
var valueMeanings = map[string]string{
	"ppg":                  "regular-season points for per completed game",
	"best_season_pf":       "the manager's highest regular-season points for in one season (see season)",
	"win_pct":              "(wins + 0.5 x ties) / games, regular season",
	"luck":                 "sum over seasons of PF rank minus regular-season finish rank; positive = finished better than their scoring",
	"points_left_on_table": "optimal lineup points minus points scored, per completed game, regular season (see total_points_left and games); lower is better",
	"bottom_half_finishes": "completed seasons with a final standing below the top ceil(teams/2); lower is better",
	"close_game_win_pct":   "(wins + 0.5 x ties) / games in games decided by less than close_margin points",
}

func registerGetLeaderboard(s *mcp.Server, repo *analytics.Repository, timeout time.Duration) {
	mcp.AddTool(s, &mcp.Tool{Name: "get_leaderboard", Description: getLeaderboardDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in getLeaderboardInput) (*mcp.CallToolResult, getLeaderboardOutput, error) {
			opts, limit, errRes := leaderboardOptionsFromInput(in)
			if errRes != nil {
				return errRes, getLeaderboardOutput{}, nil
			}

			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			histories, err := loadManagerHistories(ctx, repo, opts.Metric == "close_game_win_pct")
			if err != nil {
				return nil, getLeaderboardOutput{}, fmt.Errorf("get_leaderboard: %w", err)
			}
			rows, err := stats.Leaderboard(histories, opts)
			if err != nil {
				return nil, getLeaderboardOutput{}, fmt.Errorf("get_leaderboard: %w", err)
			}

			out := getLeaderboardOutput{
				Metric:       opts.Metric,
				Order:        "desc",
				ValueMeaning: valueMeanings[opts.Metric],
				Filters: leaderboardFilters{
					SeasonFrom: in.SeasonFrom, SeasonTo: in.SeasonTo, Limit: limit,
				},
				TotalManagers: len(rows),
				Rows:          make([]leaderboardRow, 0, min(len(rows), limit)),
			}
			if stats.LowerIsBetter(opts.Metric) {
				out.Order = "asc"
			}
			if opts.Metric == "close_game_win_pct" {
				margin := opts.CloseMargin
				out.Filters.CloseMargin = &margin
			}
			switch {
			case len(rows) == 0:
				out.Note = "no manager has a value for this metric in the selected seasons; check season_from/season_to"
			case len(rows) > limit:
				out.Truncated = true
				out.Note = fmt.Sprintf("showing the top %d of %d managers; raise limit (max %d) to see more",
					limit, len(rows), maxLeaderboardLimit)
				rows = rows[:limit]
			}
			for _, r := range rows {
				row := leaderboardRow{
					Rank: r.Rank, ManagerID: r.ManagerID, Manager: r.Name,
					Value: roundLeaderboardValue(opts.Metric, r.Value),
					Wins:  r.Wins, Losses: r.Losses, Ties: r.Ties, Games: r.Games,
					Season: r.Season, SeasonsCounted: r.SeasonsCounted,
				}
				if opts.Metric == "points_left_on_table" {
					left := round(r.TotalPointsLeft, 2)
					row.TotalPointsLeft = &left
				}
				out.Rows = append(out.Rows, row)
			}
			return nil, out, nil
		})
}

// leaderboardOptionsFromInput validates the input and fills in defaults.
func leaderboardOptionsFromInput(in getLeaderboardInput) (stats.LeaderboardOptions, int, *mcp.CallToolResult) {
	var o stats.LeaderboardOptions
	metrics := strings.Join(stats.Metrics, ", ")
	o.Metric = strings.ToLower(strings.TrimSpace(in.Metric))
	if o.Metric == "" {
		return o, 0, toolError("metric is required: use one of " + metrics)
	}
	if !slices.Contains(stats.Metrics, o.Metric) {
		return o, 0, toolError(fmt.Sprintf("metric %q is not valid: use one of %s", in.Metric, metrics))
	}

	limit := defaultLeaderboardLimit
	if in.Limit != nil {
		if *in.Limit < 1 || *in.Limit > maxLeaderboardLimit {
			return o, 0, toolError(fmt.Sprintf("limit must be between 1 and %d, got %d; omit it for the default of %d",
				maxLeaderboardLimit, *in.Limit, defaultLeaderboardLimit))
		}
		limit = *in.Limit
	}

	o.CloseMargin = defaultCloseMargin
	if in.CloseMargin != nil {
		if *in.CloseMargin <= 0 {
			return o, 0, toolError(fmt.Sprintf("close_margin must be greater than 0, got %v; omit it for the default of 5",
				*in.CloseMargin))
		}
		o.CloseMargin = *in.CloseMargin
	}

	if in.SeasonFrom != nil {
		o.SeasonFrom = *in.SeasonFrom
	}
	if in.SeasonTo != nil {
		o.SeasonTo = *in.SeasonTo
	}
	if in.SeasonFrom != nil && in.SeasonTo != nil && *in.SeasonFrom > *in.SeasonTo {
		return o, 0, toolError(fmt.Sprintf("season_from (%d) is after season_to (%d): swap them or omit one",
			*in.SeasonFrom, *in.SeasonTo))
	}
	return o, limit, nil
}

// loadManagerHistories loads every manager's main-league regular seasons, and their
// games when withGames is set (only close_game_win_pct needs them).
func loadManagerHistories(ctx context.Context, repo *analytics.Repository, withGames bool) ([]stats.ManagerHistory, error) {
	managers, err := repo.ListManagers(ctx)
	if err != nil {
		return nil, err
	}
	histories := make([]stats.ManagerHistory, 0, len(managers))
	for _, m := range managers {
		career, err := repo.GetManagerCareerStats(ctx, analytics.ManagerCareerStatsOptions{
			Manager: m.ManagerID, GameScope: analytics.GameScopeRegular,
		})
		if err != nil {
			return nil, err
		}
		h := stats.ManagerHistory{ManagerID: m.ManagerID, Name: m.CanonicalName}
		for _, s := range career.Seasons {
			if s.IsSupplemental {
				continue
			}
			h.Seasons = append(h.Seasons, stats.ManagerSeason{
				Season: s.Season, Wins: s.Wins, Losses: s.Losses, Ties: s.Ties,
				PF: s.EffectivePoints, OptimalPF: s.OptimalPoints,
				RegularSeasonRank: s.RegularSeasonRank, FinalStanding: s.FinalStanding,
			})
		}
		if withGames {
			games, err := repo.ListManagerGames(ctx, m.ManagerID)
			if err != nil {
				return nil, err
			}
			h.Games = toStatsGames(games)
		}
		histories = append(histories, h)
	}
	return histories, nil
}

// roundLeaderboardValue rounds percentages to 3 dp and points to 2 dp; luck and counts are whole.
func roundLeaderboardValue(metric string, v float64) float64 {
	switch metric {
	case "win_pct", "close_game_win_pct":
		return round(v, 3)
	default:
		return round(v, 2)
	}
}
