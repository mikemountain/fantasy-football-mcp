package mcpserver

import (
	"context"

	"ffmcp/internal/analytics"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const getLeaderboardDescription = `Answers "who is best (or worst) at X across the league?": ranks every manager by one metric
over the regular season (completed games only; PENDING and bye weeks never count).
Metrics: ppg (points per game, high first), best_season_pf (each manager's best single-season points for,
with the season, high first), win_pct (ties count half, high first), luck (sum over seasons of PF rank minus
regular-season finish rank; positive = finished better than their scoring deserved, luckiest first),
points_left_on_table (optimal lineup points minus actual, fewest first), bottom_half_finishes (completed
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
	Rank           int     `json:"rank" jsonschema:"equal values share a rank (1, 1, 3)"`
	ManagerID      string  `json:"manager_id"`
	Manager        string  `json:"manager"`
	Value          float64 `json:"value" jsonschema:"the metric: points 2 decimals, percentages 3 decimals, luck and counts whole numbers"`
	Wins           int     `json:"wins,omitempty"`
	Losses         int     `json:"losses,omitempty"`
	Ties           int     `json:"ties,omitempty"`
	Games          int     `json:"games,omitempty"`
	Season         int     `json:"season,omitempty" jsonschema:"best_season_pf: the season the value comes from"`
	SeasonsCounted int     `json:"seasons_counted,omitempty" jsonschema:"seasons that contributed to the value"`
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

// registerGetLeaderboard registers get_leaderboard. Not implemented yet ([red]).
func registerGetLeaderboard(s *mcp.Server, repo *analytics.Repository) {
	_ = repo
	mcp.AddTool(s, &mcp.Tool{Name: "get_leaderboard", Description: getLeaderboardDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in getLeaderboardInput) (*mcp.CallToolResult, getLeaderboardOutput, error) {
			return nil, getLeaderboardOutput{Rows: []leaderboardRow{}}, nil
		})
}
