package mcpserver_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const seasonsURI = "league://seasons"

// seasonsDoc mirrors the league://seasons JSON as a client sees it.
type seasonsDoc struct {
	Seasons []struct {
		Season         int             `json:"season"`
		LeagueID       string          `json:"league_id"`
		Status         string          `json:"status"`
		TeamCount      int             `json:"team_count"`
		PlayoffTeams   *int            `json:"playoff_teams"`
		PreviousSeason *int            `json:"previous_season"`
		ScoringChanges json.RawMessage `json:"scoring_changes"`
	} `json:"seasons"`
	DataAsOf *struct {
		Season int `json:"season"`
		Week   int `json:"week"`
	} `json:"data_as_of"`
}

type scoringChange struct {
	Key   string  `json:"key"`
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Delta float64 `json:"delta"`
}

func readResource(t *testing.T, cs *mcp.ClientSession, uri string) (*mcp.ReadResourceResult, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	return cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
}

// Definition of done: the resource is listed as JSON and its description has an example question.
func TestSeasonsResourceListed(t *testing.T) {
	cs := connectFixture(t)

	res, err := cs.ListResources(t.Context(), &mcp.ListResourcesParams{})
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	i := slices.IndexFunc(res.Resources, func(r *mcp.Resource) bool { return r.URI == seasonsURI })
	if i < 0 {
		t.Fatalf("%s is not registered", seasonsURI)
	}
	r := res.Resources[i]
	if r.MIMEType != "application/json" {
		t.Errorf("MIMEType = %q, want application/json", r.MIMEType)
	}
	if !strings.Contains(r.Description, "Example:") {
		t.Errorf("description %q has no \"Example:\"", r.Description)
	}
}

// Expected values: fixture.sql leagues (lines 51-52), league_scoring_rules (lines 59-63)
// and team_weeks (lines 133-172).
func TestSeasonsResource(t *testing.T) {
	cs := connectFixture(t)

	res, err := readResource(t, cs, seasonsURI)
	if err != nil {
		t.Fatalf("ReadResource(%s): %v", seasonsURI, err)
	}
	if len(res.Contents) != 1 {
		t.Fatalf("got %d contents, want 1", len(res.Contents))
	}
	c := res.Contents[0]
	if c.URI != seasonsURI || c.MIMEType != "application/json" {
		t.Errorf("content URI/MIMEType = %q/%q, want %q/application/json", c.URI, c.MIMEType, seasonsURI)
	}
	var doc seasonsDoc
	if err := json.Unmarshal([]byte(c.Text), &doc); err != nil {
		t.Fatalf("decode %s: %v", c.Text, err)
	}

	// Two main leagues, oldest first.
	var seasons []int
	for _, s := range doc.Seasons {
		seasons = append(seasons, s.Season)
	}
	if !slices.Equal(seasons, []int{2025, 2026}) {
		t.Fatalf("seasons = %v, want [2025 2026]", seasons)
	}

	// Both seasons: 4 rosters, 2 playoff teams.
	wantMeta := []struct {
		leagueID, status string
	}{{"L2025", "complete"}, {"L2026", "in_season"}}
	for i, s := range doc.Seasons {
		if s.LeagueID != wantMeta[i].leagueID || s.Status != wantMeta[i].status {
			t.Errorf("%d: league_id/status = %q/%q, want %q/%q",
				s.Season, s.LeagueID, s.Status, wantMeta[i].leagueID, wantMeta[i].status)
		}
		if s.TeamCount != 4 {
			t.Errorf("%d: team_count = %d, want 4", s.Season, s.TeamCount)
		}
		if s.PlayoffTeams == nil || *s.PlayoffTeams != 2 {
			t.Errorf("%d: playoff_teams = %v, want 2", s.Season, s.PlayoffTeams)
		}
	}

	// 2025 is the first season: nothing to compare against, and an empty array, not null.
	first := doc.Seasons[0]
	if first.PreviousSeason != nil {
		t.Errorf("2025: previous_season = %d, want absent", *first.PreviousSeason)
	}
	if got := strings.TrimSpace(string(first.ScoringChanges)); got != "[]" {
		t.Errorf("2025: scoring_changes = %s, want []", got)
	}

	// 2026 vs 2025: rec 0.5 -> 1.0, delta 1.0 - 0.5 = 0.5. pass_td is 4.0 in both seasons
	// and must not appear; roster slots and settings are identical, so nothing else does.
	second := doc.Seasons[1]
	if second.PreviousSeason == nil || *second.PreviousSeason != 2025 {
		t.Errorf("2026: previous_season = %v, want 2025", second.PreviousSeason)
	}
	var changes []scoringChange
	if err := json.Unmarshal(second.ScoringChanges, &changes); err != nil {
		t.Fatalf("2026: decode scoring_changes %s: %v", second.ScoringChanges, err)
	}
	want := []scoringChange{{Key: "rec", From: 0.5, To: 1.0, Delta: 0.5}}
	if !slices.Equal(changes, want) {
		t.Errorf("2026: scoring_changes = %+v, want %+v", changes, want)
	}

	// 2026 W1-W3 have results; W4 is PENDING for every team, so the data runs to week 3.
	// 2025 has a completed week 4 (playoffs), but 2026 is the later season.
	if doc.DataAsOf == nil || doc.DataAsOf.Season != 2026 || doc.DataAsOf.Week != 3 {
		t.Errorf("data_as_of = %+v, want {Season:2026 Week:3}", doc.DataAsOf)
	}
}

// An unknown URI is a protocol error, and the session keeps serving afterwards.
func TestSeasonsResourceUnknownURI(t *testing.T) {
	cs := connectFixture(t)

	if _, err := readResource(t, cs, "league://nope"); err == nil {
		t.Fatal("ReadResource(league://nope) succeeded, want a not-found error")
	}
	if _, err := readResource(t, cs, seasonsURI); err != nil {
		t.Errorf("ReadResource(%s) after a bad URI: %v", seasonsURI, err)
	}
}
