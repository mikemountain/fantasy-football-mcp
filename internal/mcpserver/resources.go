package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"ffmcp/internal/analytics"
	"ffmcp/internal/rules"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const seasonsURI = "league://seasons"

const seasonsDescription = `Every season of the main league (supplemental leagues excluded), oldest first: status, team count,
playoff teams, the scoring rules that changed from the previous season (key, from, to, delta), and
data_as_of: the latest week with a completed game (PENDING and bye weeks never count).
Example: "When did reception scoring change?"`

type seasonsDoc struct {
	Seasons  []seasonEntry `json:"seasons"`
	DataAsOf *seasonWeek   `json:"data_as_of"`
}

type seasonEntry struct {
	Season         int             `json:"season"`
	LeagueID       string          `json:"league_id"`
	Status         string          `json:"status"`
	TeamCount      int             `json:"team_count"`
	PlayoffTeams   *int            `json:"playoff_teams,omitempty"`
	PreviousSeason *int            `json:"previous_season,omitempty"`
	ScoringChanges []scoringChange `json:"scoring_changes"`
}

type scoringChange struct {
	Key   string   `json:"key"`
	From  *float64 `json:"from,omitempty"`
	To    *float64 `json:"to,omitempty"`
	Delta *float64 `json:"delta,omitempty"`
}

type seasonWeek struct {
	Season int `json:"season"`
	Week   int `json:"week"`
}

// registerSeasonsResource adds the league://seasons resource.
func registerSeasonsResource(s *mcp.Server, repo *analytics.Repository, timeout time.Duration) {
	s.AddResource(&mcp.Resource{
		URI: seasonsURI, Name: "seasons", Title: "League seasons",
		MIMEType: "application/json", Description: seasonsDescription,
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		doc, err := buildSeasonsDoc(ctx, repo)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", seasonsURI, err)
		}
		text, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("%s: marshal: %w", seasonsURI, err)
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI: req.Params.URI, MIMEType: "application/json", Text: string(text),
		}}}, nil
	})
}

func buildSeasonsDoc(ctx context.Context, repo *analytics.Repository) (seasonsDoc, error) {
	seasons, err := repo.ListSeasons(ctx, analytics.ListSeasonsOptions{})
	if err != nil {
		return seasonsDoc{}, err
	}
	doc := seasonsDoc{Seasons: make([]seasonEntry, 0, len(seasons))}
	for i, s := range seasons {
		e := seasonEntry{
			Season: s.Season, LeagueID: s.LeagueID, Status: s.Status,
			TeamCount: s.TotalRosters, PlayoffTeams: s.PlayoffTeams,
			ScoringChanges: []scoringChange{},
		}
		if i > 0 {
			prev := seasons[i-1]
			e.PreviousSeason = &prev.Season
			// GetLeagueRules diffs from the base league to the compare league,
			// so the previous season is the base.
			rules, err := repo.GetLeagueRules(ctx, analytics.LeagueRulesOptions{
				LeagueID: prev.LeagueID, CompareLeagueID: s.LeagueID,
			})
			if err != nil {
				return seasonsDoc{}, err
			}
			for _, d := range rules.Diffs {
				if d.Category == "scoring" {
					e.ScoringChanges = append(e.ScoringChanges, scoringChange{
						Key: d.Key, From: d.FromValue, To: d.ToValue, Delta: d.Delta,
					})
				}
			}
		}
		doc.Seasons = append(doc.Seasons, e)
	}

	doc.DataAsOf, err = latestCompletedWeek(ctx, repo)
	if err != nil {
		return seasonsDoc{}, err
	}
	return doc, nil
}

// latestCompletedWeek returns the latest (season, week) in which any manager has a
// W, L or T result, or nil when no game has been completed.
func latestCompletedWeek(ctx context.Context, repo *analytics.Repository) (*seasonWeek, error) {
	managers, err := repo.ListManagers(ctx)
	if err != nil {
		return nil, err
	}
	var latest *seasonWeek
	for _, m := range managers {
		games, err := repo.ListManagerGames(ctx, m.ManagerID)
		if err != nil {
			return nil, err
		}
		for _, g := range games {
			if g.Result != "W" && g.Result != "L" && g.Result != "T" {
				continue
			}
			if latest == nil || g.Season > latest.Season || (g.Season == latest.Season && g.Week > latest.Week) {
				latest = &seasonWeek{Season: g.Season, Week: g.Week}
			}
		}
	}
	return latest, nil
}

const constitutionURI = "league://constitution"

const constitutionDescription = `The league constitution as markdown: Word headings become # headings, body paragraphs
follow in document order. Read it for any question about league rules, keepers, dues, deadlines or disputes.
Example: "What is the keeper deadline?"`

// constitutionAvailable reports whether path names an existing regular file.
func constitutionAvailable(path string) bool {
	if path == "" {
		return false
	}
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

// registerConstitutionResource adds the league://constitution resource backed by the .docx at path.
func registerConstitutionResource(s *mcp.Server, path string) {
	s.AddResource(&mcp.Resource{
		URI: constitutionURI, Name: "constitution", Title: "League constitution",
		MIMEType: "text/markdown", Description: constitutionDescription,
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		contents, err := constitutionContents(path)
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{contents}}, nil
	})
}

// constitutionContents reads the .docx at path fresh, so edits show without a restart.
func constitutionContents(path string) (*mcp.ResourceContents, error) {
	text, err := rules.ExtractText(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", constitutionURI, err)
	}
	return &mcp.ResourceContents{URI: constitutionURI, MIMEType: "text/markdown", Text: text}, nil
}
