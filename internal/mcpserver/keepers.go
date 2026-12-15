package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"ffmcp/internal/analytics"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxKeeperRows caps the keeper rows (AGENTS.md: lists default to 25).
const maxKeeperRows = 25

const getKeeperHistoryDescription = `Answers "who has kept a player?", "how often was a player kept?" and "how did a manager's keepers do?".
One row per keeper pick: season, manager, team, player, the draft round and pick the keeper used, and the
player's points for the roster that kept him that season (total and as a starter; playoff weeks count,
PENDING weeks never do) with weeks rostered and started. Rows are in season, round, pick order.
manager and player are optional filters; by default (both omitted) every keeper is listed. manager accepts a
name, Sleeper display name, username or manager_id. player accepts a player_id or a full or partial player
name, matched only against players who were kept; an ambiguous name is an error listing the candidates.
Main league only: the 2020 supplemental league is excluded. Lists hold at most 25 rows; truncated says when
more existed.
Example: "How many times has Sam Keeper been kept?" -> get_keeper_history(player: "Sam Keeper").`

type getKeeperHistoryInput struct {
	Manager string `json:"manager,omitempty" jsonschema:"only this manager's keepers: name, Sleeper display name, username or manager_id; omit for every manager"`
	Player  string `json:"player,omitempty" jsonschema:"only this kept player: player_id or full or partial name; omit for every player"`
}

type keeperRow struct {
	Season        int     `json:"season"`
	ManagerID     string  `json:"manager_id"`
	Manager       string  `json:"manager"`
	TeamName      string  `json:"team_name,omitempty"`
	PlayerID      string  `json:"player_id"`
	Player        string  `json:"player"`
	Position      string  `json:"position,omitempty"`
	Round         int     `json:"round" jsonschema:"the draft round the keeper used"`
	PickNo        int     `json:"pick_no" jsonschema:"overall pick number in that season's draft"`
	TotalPoints   float64 `json:"total_points" jsonschema:"the player's points for the keeping roster that season, playoffs included, 2 decimals"`
	StarterPoints float64 `json:"starter_points" jsonschema:"the part of total_points scored while in the starting lineup"`
	WeeksRostered int     `json:"weeks_rostered"`
	WeeksStarted  int     `json:"weeks_started"`
}

type getKeeperHistoryOutput struct {
	ManagerID    string      `json:"manager_id,omitempty" jsonschema:"the resolved manager filter, when given"`
	Manager      string      `json:"manager,omitempty"`
	PlayerID     string      `json:"player_id,omitempty" jsonschema:"the resolved player filter, when given"`
	Player       string      `json:"player,omitempty"`
	Keepers      []keeperRow `json:"keepers" jsonschema:"keeper picks in season, round, pick order, at most 25"`
	TotalKeepers int         `json:"total_keepers" jsonschema:"how many keeper picks match the filters"`
	Truncated    bool        `json:"truncated" jsonschema:"true when keepers was cut to 25"`
	Note         string      `json:"note,omitempty"`
}

// keptPlayer is a player who appears in at least one keeper row.
type keptPlayer struct {
	ID, Name string
}

func registerGetKeeperHistory(s *mcp.Server, repo *analytics.Repository, timeout time.Duration) {
	mcp.AddTool(s, &mcp.Tool{Name: "get_keeper_history", Description: getKeeperHistoryDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in getKeeperHistoryInput) (*mcp.CallToolResult, getKeeperHistoryOutput, error) {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			rows, err := repo.GetKeeperHistory(ctx, analytics.KeeperHistoryOptions{})
			if err != nil {
				return nil, getKeeperHistoryOutput{}, fmt.Errorf("get_keeper_history: %w", err)
			}

			var out getKeeperHistoryOutput
			if strings.TrimSpace(in.Manager) != "" {
				managers, err := repo.ListManagers(ctx)
				if err != nil {
					return nil, getKeeperHistoryOutput{}, fmt.Errorf("get_keeper_history: %w", err)
				}
				manager, errRes := resolveOneManager(managers, in.Manager, "manager")
				if errRes != nil {
					return errRes, getKeeperHistoryOutput{}, nil
				}
				out.ManagerID, out.Manager = manager.ManagerID, manager.Name
			}
			if strings.TrimSpace(in.Player) != "" {
				player, errRes := resolveKeptPlayer(rows, in.Player)
				if errRes != nil {
					return errRes, getKeeperHistoryOutput{}, nil
				}
				out.PlayerID, out.Player = player.ID, player.Name
			}

			matched := make([]keeperRow, 0, len(rows))
			for _, k := range rows {
				if out.ManagerID != "" && k.ManagerID != out.ManagerID {
					continue
				}
				if out.PlayerID != "" && k.PlayerID != out.PlayerID {
					continue
				}
				matched = append(matched, keeperRow{
					Season: k.Season, ManagerID: k.ManagerID, Manager: k.ManagerName, TeamName: k.TeamName,
					PlayerID: k.PlayerID, Player: k.PlayerName, Position: k.Position,
					Round: k.Round, PickNo: k.PickNo,
					TotalPoints: k.TotalPoints, StarterPoints: k.StarterPoints,
					WeeksRostered: k.WeeksRostered, WeeksStarted: k.WeeksStarted,
				})
			}

			out.TotalKeepers = len(matched)
			out.Keepers, out.Truncated = capList(matched, maxKeeperRows)
			switch {
			case out.Truncated:
				out.Note = fmt.Sprintf("keepers shows the first %d of %d keeper picks", maxKeeperRows, out.TotalKeepers)
			case len(matched) > 0:
			case out.ManagerID != "" && out.PlayerID != "":
				out.Note = fmt.Sprintf("%s never kept %s", out.Manager, out.Player)
			case out.ManagerID != "":
				out.Note = fmt.Sprintf("%s has never kept a player", out.Manager)
			default:
				out.Note = "no keeper picks are recorded"
			}
			return nil, out, nil
		})
}

// resolveKeptPlayer matches query against the players in rows: an exact player_id,
// else an exact name, else part of a name, ignoring case. It never guesses: no
// match or several matches is an IsError result naming the players to retry with.
func resolveKeptPlayer(rows []analytics.KeeperHistoryRow, query string) (keptPlayer, *mcp.CallToolResult) {
	query = strings.TrimSpace(query)
	var players []keptPlayer
	seen := map[string]bool{}
	for _, k := range rows {
		if !seen[k.PlayerID] {
			seen[k.PlayerID] = true
			players = append(players, keptPlayer{ID: k.PlayerID, Name: k.PlayerName})
		}
	}
	slices.SortFunc(players, func(a, b keptPlayer) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})

	matches := filterPlayers(players, func(p keptPlayer) bool { return strings.EqualFold(p.ID, query) })
	if len(matches) == 0 {
		matches = filterPlayers(players, func(p keptPlayer) bool { return strings.EqualFold(p.Name, query) })
	}
	if len(matches) == 0 {
		q := strings.ToLower(query)
		matches = filterPlayers(players, func(p keptPlayer) bool { return strings.Contains(strings.ToLower(p.Name), q) })
	}

	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		names := make([]string, 0, len(players))
		for _, p := range players {
			names = append(names, p.Name)
		}
		return keptPlayer{}, toolError(fmt.Sprintf("player: no kept player matches %q, so they were never kept or the name is misspelt. Players kept: %s. Retry with one of these names.",
			query, joinCapped(names)))
	default:
		candidates := make([]string, 0, len(matches))
		for _, p := range matches {
			candidates = append(candidates, fmt.Sprintf("%s (%s)", p.Name, p.ID))
		}
		return keptPlayer{}, toolError(fmt.Sprintf("player: %q matches several kept players: %s. Retry with a full name or player_id.",
			query, joinCapped(candidates)))
	}
}

func filterPlayers(players []keptPlayer, keep func(keptPlayer) bool) []keptPlayer {
	var out []keptPlayer
	for _, p := range players {
		if keep(p) {
			out = append(out, p)
		}
	}
	return out
}
