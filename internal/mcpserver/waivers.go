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

// maxWaiverRows caps the managers and claims lists (AGENTS.md: lists default to 25).
const maxWaiverRows = 25

const getWaiverActivityDescription = `Answers "who spends the most FAAB?", "who loses the most waiver claims?" and "who overpays on waivers?".
One row per manager: waiver bids placed, waivers won, waivers lost (failed claims that lost to another
owner), failed_other (claims that failed for another reason: roster full, over budget, a locked drop),
FAAB spent (sum of winning bids), contested wins and total overbid. Rows are sorted by bids placed, then
FAAB spent, then name; every manager with a roster in the selected seasons is listed, with zeros if they
never bid. Free-agent adds are not waiver bids.
claims lists each won waiver with the winning bid, the runner-up (the highest bid on the same player in the
same season and week that lost to another owner and is not above the winning bid), the overbid (winning bid
minus runner-up bid) and bidders (the winner plus the bids it beat). An uncontested claim has no runner-up
and no overbid. Claims are in season and week order. Each list holds at most 25 rows; managers_truncated and truncated say when more existed.
season is optional; by default every season is included. Main league only: the 2020 supplemental league is
excluded.
Example: "Who overpaid the most on waivers in 2025?" -> get_waiver_activity(season: 2025).`

type getWaiverActivityInput struct {
	Season *int `json:"season,omitempty" jsonschema:"only this season, e.g. 2025; omit for every season"`
}

type waiverManagerRow struct {
	ManagerID     string `json:"manager_id"`
	Manager       string `json:"manager"`
	BidsPlaced    int    `json:"bids_placed" jsonschema:"waiver bids placed: waivers_won + waivers_lost + failed_other"`
	WaiversWon    int    `json:"waivers_won"`
	WaiversLost   int    `json:"waivers_lost" jsonschema:"failed claims that lost to another owner (or have no failure reason)"`
	FailedOther   int    `json:"failed_other" jsonschema:"failed claims for another reason: roster full, over budget, a locked drop"`
	FAABSpent     int    `json:"faab_spent" jsonschema:"sum of winning bids"`
	ContestedWins int    `json:"contested_wins" jsonschema:"won waivers that had a runner-up"`
	OverbidTotal  int    `json:"overbid_total" jsonschema:"sum of overbids over contested wins"`
}

type waiverClaimRow struct {
	Season      int    `json:"season"`
	Week        int    `json:"week"`
	PlayerID    string `json:"player_id"`
	Player      string `json:"player"`
	ManagerID   string `json:"manager_id" jsonschema:"the winning manager"`
	Manager     string `json:"manager"`
	Bid         int    `json:"bid" jsonschema:"the winning bid"`
	RunnerUpID  string `json:"runner_up_id,omitempty"`
	RunnerUp    string `json:"runner_up,omitempty" jsonschema:"the highest losing bidder; absent when uncontested"`
	RunnerUpBid *int   `json:"runner_up_bid,omitempty"`
	Overbid     *int   `json:"overbid,omitempty" jsonschema:"bid minus runner_up_bid; absent when uncontested"`
	Bidders     int    `json:"bidders" jsonschema:"the winner plus the bids it beat"`
}

type getWaiverActivityOutput struct {
	Season            *int               `json:"season,omitempty" jsonschema:"the season filter, when given"`
	Managers          []waiverManagerRow `json:"managers" jsonschema:"one row per manager, at most 25"`
	TotalManagers     int                `json:"total_managers"`
	ManagersTruncated bool               `json:"managers_truncated" jsonschema:"true when managers was cut to 25"`
	Claims            []waiverClaimRow   `json:"claims" jsonschema:"won waivers in season and week order, at most 25"`
	TotalClaims       int                `json:"total_claims" jsonschema:"how many won waivers match"`
	Truncated         bool               `json:"truncated" jsonschema:"true when claims was cut to 25"`
	Note              string             `json:"note,omitempty"`
}

func registerGetWaiverActivity(s *mcp.Server, repo *analytics.Repository, timeout time.Duration) {
	mcp.AddTool(s, &mcp.Tool{Name: "get_waiver_activity", Description: getWaiverActivityDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in getWaiverActivityInput) (*mcp.CallToolResult, getWaiverActivityOutput, error) {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			seasons, err := repo.ListSeasons(ctx, analytics.ListSeasonsOptions{})
			if err != nil {
				return nil, getWaiverActivityOutput{}, fmt.Errorf("get_waiver_activity: %w", err)
			}
			selected, errRes := selectWaiverSeasons(seasons, in.Season)
			if errRes != nil {
				return errRes, getWaiverActivityOutput{}, nil
			}

			// Managers: everyone with a roster in the selected seasons.
			var managers []stats.ManagerRef
			seen := map[string]bool{}
			for _, season := range selected {
				standings, err := repo.GetSeasonStandings(ctx, analytics.SeasonStandingsOptions{LeagueID: season.LeagueID})
				if err != nil {
					return nil, getWaiverActivityOutput{}, fmt.Errorf("get_waiver_activity: %w", err)
				}
				for _, st := range standings.Standings {
					if st.ManagerID != "" && !seen[st.ManagerID] {
						seen[st.ManagerID] = true
						managers = append(managers, stats.ManagerRef{ManagerID: st.ManagerID, Name: st.CanonicalName})
					}
				}
			}

			// Every waiver bid, won or lost: TopBids holds them all when its limit is unbounded.
			faabSeason := 0
			if in.Season != nil {
				faabSeason = *in.Season
			}
			faab, err := repo.GetFAABStats(ctx, analytics.FAABStatsOptions{
				IncludeFailed: true, Season: faabSeason, TopBidsLimit: math.MaxInt,
			})
			if err != nil {
				return nil, getWaiverActivityOutput{}, fmt.Errorf("get_waiver_activity: %w", err)
			}
			bids := make([]stats.WaiverBid, 0, len(faab.TopBids))
			for _, b := range faab.TopBids {
				bids = append(bids, stats.WaiverBid{
					TransactionID: b.TransactionID, Season: b.Season, Week: b.Week,
					ManagerID: b.ManagerID, Manager: b.ManagerName,
					PlayerID: b.PlayerID, Player: b.PlayerName,
					Bid: b.WaiverBid, Won: b.Status == "complete", Notes: b.Notes,
				})
			}

			summary := stats.WaiverActivity(managers, bids)
			out := getWaiverActivityOutput{
				Season:        in.Season,
				TotalManagers: len(summary.Managers),
				TotalClaims:   len(summary.Claims),
			}
			managerRows := make([]waiverManagerRow, 0, len(summary.Managers))
			for _, m := range summary.Managers {
				managerRows = append(managerRows, waiverManagerRow{
					ManagerID: m.ManagerID, Manager: m.Name,
					BidsPlaced: m.BidsPlaced, WaiversWon: m.WaiversWon, WaiversLost: m.WaiversLost, FailedOther: m.FailedOther,
					FAABSpent: m.FAABSpent, ContestedWins: m.ContestedWins, OverbidTotal: m.OverbidTotal,
				})
			}
			claimRows := make([]waiverClaimRow, 0, len(summary.Claims))
			for _, c := range summary.Claims {
				claimRows = append(claimRows, waiverClaimRow{
					Season: c.Season, Week: c.Week, PlayerID: c.PlayerID, Player: c.Player,
					ManagerID: c.ManagerID, Manager: c.Manager, Bid: c.Bid,
					RunnerUpID: c.RunnerUpID, RunnerUp: c.RunnerUp, RunnerUpBid: c.RunnerUpBid,
					Overbid: c.Overbid, Bidders: c.Bidders,
				})
			}
			out.Managers, out.ManagersTruncated = capList(managerRows, maxWaiverRows)
			out.Claims, out.Truncated = capList(claimRows, maxWaiverRows)

			var notes []string
			if out.ManagersTruncated {
				notes = append(notes, fmt.Sprintf("managers shows the first %d of %d managers", maxWaiverRows, out.TotalManagers))
			}
			if out.Truncated {
				notes = append(notes, fmt.Sprintf("claims shows the first %d of %d won waivers", maxWaiverRows, out.TotalClaims))
			}
			if out.TotalClaims == 0 {
				notes = append(notes, "no waiver claims were won in the selected seasons")
			}
			out.Note = strings.Join(notes, "; ")
			return nil, out, nil
		})
}

// selectWaiverSeasons returns the main-league seasons to report: all of them, or
// the one asked for. A season the league never had is an IsError result listing
// the seasons to retry with.
func selectWaiverSeasons(seasons []analytics.SeasonSummary, season *int) ([]analytics.SeasonSummary, *mcp.CallToolResult) {
	if season == nil {
		return seasons, nil
	}
	names := make([]string, 0, len(seasons))
	for _, s := range seasons {
		if s.Season == *season {
			return []analytics.SeasonSummary{s}, nil
		}
		names = append(names, fmt.Sprint(s.Season))
	}
	return nil, toolError(fmt.Sprintf("season: the league has no season %d. Seasons: %s. Retry with one of these, or omit season for every season.",
		*season, joinCapped(names)))
}
