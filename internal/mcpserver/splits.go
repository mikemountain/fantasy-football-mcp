package mcpserver

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"ffmcp/internal/analytics"
	"ffmcp/internal/stats"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxSplitGames caps games_list (AGENTS.md: lists default to 25).
const maxSplitGames = 25

const queryGameSplitsDescription = `Answers "how does a manager do when ...": their W-L-T record, win % (ties count half),
games, average points for and against, and the matching games, for one manager's completed games
(PENDING and bye weeks never count). Filters, all optional and combined with AND:
season_from/season_to (inclusive; default all seasons), scope (regular, playoffs = winners bracket,
or all; default regular), week, after_result (W or L: the result of the manager's previous game in
the same season), max_margin (close games: |margin| < max_margin, ties count), opponent.
manager and opponent accept names, Sleeper display names or usernames; an ambiguous name is an
error listing the candidates. games_list holds at most 25 games; truncated and total_matches say
when more matched.
Example: "What's Michael's record in the game after a loss?" -> query_game_splits(manager: "Michael", after_result: "L").`

type queryGameSplitsInput struct {
	Manager     string   `json:"manager" jsonschema:"the manager: name, Sleeper display name, username or manager_id"`
	SeasonFrom  *int     `json:"season_from,omitempty" jsonschema:"first season to include, e.g. 2023"`
	SeasonTo    *int     `json:"season_to,omitempty" jsonschema:"last season to include"`
	Scope       string   `json:"scope,omitempty" jsonschema:"regular (default), playoffs (winners bracket) or all"`
	Week        *int     `json:"week,omitempty" jsonschema:"only this week number (1 or more)"`
	AfterResult string   `json:"after_result,omitempty" jsonschema:"W or L: only games whose previous game in the same season had this result"`
	MaxMargin   *float64 `json:"max_margin,omitempty" jsonschema:"only close games, |margin| below this many points, e.g. 5"`
	Opponent    string   `json:"opponent,omitempty" jsonschema:"only games against this manager"`
}

type splitFilters struct {
	Scope       string   `json:"scope"`
	SeasonFrom  *int     `json:"season_from,omitempty"`
	SeasonTo    *int     `json:"season_to,omitempty"`
	Week        *int     `json:"week,omitempty"`
	AfterResult string   `json:"after_result,omitempty"`
	MaxMargin   *float64 `json:"max_margin,omitempty"`
	OpponentID  string   `json:"opponent_id,omitempty"`
	Opponent    string   `json:"opponent,omitempty"`
}

type splitGame struct {
	Season     int     `json:"season"`
	Week       int     `json:"week"`
	GameType   string  `json:"game_type"`
	OpponentID string  `json:"opponent_id"`
	Opponent   string  `json:"opponent"`
	Result     string  `json:"result"`
	PF         float64 `json:"pf"`
	PA         float64 `json:"pa"`
}

type queryGameSplitsOutput struct {
	ManagerID    string       `json:"manager_id"`
	Manager      string       `json:"manager"`
	Filters      splitFilters `json:"filters" jsonschema:"the filters applied, defaults included"`
	Wins         int          `json:"wins"`
	Losses       int          `json:"losses"`
	Ties         int          `json:"ties"`
	Games        int          `json:"games"`
	WinPct       float64      `json:"win_pct" jsonschema:"(wins + 0.5 x ties) / games, 3 decimals; 0 when there are no games"`
	AvgPF        float64      `json:"avg_pf" jsonschema:"average points for, 2 decimals"`
	AvgPA        float64      `json:"avg_pa" jsonschema:"average points against, 2 decimals"`
	GamesList    []splitGame  `json:"games_list" jsonschema:"the matching games in play order, at most 25"`
	TotalMatches int          `json:"total_matches" jsonschema:"how many games matched"`
	Truncated    bool         `json:"truncated" jsonschema:"true when games_list was cut to 25"`
	Note         string       `json:"note,omitempty"`
}

func registerQueryGameSplits(s *mcp.Server, repo *analytics.Repository, timeout time.Duration) {
	mcp.AddTool(s, &mcp.Tool{Name: "query_game_splits", Description: queryGameSplitsDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in queryGameSplitsInput) (*mcp.CallToolResult, queryGameSplitsOutput, error) {
			filter, errRes := splitFilterFromInput(in)
			if errRes != nil {
				return errRes, queryGameSplitsOutput{}, nil
			}

			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			managers, err := repo.ListManagers(ctx)
			if err != nil {
				return nil, queryGameSplitsOutput{}, fmt.Errorf("query_game_splits: %w", err)
			}
			manager, errRes := resolveOneManager(managers, in.Manager, "manager")
			if errRes != nil {
				return errRes, queryGameSplitsOutput{}, nil
			}
			var opponent managerRef
			if strings.TrimSpace(in.Opponent) != "" {
				if opponent, errRes = resolveOneManager(managers, in.Opponent, "opponent"); errRes != nil {
					return errRes, queryGameSplitsOutput{}, nil
				}
				if opponent.ManagerID == manager.ManagerID {
					return toolError(fmt.Sprintf("opponent %q is the same manager as manager %q (%s): omit opponent to see every game, or name someone else",
						in.Opponent, in.Manager, manager.Name)), queryGameSplitsOutput{}, nil
				}
				filter.OpponentID = opponent.ManagerID
			}

			rows, err := repo.ListManagerGames(ctx, manager.ManagerID)
			if err != nil {
				return nil, queryGameSplitsOutput{}, fmt.Errorf("query_game_splits: %w", err)
			}
			split := stats.Splits(toStatsGames(rows), filter)

			out := queryGameSplitsOutput{
				ManagerID: manager.ManagerID,
				Manager:   manager.Name,
				Filters: splitFilters{
					Scope: filter.Scope, SeasonFrom: in.SeasonFrom, SeasonTo: in.SeasonTo, Week: in.Week,
					AfterResult: filter.AfterResult, MaxMargin: in.MaxMargin,
					OpponentID: opponent.ManagerID, Opponent: opponent.Name,
				},
				Wins: split.Wins, Losses: split.Losses, Ties: split.Ties, Games: split.Games,
				WinPct:       round(split.WinPct, 3),
				AvgPF:        round(split.AvgPF, 2),
				AvgPA:        round(split.AvgPA, 2),
				TotalMatches: split.Games,
			}
			shown, truncated := stats.Cap(split.Matched, maxSplitGames)
			out.Truncated = truncated
			if truncated {
				out.Note = fmt.Sprintf("games_list shows the first %d of %d matching games; the record and averages cover all of them",
					maxSplitGames, split.Games)
			}
			out.GamesList = make([]splitGame, 0, len(shown))
			for _, g := range shown {
				out.GamesList = append(out.GamesList, splitGame{
					Season: g.Season, Week: g.Week, GameType: g.GameType,
					OpponentID: g.OpponentID, Opponent: g.OpponentName,
					Result: g.Result, PF: g.PF, PA: g.PA,
				})
			}
			return nil, out, nil
		})
}

// splitFilterFromInput validates everything except the names, which need the database.
func splitFilterFromInput(in queryGameSplitsInput) (stats.SplitFilter, *mcp.CallToolResult) {
	var f stats.SplitFilter
	if strings.TrimSpace(in.Manager) == "" {
		return f, toolError("manager is required: give a manager's name, Sleeper display name or username")
	}

	f.Scope = strings.ToLower(strings.TrimSpace(in.Scope))
	switch f.Scope {
	case "":
		f.Scope = "regular"
	case "regular", "playoffs", "all":
	default:
		return f, toolError(fmt.Sprintf("scope %q is not valid: use regular (default), playoffs or all", in.Scope))
	}

	if in.Week != nil {
		if *in.Week < 1 {
			return f, toolError(fmt.Sprintf("week must be 1 or more, got %d; omit week to include every week", *in.Week))
		}
		f.Week = *in.Week
	}
	if in.SeasonFrom != nil {
		f.SeasonFrom = *in.SeasonFrom
	}
	if in.SeasonTo != nil {
		f.SeasonTo = *in.SeasonTo
	}
	if in.SeasonFrom != nil && in.SeasonTo != nil && *in.SeasonFrom > *in.SeasonTo {
		return f, toolError(fmt.Sprintf("season_from (%d) is after season_to (%d): swap them or omit one",
			*in.SeasonFrom, *in.SeasonTo))
	}

	f.AfterResult = strings.ToUpper(strings.TrimSpace(in.AfterResult))
	if f.AfterResult != "" && f.AfterResult != "W" && f.AfterResult != "L" {
		return f, toolError(fmt.Sprintf("after_result %q is not valid: use W (after a win) or L (after a loss)", in.AfterResult))
	}

	if in.MaxMargin != nil {
		if *in.MaxMargin <= 0 {
			return f, toolError(fmt.Sprintf("max_margin must be greater than 0, got %v; close games are usually max_margin 5", *in.MaxMargin))
		}
		f.MaxMargin = *in.MaxMargin
	}
	return f, nil
}

// resolveOneManager resolves a name the way resolve_manager does, but a tool that
// needs one manager treats no match and an ambiguous match as input errors.
func resolveOneManager(managers []analytics.ManagerInfo, query, field string) (managerRef, *mcp.CallToolResult) {
	query = strings.TrimSpace(query)
	matches := matchManagers(managers, query)
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return managerRef{}, toolError(fmt.Sprintf("%s: no manager matches %q. Managers: %s. Retry with one of these names.",
			field, query, joinCapped(managerNames(managers))))
	default:
		candidates := make([]string, 0, len(matches))
		for _, m := range matches {
			candidates = append(candidates, fmt.Sprintf("%s (%s)", m.Name, m.ManagerID))
		}
		return managerRef{}, toolError(fmt.Sprintf("%s: %q matches several managers: %s. Ask the user which one, then retry with that name.",
			field, query, joinCapped(candidates)))
	}
}

func toStatsGames(rows []analytics.ManagerGame) []stats.Game {
	games := make([]stats.Game, 0, len(rows))
	for _, r := range rows {
		games = append(games, stats.Game{
			Season: r.Season, Week: r.Week, GameType: r.GameType,
			OpponentID: r.OpponentID, OpponentName: r.OpponentName,
			Result: r.Result, PF: r.PointsFor, PA: r.PointsAgainst,
		})
	}
	return games
}

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}
