package verify

import (
	"fmt"
	"strings"
	"time"
)

// Status represents the outcome severity of a verification check or diagnostic finding.
type Status string

const (
	StatusPass Status = "PASS"
	StatusWarn Status = "WARN"
	StatusFail Status = "FAIL"
)

// Severity returns an ordering rank for statuses (PASS < WARN < FAIL).
func (s Status) Severity() int {
	switch s {
	case StatusFail:
		return 2
	case StatusWarn:
		return 1
	default:
		return 0
	}
}

// Finding represents a single diagnostic item produced by a verification check.
type Finding struct {
	Status   Status         `json:"status"`
	Code     string         `json:"code"`
	Season   int            `json:"season,omitempty"`
	LeagueID string         `json:"league_id,omitempty"`
	Week     int            `json:"week,omitempty"`
	RosterID int            `json:"roster_id,omitempty"`
	Message  string         `json:"message"`
	Details  map[string]any `json:"details,omitempty"`
}

// CheckResult summarizes the outcome and detailed findings of one verification check.
type CheckResult struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Status   Status    `json:"status"`
	Summary  string    `json:"summary"`
	Findings []Finding `json:"findings,omitempty"`
}

func (c *CheckResult) addFinding(f Finding) {
	c.Findings = append(c.Findings, f)
	if f.Status.Severity() > c.Status.Severity() {
		c.Status = f.Status
	}
}

// Report aggregates all verification checks executed against the database.
type Report struct {
	Status    Status        `json:"status"`
	PassCount int           `json:"pass_count"`
	WarnCount int           `json:"warn_count"`
	FailCount int           `json:"fail_count"`
	Checks    []CheckResult `json:"checks"`
	Duration  time.Duration `json:"duration"`
}

// HasFailures reports whether any check produced StatusFail.
func (r *Report) HasFailures() bool {
	return r != nil && r.FailCount > 0
}

// HasWarnings reports whether any check produced StatusWarn.
func (r *Report) HasWarnings() bool {
	return r != nil && r.WarnCount > 0
}

// CheckByID returns the CheckResult with the given ID, or nil if not found.
func (r *Report) CheckByID(id string) *CheckResult {
	if r == nil {
		return nil
	}
	for i := range r.Checks {
		if r.Checks[i].ID == id {
			return &r.Checks[i]
		}
	}
	return nil
}

// FormatText formats the verification report as a human-readable multi-line summary.
func (r *Report) FormatText() string {
	if r == nil {
		return "Verification report: <nil>\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Verification %s: pass=%d warn=%d fail=%d duration=%s\n",
		r.Status, r.PassCount, r.WarnCount, r.FailCount, r.Duration.Round(time.Millisecond))
	for _, c := range r.Checks {
		fmt.Fprintf(&b, "  [%s] %s (%s): %s\n", c.Status, c.Name, c.ID, c.Summary)
		for _, f := range c.Findings {
			if f.Status == StatusPass {
				continue
			}
			var loc []string
			if f.Season > 0 {
				loc = append(loc, fmt.Sprintf("season=%d", f.Season))
			}
			if f.LeagueID != "" {
				loc = append(loc, fmt.Sprintf("league=%s", f.LeagueID))
			}
			if f.Week > 0 {
				loc = append(loc, fmt.Sprintf("week=%d", f.Week))
			}
			if f.RosterID > 0 {
				loc = append(loc, fmt.Sprintf("roster=%d", f.RosterID))
			}
			prefix := ""
			if len(loc) > 0 {
				prefix = "[" + strings.Join(loc, " ") + "] "
			}
			fmt.Fprintf(&b, "      - (%s) %s: %s%s\n", f.Status, f.Code, prefix, f.Message)
		}
	}
	return b.String()
}

// AliasExpectation asserts that a set of Sleeper user IDs resolve to the same manager_id
// across the specified seasons.
type AliasExpectation struct {
	Name          string
	UserIDs       []string
	DisplayNames  map[string]string // optional sleeper_user_id -> expected display_name (case-insensitive)
	StartSeason   int
	EndSeason     int
}

// FranchiseEra specifies the expected manager handle for a roster seat during a season span.
type FranchiseEra struct {
	Handle      string // expected display_name or canonical_name (case-insensitive)
	StartSeason int
	EndSeason   int
}

// FranchiseContinuityExpectation asserts that a roster seat transitions across distinct
// managers over the specified eras.
type FranchiseContinuityExpectation struct {
	RosterID int
	Eras     []FranchiseEra
}

// Options configures the expected domain invariants audited by Verifier.
type Options struct {
	ExpectedLinkedSeasons       []int
	ExpectedSupplementalSeasons []int
	ExpectedTeamsPerSeason      int
	KeeperSeasons               []int
	NonKeeperSeasons            []int
	ScoreTolerance              float64
	StarterSumTolerance         float64
	OptimalLineupTolerance      float64
	ExpectedAliasMerges         []AliasExpectation
	ExpectedFranchiseContinuity []FranchiseContinuityExpectation
}

// DefaultOptions returns the verification invariants for the 2019-2026 league history.
func DefaultOptions() Options {
	return Options{
		ExpectedLinkedSeasons:       []int{2019, 2021, 2022, 2023, 2024, 2025, 2026},
		ExpectedSupplementalSeasons: []int{2020},
		ExpectedTeamsPerSeason:      12,
		KeeperSeasons:               []int{2021, 2022, 2023, 2024, 2025, 2026},
		NonKeeperSeasons:            []int{2019, 2020},
		ScoreTolerance:              0.05,
		StarterSumTolerance:         0.05,
		OptimalLineupTolerance:      0.01,
		ExpectedAliasMerges: []AliasExpectation{
			{
				Name:    "raviraj alias merge",
				UserIDs: []string{"598944073444806656", "449340099428085760"},
				DisplayNames: map[string]string{
					"598944073444806656": "raviraj1",
					"449340099428085760": "raviraaaj",
				},
				StartSeason: 2019,
				EndSeason:   2026,
			},
		},
		ExpectedFranchiseContinuity: []FranchiseContinuityExpectation{
			{
				RosterID: 12,
				Eras: []FranchiseEra{
					{Handle: "dirkpboom", StartSeason: 2019, EndSeason: 2023},
					{Handle: "joecarrigan", StartSeason: 2024, EndSeason: 2026},
				},
			},
		},
	}
}
