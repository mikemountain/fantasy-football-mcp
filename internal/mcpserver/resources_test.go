package mcpserver_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ffmcp/internal/analytics"
	"ffmcp/internal/mcpserver"
	"ffmcp/internal/testutil"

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

const constitutionURI = "league://constitution"

// constitutionXML is a tiny word/document.xml: two headings, two body paragraphs,
// one of them split across runs.
const constitutionXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
	`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` +
	`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Article IV Keepers</w:t></w:r></w:p>` +
	`<w:p><w:r><w:t xml:space="preserve">Each team may keep </w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>one</w:t></w:r>` +
	`<w:r><w:t xml:space="preserve"> player.</w:t></w:r></w:p>` +
	`<w:p><w:pPr><w:pStyle w:val="Heading2"/></w:pPr><w:r><w:t>Section 4.2 Deadlines</w:t></w:r></w:p>` +
	`<w:p><w:r><w:t>Keepers are due before the draft.</w:t></w:r></w:p>` +
	`</w:body></w:document>`

// constitutionMD is constitutionXML as markdown: Heading1 -> "#", Heading2 -> "##",
// runs joined, blocks separated by a blank line.
const constitutionMD = "# Article IV Keepers\n\n" +
	"Each team may keep one player.\n\n" +
	"## Section 4.2 Deadlines\n\n" +
	"Keepers are due before the draft.\n"

// writeFile writes data to a fresh temp file and returns its path.
func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// writeDocx builds a .docx in memory whose word/document.xml is documentXML and
// writes it to a temp file.
func writeDocx(t *testing.T, documentXML string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatalf("zip create: %v", err)
	}
	if _, err := w.Write([]byte(documentXML)); err != nil {
		t.Fatalf("zip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return writeFile(t, "constitution.docx", buf.Bytes())
}

// connectWithConstitution is connectFixture with Deps.ConstitutionPath set.
func connectWithConstitution(t *testing.T, path string) *mcp.ClientSession {
	t.Helper()
	repo, err := analytics.New(testutil.OpenFixture(t), "")
	if err != nil {
		t.Fatalf("analytics.New: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	t.Cleanup(cancel)

	serverT, clientT := mcp.NewInMemoryTransports()
	ss, err := mcpserver.New(mcpserver.Deps{Repo: repo, ConstitutionPath: path}).Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// listedResource returns the listed resource with uri, or nil.
func listedResource(t *testing.T, cs *mcp.ClientSession, uri string) *mcp.Resource {
	t.Helper()
	res, err := cs.ListResources(t.Context(), &mcp.ListResourcesParams{})
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	if i := slices.IndexFunc(res.Resources, func(r *mcp.Resource) bool { return r.URI == uri }); i >= 0 {
		return res.Resources[i]
	}
	return nil
}

// listedPrompt returns the listed prompt called name, or nil.
func listedPrompt(t *testing.T, cs *mcp.ClientSession, name string) *mcp.Prompt {
	t.Helper()
	res, err := cs.ListPrompts(t.Context(), &mcp.ListPromptsParams{})
	if err != nil {
		t.Fatalf("ListPrompts: %v", err)
	}
	if i := slices.IndexFunc(res.Prompts, func(p *mcp.Prompt) bool { return p.Name == name }); i >= 0 {
		return res.Prompts[i]
	}
	return nil
}

// Definition of done: listed as markdown, with an example question in the description.
func TestConstitutionResourceListed(t *testing.T) {
	cs := connectWithConstitution(t, writeDocx(t, constitutionXML))

	r := listedResource(t, cs, constitutionURI)
	if r == nil {
		t.Fatalf("%s is not registered", constitutionURI)
	}
	if r.MIMEType != "text/markdown" {
		t.Errorf("MIMEType = %q, want text/markdown", r.MIMEType)
	}
	if !strings.Contains(r.Description, "Example:") {
		t.Errorf("description %q has no \"Example:\"", r.Description)
	}
}

// Headings are preserved as markdown headings and body text comes through whole.
func TestConstitutionResourceRead(t *testing.T) {
	cs := connectWithConstitution(t, writeDocx(t, constitutionXML))

	res, err := readResource(t, cs, constitutionURI)
	if err != nil {
		t.Fatalf("ReadResource(%s): %v", constitutionURI, err)
	}
	if len(res.Contents) != 1 {
		t.Fatalf("got %d contents, want 1", len(res.Contents))
	}
	c := res.Contents[0]
	if c.URI != constitutionURI || c.MIMEType != "text/markdown" {
		t.Errorf("content URI/MIMEType = %q/%q, want %q/text/markdown", c.URI, c.MIMEType, constitutionURI)
	}
	if c.Text != constitutionMD {
		t.Errorf("text =\n%q\nwant\n%q", c.Text, constitutionMD)
	}
}

// No constitution, or a path that doesn't exist: the resource and the prompt are
// absent, and the rest of the server still works.
func TestConstitutionResourceAbsent(t *testing.T) {
	tests := []struct {
		name string
		path func(t *testing.T) string
	}{
		{"no flag", func(*testing.T) string { return "" }},
		{"missing file", func(t *testing.T) string { return filepath.Join(t.TempDir(), "missing.docx") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := connectWithConstitution(t, tt.path(t))

			if r := listedResource(t, cs, constitutionURI); r != nil {
				t.Errorf("%s is listed, want absent", constitutionURI)
			}
			if r := listedResource(t, cs, seasonsURI); r == nil {
				t.Errorf("%s is not listed; the server should still serve it", seasonsURI)
			}
			if _, err := readResource(t, cs, constitutionURI); err == nil {
				t.Errorf("ReadResource(%s) succeeded, want a not-found error", constitutionURI)
			}
			if p := listedPrompt(t, cs, rulesQuestion); p != nil {
				t.Errorf("prompt %s is listed without a constitution, want absent", rulesQuestion)
			}
		})
	}
}

// A corrupt file is an error on read, not a panic, and the session keeps serving.
func TestConstitutionResourceCorrupt(t *testing.T) {
	cs := connectWithConstitution(t, writeFile(t, "constitution.docx", []byte("not a docx")))

	if r := listedResource(t, cs, constitutionURI); r == nil {
		t.Fatalf("%s is not listed; the file exists", constitutionURI)
	}
	if _, err := readResource(t, cs, constitutionURI); err == nil {
		t.Error("ReadResource of a corrupt constitution succeeded, want an error")
	}
	if _, err := getPrompt(t, cs, rulesQuestion, map[string]string{"question": "Can a team keep two players?"}); err == nil {
		t.Errorf("GetPrompt(%s) with a corrupt constitution succeeded, want an error", rulesQuestion)
	}
	if _, err := readResource(t, cs, seasonsURI); err != nil {
		t.Errorf("ReadResource(%s) after a corrupt read: %v", seasonsURI, err)
	}
}
