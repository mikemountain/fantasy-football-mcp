package mcpserver

import (
	"context"
	"time"

	"ffmcp/internal/analytics"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const getDraftReportDescription = `Answers draft questions across the league's drafts: "which player has been drafted by the most
managers?" and "who has the most hits after round 8?".
A pick's value is the player's regular-season points that season on ANY league roster, so a pick is judged
on the player, not on later trades or drops. Weeks a player spent unrostered are not in the data, so his
points are missing for those weeks. Ranks compare drafted players only.
Reports:
- most_drafted: one row per player with distinct managers who drafted him, times drafted, seasons and who
  drafted him; most managers first, then most times, then name.
- late_hits: one row per manager with picks in rounds after after_round (default 8), how many finished in
  the top hit_rank at their position among that season's drafted players (default hit_rank = teams in that
  draft, an RB1/WR1/QB1-level season), the hit rate and the hits; most hits first, then hit rate, then name.
  A player who scored no points is never a hit.
season_from/season_to are inclusive (default every season). position (QB, RB, WR, TE, K, DEF) limits the
picks counted. Keepers are left out unless include_keepers is true (default false). limit defaults to 10
(max 100); truncated and total say when rows were cut. Main league only: the 2020 supplemental league is
excluded.
Example: "Which manager has the most hits after round 8?" -> get_draft_report(report: "late_hits", after_round: 8).`

type getDraftReportInput struct {
	Report         string `json:"report" jsonschema:"one of most_drafted, late_hits"`
	SeasonFrom     *int   `json:"season_from,omitempty" jsonschema:"first season to include, e.g. 2021"`
	SeasonTo       *int   `json:"season_to,omitempty" jsonschema:"last season to include"`
	Position       string `json:"position,omitempty" jsonschema:"only picks at this position: QB, RB, WR, TE, K or DEF"`
	IncludeKeepers bool   `json:"include_keepers,omitempty" jsonschema:"count keeper picks too; default false"`
	AfterRound     *int   `json:"after_round,omitempty" jsonschema:"late_hits: late picks are in rounds after this one; default 8"`
	HitRank        *int   `json:"hit_rank,omitempty" jsonschema:"late_hits: a hit finishes in the top hit_rank at its position; default the number of teams"`
	Limit          *int   `json:"limit,omitempty" jsonschema:"rows to return, 1 to 100; default 10"`
}

type draftReportFilters struct {
	SeasonFrom     *int   `json:"season_from,omitempty"`
	SeasonTo       *int   `json:"season_to,omitempty"`
	Position       string `json:"position,omitempty"`
	IncludeKeepers bool   `json:"include_keepers"`
	AfterRound     *int   `json:"after_round,omitempty" jsonschema:"late_hits only"`
	HitRank        *int   `json:"hit_rank,omitempty" jsonschema:"late_hits only; absent when it is the number of teams in each draft"`
	Limit          int    `json:"limit"`
}

type mostDraftedRow struct {
	PlayerID  string   `json:"player_id"`
	Player    string   `json:"player"`
	Position  string   `json:"position"`
	Managers  int      `json:"managers" jsonschema:"distinct managers who drafted him"`
	Times     int      `json:"times_drafted"`
	Seasons   []int    `json:"seasons" jsonschema:"seasons he was drafted, ascending"`
	DraftedBy []string `json:"drafted_by" jsonschema:"the manager of each pick, in season order"`
}

type draftHitRow struct {
	Season     int     `json:"season"`
	Round      int     `json:"round"`
	PickNo     int     `json:"pick_no"`
	PlayerID   string  `json:"player_id"`
	Player     string  `json:"player"`
	Position   string  `json:"position"`
	Points     float64 `json:"points" jsonschema:"regular-season points that season on any league roster"`
	FinishRank int     `json:"finish_rank" jsonschema:"1 = most points among drafted players at the position that season"`
}

type lateHitsRow struct {
	ManagerID string        `json:"manager_id"`
	Manager   string        `json:"manager"`
	LatePicks int           `json:"late_picks"`
	Hits      int           `json:"hits"`
	HitRate   float64       `json:"hit_rate" jsonschema:"hits / late_picks, 3 decimals"`
	HitList   []draftHitRow `json:"hit_list"`
}

type getDraftReportOutput struct {
	Report      string             `json:"report"`
	Filters     draftReportFilters `json:"filters" jsonschema:"the filters applied, defaults included"`
	MostDrafted []mostDraftedRow   `json:"most_drafted,omitempty" jsonschema:"report most_drafted"`
	LateHits    []lateHitsRow      `json:"late_hits,omitempty" jsonschema:"report late_hits"`
	Total       int                `json:"total" jsonschema:"rows before limit"`
	Truncated   bool               `json:"truncated" jsonschema:"true when rows were cut to limit"`
	Note        string             `json:"note,omitempty"`
}

// registerGetDraftReport registers get_draft_report. Not implemented yet ([red]).
func registerGetDraftReport(s *mcp.Server, repo *analytics.Repository, timeout time.Duration) {
	mcp.AddTool(s, &mcp.Tool{Name: "get_draft_report", Description: getDraftReportDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in getDraftReportInput) (*mcp.CallToolResult, getDraftReportOutput, error) {
			return nil, getDraftReportOutput{Report: in.Report}, nil
		})
}
