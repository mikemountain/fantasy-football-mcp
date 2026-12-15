package mcpserver

import (
	"context"
	"time"

	"ffmcp/internal/analytics"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxWaiverRows caps the managers and claims lists (AGENTS.md: lists default to 25).
const maxWaiverRows = 25

const getWaiverActivityDescription = `Answers "who spends the most FAAB?", "who loses the most waiver claims?" and "who overpays on waivers?".
One row per manager: waiver bids placed, waivers won and lost (a failed claim counts as lost), FAAB spent
(sum of winning bids), contested wins and total overbid. Rows are sorted by bids placed, then FAAB spent,
then name; every manager with a roster in the selected seasons is listed, with zeros if they never bid.
Free-agent adds are not waiver bids.
claims lists each won waiver with the winning bid, the runner-up (the highest losing bid on the same player
in the same season and week, never above the winning bid), the overbid (winning bid minus runner-up bid) and
the number of bidders. An uncontested claim has no runner-up and no overbid. Claims are in season and week
order. Each list holds at most 25 rows; managers_truncated and truncated say when more existed.
season is optional; by default every season is included. Main league only: the 2020 supplemental league is
excluded.
Example: "Who overpaid the most on waivers in 2025?" -> get_waiver_activity(season: 2025).`

type getWaiverActivityInput struct {
	Season *int `json:"season,omitempty" jsonschema:"only this season, e.g. 2025; omit for every season"`
}

type waiverManagerRow struct {
	ManagerID     string `json:"manager_id"`
	Manager       string `json:"manager"`
	BidsPlaced    int    `json:"bids_placed" jsonschema:"waiver bids placed: waivers_won + waivers_lost"`
	WaiversWon    int    `json:"waivers_won"`
	WaiversLost   int    `json:"waivers_lost" jsonschema:"failed waiver claims"`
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
	Bidders     int    `json:"bidders"`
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

// registerGetWaiverActivity registers get_waiver_activity. Not implemented yet ([red]).
func registerGetWaiverActivity(s *mcp.Server, repo *analytics.Repository, timeout time.Duration) {
	_, _ = repo, timeout
	mcp.AddTool(s, &mcp.Tool{Name: "get_waiver_activity", Description: getWaiverActivityDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in getWaiverActivityInput) (*mcp.CallToolResult, getWaiverActivityOutput, error) {
			return nil, getWaiverActivityOutput{Managers: []waiverManagerRow{}, Claims: []waiverClaimRow{}}, nil
		})
}
