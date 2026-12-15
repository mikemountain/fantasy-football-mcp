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

const getDraftReportDescription = `Answers draft questions across the league's drafts: "which player has been drafted by the most
managers?", "who has the most hits after round 8?", "who gets the most out of their RB picks?" and "who
has the most draft regret?".
A pick's value is the player's regular-season points that season on ANY league roster, so a pick is judged
on the player, not on later trades or drops. Weeks a player spent unrostered are not in the data, so his
points are missing for those weeks. Ranks compare drafted players only.
Reports:
- most_drafted: one row per player with distinct managers who drafted him, times drafted, seasons and who
  drafted him; most managers first, then most times, then name.
- late_hits: one row per manager with picks in rounds after after_round (default 8), how many finished in
  the top hit_rank at their position among that season's drafted players, the hit rate and the hits; most
  hits first, then hit rate, then name. By default hit_rank is the weekly-starter line: teams x the
  league's starting slots at that position that season (FLEX not counted; at least 1 per team), so top 24
  RB/WR and top 12 QB/TE in a 12-team league with 2 RB and 2 WR slots. A player who scored no points is
  never a hit. K and DEF are left out by default (few are drafted, so nearly all would be hits); name one
  in position to include it.
- position_value: one row per position and manager with picks, total_delta and avg_delta. The k-th player
  drafted at a position in a season is expected to score what the k-th best finisher among that season's
  drafted players at the position scored; delta = actual - expected, so deltas sum to 0 per season and
  position. Sorted by position, then avg_delta high to low, then name. The full league has many rows: set
  position or raise limit.
- misses: one row per manager with picks, misses (picks outscored by a same-position player drafted later
  that season), miss_rate, total_regret (for each miss, the best such player's points minus the pick's),
  regret_per_pick and the biggest miss; most regret per pick first, then name.
season_from/season_to are inclusive (default every season). position (QB, RB, WR, TE, K, DEF) limits the
picks counted. Keepers are left out unless include_keepers is true (default false). limit defaults to 10
(max 100); truncated and total say when rows were cut. Main league only: the 2020 supplemental league is
excluded.
Example: "Which manager has the most hits after round 8?" -> get_draft_report(report: "late_hits", after_round: 8).
Example: "Who drafts RBs best for value?" -> get_draft_report(report: "position_value", position: "RB").
Example: "Who has the most draft regret?" -> get_draft_report(report: "misses").`

type getDraftReportInput struct {
	Report         string `json:"report" jsonschema:"one of most_drafted, late_hits, position_value, misses"`
	SeasonFrom     *int   `json:"season_from,omitempty" jsonschema:"first season to include, e.g. 2021"`
	SeasonTo       *int   `json:"season_to,omitempty" jsonschema:"last season to include"`
	Position       string `json:"position,omitempty" jsonschema:"only picks at this position: QB, RB, WR, TE, K or DEF"`
	IncludeKeepers bool   `json:"include_keepers,omitempty" jsonschema:"count keeper picks too; default false"`
	AfterRound     *int   `json:"after_round,omitempty" jsonschema:"late_hits: late picks are in rounds after this one; default 8"`
	HitRank        *int   `json:"hit_rank,omitempty" jsonschema:"late_hits: a hit finishes in the top hit_rank at its position; default teams x starting slots at the position"`
	Limit          *int   `json:"limit,omitempty" jsonschema:"rows to return, 1 to 100; default 10"`
}

type draftReportFilters struct {
	SeasonFrom     *int   `json:"season_from,omitempty"`
	SeasonTo       *int   `json:"season_to,omitempty"`
	Position       string `json:"position,omitempty"`
	IncludeKeepers bool   `json:"include_keepers"`
	AfterRound     *int   `json:"after_round,omitempty" jsonschema:"late_hits only"`
	HitRank        *int   `json:"hit_rank,omitempty" jsonschema:"late_hits only; absent when it is the weekly-starter line"`
	Limit          int    `json:"limit"`
	// ExcludedPositions lists positions left out by default (late_hits: K and DEF).
	ExcludedPositions []string `json:"excluded_positions,omitempty" jsonschema:"positions left out by default; name one in position to include it"`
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

type positionValueRow struct {
	Position   string  `json:"position"`
	ManagerID  string  `json:"manager_id"`
	Manager    string  `json:"manager"`
	Picks      int     `json:"picks"`
	TotalDelta float64 `json:"total_delta" jsonschema:"sum of actual minus expected points, 2 decimals"`
	AvgDelta   float64 `json:"avg_delta" jsonschema:"total_delta / picks, 2 decimals"`
}

type draftMissRow struct {
	Season       int     `json:"season"`
	Round        int     `json:"round"`
	PickNo       int     `json:"pick_no"`
	Player       string  `json:"player"`
	Position     string  `json:"position"`
	Points       float64 `json:"points"`
	BetterPlayer string  `json:"better_player" jsonschema:"the highest scorer at the position drafted later that season"`
	BetterPickNo int     `json:"better_pick_no"`
	BetterPoints float64 `json:"better_points"`
	Regret       float64 `json:"regret" jsonschema:"better_points - points"`
}

type missesRow struct {
	ManagerID     string        `json:"manager_id"`
	Manager       string        `json:"manager"`
	Picks         int           `json:"picks"`
	Misses        int           `json:"misses"`
	MissRate      float64       `json:"miss_rate" jsonschema:"misses / picks, 3 decimals"`
	TotalRegret   float64       `json:"total_regret"`
	RegretPerPick float64       `json:"regret_per_pick" jsonschema:"total_regret / picks, 2 decimals"`
	BiggestMiss   *draftMissRow `json:"biggest_miss,omitempty" jsonschema:"absent when the manager has no misses"`
}

type getDraftReportOutput struct {
	Report        string             `json:"report"`
	Filters       draftReportFilters `json:"filters" jsonschema:"the filters applied, defaults included"`
	MostDrafted   []mostDraftedRow   `json:"most_drafted,omitempty" jsonschema:"report most_drafted"`
	LateHits      []lateHitsRow      `json:"late_hits,omitempty" jsonschema:"report late_hits"`
	PositionValue []positionValueRow `json:"position_value,omitempty" jsonschema:"report position_value"`
	Misses        []missesRow        `json:"misses,omitempty" jsonschema:"report misses"`
	Total         int                `json:"total" jsonschema:"rows before limit"`
	Truncated     bool               `json:"truncated" jsonschema:"true when rows were cut to limit"`
	Note          string             `json:"note,omitempty"`
}

const (
	defaultDraftLimit      = 10
	maxDraftLimit          = 100
	defaultDraftAfterRound = 8
)

// draftReports are the valid values of report, in the order the description lists them.
var draftReports = []string{"most_drafted", "late_hits", "position_value", "misses"}

// draftPositions are the positions a pick can be filtered to.
var draftPositions = []string{"QB", "RB", "WR", "TE", "K", "DEF"}

// lateHitsExcludedPositions are left out of late_hits unless position names one:
// about 11 kickers and 5 defenses are drafted a season, so nearly every late one
// finishes inside the starter line.
var lateHitsExcludedPositions = []string{"K", "DEF"}

// noDraftPicksNote explains a report with no rows because no pick matched.
const noDraftPicksNote = "no draft picks match these filters; check season_from/season_to and position"

// roundSigned rounds like round but never returns -0, which a sum of deltas
// that cancel out can produce and JSON would show as "-0".
func roundSigned(v float64, places int) float64 {
	r := round(v, places)
	if r == 0 {
		return 0
	}
	return r
}

func registerGetDraftReport(s *mcp.Server, repo *analytics.Repository, timeout time.Duration) {
	mcp.AddTool(s, &mcp.Tool{Name: "get_draft_report", Description: getDraftReportDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in getDraftReportInput) (*mcp.CallToolResult, getDraftReportOutput, error) {
			report, filters, errRes := draftFiltersFromInput(in)
			if errRes != nil {
				return errRes, getDraftReportOutput{}, nil
			}

			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			values, err := repo.ListDraftPickValues(ctx)
			if err != nil {
				return nil, getDraftReportOutput{}, fmt.Errorf("get_draft_report: %w", err)
			}
			picks := selectDraftPicks(values, filters)

			out := getDraftReportOutput{Report: report, Filters: filters}
			switch report {
			case "most_drafted":
				players := stats.MostDrafted(picks)
				rows := make([]mostDraftedRow, 0, len(players))
				for _, p := range players {
					rows = append(rows, mostDraftedRow{
						PlayerID: p.PlayerID, Player: p.Player, Position: p.Position,
						Managers: p.Managers, Times: p.Times, Seasons: p.Seasons, DraftedBy: p.DraftedBy,
					})
				}
				out.Total = len(rows)
				out.MostDrafted, out.Truncated = capList(rows, filters.Limit)
			case "position_value":
				values := stats.PositionValue(picks)
				rows := make([]positionValueRow, 0, len(values))
				for _, v := range values {
					rows = append(rows, positionValueRow{
						Position: v.Position, ManagerID: v.ManagerID, Manager: v.Name, Picks: v.Picks,
						TotalDelta: roundSigned(v.Total, 2), AvgDelta: roundSigned(v.Avg, 2),
					})
				}
				out.Total = len(rows)
				out.PositionValue, out.Truncated = capList(rows, filters.Limit)
			case "misses":
				managers := stats.Misses(picks)
				rows := make([]missesRow, 0, len(managers))
				for _, m := range managers {
					row := missesRow{
						ManagerID: m.ManagerID, Manager: m.Name, Picks: m.Picks, Misses: m.Misses,
						MissRate: round(m.MissRate, 3), TotalRegret: round(m.TotalRegret, 2),
						RegretPerPick: round(m.RegretPerPick, 2),
					}
					if b := m.Biggest; b != nil {
						row.BiggestMiss = &draftMissRow{
							Season: b.Pick.Season, Round: b.Pick.Round, PickNo: b.Pick.PickNo,
							Player: b.Pick.Player, Position: b.Pick.Position, Points: round(b.Pick.Points, 2),
							BetterPlayer: b.Better.Player, BetterPickNo: b.Better.PickNo,
							BetterPoints: round(b.Better.Points, 2), Regret: round(b.Regret, 2),
						}
					}
					rows = append(rows, row)
				}
				out.Total = len(rows)
				out.Misses, out.Truncated = capList(rows, filters.Limit)
			case "late_hits":
				opts := stats.LateHitOptions{AfterRound: *filters.AfterRound}
				if filters.HitRank != nil {
					opts.HitRank = *filters.HitRank
				}
				managers := stats.LateHits(picks, opts)
				rows := make([]lateHitsRow, 0, len(managers))
				for _, m := range managers {
					row := lateHitsRow{
						ManagerID: m.ManagerID, Manager: m.Name,
						LatePicks: m.LatePicks, Hits: m.Hits, HitRate: round(m.HitRate, 3),
						HitList: make([]draftHitRow, 0, len(m.HitPicks)),
					}
					for _, h := range m.HitPicks {
						row.HitList = append(row.HitList, draftHitRow{
							Season: h.Season, Round: h.Round, PickNo: h.PickNo,
							PlayerID: h.PlayerID, Player: h.Player, Position: h.Position,
							Points: round(h.Points, 2), FinishRank: h.FinishRank,
						})
					}
					rows = append(rows, row)
				}
				out.Total = len(rows)
				out.LateHits, out.Truncated = capList(rows, filters.Limit)
				if out.Total == 0 {
					out.Note = noLateHitsNote(picks, *filters.AfterRound)
				}
			}
			if out.Total == 0 && out.Note == "" {
				out.Note = noDraftPicksNote
			}
			if out.Truncated {
				out.Note = fmt.Sprintf("showing the first %d of %d rows; raise limit (max %d) to see more",
					filters.Limit, out.Total, maxDraftLimit)
			}
			return nil, out, nil
		})
}

// draftFiltersFromInput validates the input and fills in defaults.
func draftFiltersFromInput(in getDraftReportInput) (string, draftReportFilters, *mcp.CallToolResult) {
	f := draftReportFilters{
		SeasonFrom: in.SeasonFrom, SeasonTo: in.SeasonTo,
		IncludeKeepers: in.IncludeKeepers, Limit: defaultDraftLimit,
	}
	reports := strings.Join(draftReports, ", ")
	report := strings.ToLower(strings.TrimSpace(in.Report))
	if report == "" {
		return "", f, toolError("report is required: use one of " + reports)
	}
	if !slices.Contains(draftReports, report) {
		return "", f, toolError(fmt.Sprintf("report %q is not valid: use one of %s", in.Report, reports))
	}

	if in.Limit != nil {
		if *in.Limit < 1 || *in.Limit > maxDraftLimit {
			return "", f, toolError(fmt.Sprintf("limit must be between 1 and %d, got %d; omit it for the default of %d",
				maxDraftLimit, *in.Limit, defaultDraftLimit))
		}
		f.Limit = *in.Limit
	}
	if in.SeasonFrom != nil && in.SeasonTo != nil && *in.SeasonFrom > *in.SeasonTo {
		return "", f, toolError(fmt.Sprintf("season_from (%d) is after season_to (%d): swap them or omit one",
			*in.SeasonFrom, *in.SeasonTo))
	}
	if pos := strings.TrimSpace(in.Position); pos != "" {
		f.Position = strings.ToUpper(pos)
		if !slices.Contains(draftPositions, f.Position) {
			return "", f, toolError(fmt.Sprintf("position %q is not valid: use one of %s, or omit it for every position",
				in.Position, strings.Join(draftPositions, ", ")))
		}
	}
	if in.AfterRound != nil && *in.AfterRound < 1 {
		return "", f, toolError(fmt.Sprintf("after_round must be 1 or more, got %d; omit it for the default of %d",
			*in.AfterRound, defaultDraftAfterRound))
	}
	if in.HitRank != nil && *in.HitRank < 1 {
		return "", f, toolError(fmt.Sprintf("hit_rank must be 1 or more, got %d; omit it to use the number of teams in each draft",
			*in.HitRank))
	}
	if report == "late_hits" {
		afterRound := defaultDraftAfterRound
		if in.AfterRound != nil {
			afterRound = *in.AfterRound
		}
		f.AfterRound = &afterRound
		f.HitRank = in.HitRank
		if f.Position == "" {
			f.ExcludedPositions = lateHitsExcludedPositions
		}
	}
	return report, f, nil
}

// selectDraftPicks keeps the picks inside the filters' seasons and position,
// leaving keepers out unless they were asked for.
func selectDraftPicks(values []analytics.DraftPickValue, f draftReportFilters) []stats.DraftPick {
	picks := make([]stats.DraftPick, 0, len(values))
	for _, v := range values {
		switch {
		case v.IsKeeper && !f.IncludeKeepers,
			f.SeasonFrom != nil && v.Season < *f.SeasonFrom,
			f.SeasonTo != nil && v.Season > *f.SeasonTo,
			f.Position != "" && !strings.EqualFold(v.Position, f.Position),
			slices.Contains(f.ExcludedPositions, strings.ToUpper(v.Position)):
			continue
		}
		picks = append(picks, stats.DraftPick{
			Season: v.Season, Teams: v.Teams, Round: v.Round, PickNo: v.PickNo,
			ManagerID: v.ManagerID, Manager: v.ManagerName,
			PlayerID: v.PlayerID, Player: v.PlayerName, Position: v.Position,
			IsKeeper: v.IsKeeper, StarterSlots: v.StarterSlots, Points: v.Points,
		})
	}
	return picks
}

// noLateHitsNote explains an empty late_hits report.
func noLateHitsNote(picks []stats.DraftPick, afterRound int) string {
	if len(picks) == 0 {
		return noDraftPicksNote
	}
	maxRound := 0
	for _, p := range picks {
		maxRound = max(maxRound, p.Round)
	}
	return fmt.Sprintf("no picks after round %d match these filters (the drafts go to round %d); lower after_round",
		afterRound, maxRound)
}
