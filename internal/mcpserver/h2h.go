package mcpserver

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"ffmcp/internal/analytics"
	"ffmcp/internal/stats"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxH2HRows caps the opponent rows and the pairing's games_list (AGENTS.md: lists default to 25).
const maxH2HRows = 25

const getHeadToHeadDescription = `Answers "who does best against a manager?" and "what is A's record against B?".
Without opponent: one row per opponent the manager has played, each from that OPPONENT's side
(opponent_wins are the opponent's wins against the manager, opponent_point_diff is the opponent's points
minus the manager's), with the opponent's biggest win and biggest loss; sorted best-for-opponent first
(opponent_win_pct, then opponent_point_diff). With opponent: the pairing from the MANAGER's side: record,
win %, points for and against, point diff, biggest win and loss, and every game in play order.
scope: regular (default), playoffs (winners bracket) or all. Win % counts ties as half; PENDING and bye
weeks never count. manager and opponent accept names, Sleeper display names or usernames; an ambiguous
name is an error listing the candidates. Lists hold at most 25 entries; truncated says when more existed.
Example: "Who does best against Michael?" -> get_head_to_head(manager: "Michael").`

type getHeadToHeadInput struct {
	Manager  string `json:"manager" jsonschema:"the manager: name, Sleeper display name, username or manager_id"`
	Opponent string `json:"opponent,omitempty" jsonschema:"one opponent; omit to get a row for every opponent"`
	Scope    string `json:"scope,omitempty" jsonschema:"regular (default), playoffs (winners bracket) or all"`
}

// h2hGame is a biggest win or loss, from the side of the record it belongs to.
type h2hGame struct {
	Season        int     `json:"season"`
	Week          int     `json:"week"`
	GameType      string  `json:"game_type"`
	PointsFor     float64 `json:"points_for"`
	PointsAgainst float64 `json:"points_against"`
	Margin        float64 `json:"margin" jsonschema:"winning margin in points, 2 decimals"`
}

type h2hOpponentRow struct {
	OpponentID          string   `json:"opponent_id"`
	Opponent            string   `json:"opponent"`
	OpponentWins        int      `json:"opponent_wins" jsonschema:"games the opponent won against the manager"`
	OpponentLosses      int      `json:"opponent_losses"`
	OpponentTies        int      `json:"opponent_ties"`
	Games               int      `json:"games"`
	OpponentWinPct      float64  `json:"opponent_win_pct" jsonschema:"the opponent's (wins + 0.5 x ties) / games, 3 decimals"`
	OpponentPointDiff   float64  `json:"opponent_point_diff" jsonschema:"opponent's points minus the manager's, 2 decimals"`
	OpponentBiggestWin  *h2hGame `json:"opponent_biggest_win,omitempty" jsonschema:"absent when the opponent never won"`
	OpponentBiggestLoss *h2hGame `json:"opponent_biggest_loss,omitempty" jsonschema:"absent when the opponent never lost"`
}

type h2hPairingGame struct {
	Season   int     `json:"season"`
	Week     int     `json:"week"`
	GameType string  `json:"game_type"`
	Result   string  `json:"result" jsonschema:"W, L or T for the manager"`
	PF       float64 `json:"pf"`
	PA       float64 `json:"pa"`
}

type h2hPairing struct {
	OpponentID    string           `json:"opponent_id"`
	Opponent      string           `json:"opponent"`
	Wins          int              `json:"wins"`
	Losses        int              `json:"losses"`
	Ties          int              `json:"ties"`
	Games         int              `json:"games"`
	WinPct        float64          `json:"win_pct" jsonschema:"(wins + 0.5 x ties) / games, 3 decimals; 0 when there are no games"`
	PointsFor     float64          `json:"points_for"`
	PointsAgainst float64          `json:"points_against"`
	PointDiff     float64          `json:"point_diff" jsonschema:"points_for minus points_against, 2 decimals"`
	BiggestWin    *h2hGame         `json:"biggest_win,omitempty" jsonschema:"absent when the manager never won"`
	BiggestLoss   *h2hGame         `json:"biggest_loss,omitempty" jsonschema:"absent when the manager never lost"`
	GamesList     []h2hPairingGame `json:"games_list" jsonschema:"the games in play order, at most 25"`
	TotalGames    int              `json:"total_games"`
	Truncated     bool             `json:"truncated" jsonschema:"true when games_list was cut to 25"`
}

type getHeadToHeadOutput struct {
	ManagerID      string           `json:"manager_id"`
	Manager        string           `json:"manager"`
	Scope          string           `json:"scope"`
	Opponents      []h2hOpponentRow `json:"opponents,omitempty" jsonschema:"without opponent: one row per opponent, from the opponent's side, best for the opponent first"`
	TotalOpponents int              `json:"total_opponents" jsonschema:"how many opponents the manager has played in scope"`
	Truncated      bool             `json:"truncated" jsonschema:"true when opponents was cut to 25"`
	Pairing        *h2hPairing      `json:"pairing,omitempty" jsonschema:"with opponent: the pairing from the manager's side"`
	Note           string           `json:"note,omitempty"`
}

func registerGetHeadToHead(s *mcp.Server, repo *analytics.Repository, timeout time.Duration) {
	mcp.AddTool(s, &mcp.Tool{Name: "get_head_to_head", Description: getHeadToHeadDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in getHeadToHeadInput) (*mcp.CallToolResult, getHeadToHeadOutput, error) {
			if strings.TrimSpace(in.Manager) == "" {
				return toolError("manager is required: give a manager's name, Sleeper display name or username"), getHeadToHeadOutput{}, nil
			}
			scope := strings.ToLower(strings.TrimSpace(in.Scope))
			switch scope {
			case "":
				scope = "regular"
			case "regular", "playoffs", "all":
			default:
				return toolError(fmt.Sprintf("scope %q is not valid: use regular (default), playoffs or all", in.Scope)), getHeadToHeadOutput{}, nil
			}

			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			managers, err := repo.ListManagers(ctx)
			if err != nil {
				return nil, getHeadToHeadOutput{}, fmt.Errorf("get_head_to_head: %w", err)
			}
			manager, errRes := resolveOneManager(managers, in.Manager, "manager")
			if errRes != nil {
				return errRes, getHeadToHeadOutput{}, nil
			}
			var opponent managerRef
			if strings.TrimSpace(in.Opponent) != "" {
				if opponent, errRes = resolveOneManager(managers, in.Opponent, "opponent"); errRes != nil {
					return errRes, getHeadToHeadOutput{}, nil
				}
				if opponent.ManagerID == manager.ManagerID {
					return toolError(fmt.Sprintf("opponent %q is the same manager as manager %q (%s): omit opponent to see every opponent, or name someone else",
						in.Opponent, in.Manager, manager.Name)), getHeadToHeadOutput{}, nil
				}
			}

			rows, err := repo.ListManagerGames(ctx, manager.ManagerID)
			if err != nil {
				return nil, getHeadToHeadOutput{}, fmt.Errorf("get_head_to_head: %w", err)
			}
			// Splits keeps completed games (W, L, T) in scope, in play order.
			split := stats.Splits(toStatsGames(rows), stats.SplitFilter{Scope: scope, OpponentID: opponent.ManagerID})

			out := getHeadToHeadOutput{ManagerID: manager.ManagerID, Manager: manager.Name, Scope: scope}
			if opponent.ManagerID != "" {
				out.Pairing = pairingFor(opponent, split.Matched)
				if out.Pairing.Truncated {
					out.Note = fmt.Sprintf("games_list shows the first %d of %d games; the record and points cover all of them",
						maxH2HRows, out.Pairing.TotalGames)
				}
				return nil, out, nil
			}

			opponents := opponentRows(split.Matched)
			out.TotalOpponents = len(opponents)
			if len(opponents) > maxH2HRows {
				opponents = opponents[:maxH2HRows]
				out.Truncated = true
				out.Note = fmt.Sprintf("opponents shows the first %d of %d opponents", maxH2HRows, out.TotalOpponents)
			}
			out.Opponents = opponents
			return nil, out, nil
		})
}

// h2hTally is a record from the manager's side of a set of completed games.
type h2hTally struct {
	wins, losses, ties int
	pf, pa             float64
	bigWin, bigLoss    *stats.Game // the earliest game wins a tie on margin
}

func tallyGames(games []stats.Game) h2hTally {
	var t h2hTally
	for i := range games {
		g := &games[i]
		t.pf += g.PF
		t.pa += g.PA
		switch g.Result {
		case "W":
			t.wins++
			if t.bigWin == nil || g.PF-g.PA > t.bigWin.PF-t.bigWin.PA {
				t.bigWin = g
			}
		case "L":
			t.losses++
			if t.bigLoss == nil || g.PA-g.PF > t.bigLoss.PA-t.bigLoss.PF {
				t.bigLoss = g
			}
		case "T":
			t.ties++
		}
	}
	return t
}

func (t h2hTally) games() int { return t.wins + t.losses + t.ties }

// winPct counts ties as half a win; 0 when there are no games.
func winPct(wins, ties, games int) float64 {
	if games == 0 {
		return 0
	}
	return round((float64(wins)+0.5*float64(ties))/float64(games), 3)
}

// bigGame renders g from the manager's side, or from the opponent's when flip is set.
func bigGame(g *stats.Game, flip bool) *h2hGame {
	if g == nil {
		return nil
	}
	pf, pa := g.PF, g.PA
	if flip {
		pf, pa = pa, pf
	}
	return &h2hGame{
		Season: g.Season, Week: g.Week, GameType: g.GameType,
		PointsFor: pf, PointsAgainst: pa, Margin: round(math.Abs(pf-pa), 2),
	}
}

// pairingFor reports the manager's games against one opponent, from the manager's side.
func pairingFor(opponent managerRef, games []stats.Game) *h2hPairing {
	t := tallyGames(games)
	p := &h2hPairing{
		OpponentID: opponent.ManagerID, Opponent: opponent.Name,
		Wins: t.wins, Losses: t.losses, Ties: t.ties, Games: t.games(),
		WinPct:        winPct(t.wins, t.ties, t.games()),
		PointsFor:     round(t.pf, 2),
		PointsAgainst: round(t.pa, 2),
		PointDiff:     round(t.pf-t.pa, 2),
		BiggestWin:    bigGame(t.bigWin, false),
		BiggestLoss:   bigGame(t.bigLoss, false),
		TotalGames:    len(games),
	}
	shown, truncated := stats.Cap(games, maxH2HRows)
	p.Truncated = truncated
	p.GamesList = make([]h2hPairingGame, 0, len(shown))
	for _, g := range shown {
		p.GamesList = append(p.GamesList, h2hPairingGame{
			Season: g.Season, Week: g.Week, GameType: g.GameType, Result: g.Result, PF: g.PF, PA: g.PA,
		})
	}
	return p
}

// opponentRows groups the manager's games by opponent and reports each group from
// the opponent's side, best for the opponent first: win %, then point diff, then name.
func opponentRows(games []stats.Game) []h2hOpponentRow {
	var order []string
	byOpponent := map[string][]stats.Game{}
	names := map[string]string{}
	for _, g := range games {
		if _, seen := byOpponent[g.OpponentID]; !seen {
			order = append(order, g.OpponentID)
			names[g.OpponentID] = g.OpponentName
		}
		byOpponent[g.OpponentID] = append(byOpponent[g.OpponentID], g)
	}

	rows := make([]h2hOpponentRow, 0, len(order))
	for _, id := range order {
		t := tallyGames(byOpponent[id])
		// The opponent won what the manager lost, and the other way round.
		rows = append(rows, h2hOpponentRow{
			OpponentID: id, Opponent: names[id],
			OpponentWins: t.losses, OpponentLosses: t.wins, OpponentTies: t.ties, Games: t.games(),
			OpponentWinPct:      winPct(t.losses, t.ties, t.games()),
			OpponentPointDiff:   round(t.pa-t.pf, 2),
			OpponentBiggestWin:  bigGame(t.bigLoss, true),
			OpponentBiggestLoss: bigGame(t.bigWin, true),
		})
	}
	slices.SortStableFunc(rows, func(a, b h2hOpponentRow) int {
		if c := cmp.Compare(b.OpponentWinPct, a.OpponentWinPct); c != 0 {
			return c
		}
		if c := cmp.Compare(b.OpponentPointDiff, a.OpponentPointDiff); c != 0 {
			return c
		}
		return strings.Compare(a.Opponent, b.Opponent)
	})
	return rows
}
