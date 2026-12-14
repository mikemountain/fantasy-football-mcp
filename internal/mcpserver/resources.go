package mcpserver

import (
	"context"

	"ffmcp/internal/analytics"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const seasonsURI = "league://seasons"

const seasonsDescription = `Every season in the league, oldest first: status, team count, playoff teams, the scoring
rules that changed from the previous season, and data_as_of (the latest completed week).
Example: "When did reception scoring change?"`

// registerSeasonsResource adds the league://seasons resource. Stub for the [red] commit.
func registerSeasonsResource(s *mcp.Server, _ *analytics.Repository) {
	s.AddResource(&mcp.Resource{
		URI: seasonsURI, Name: "seasons", Title: "League seasons",
		MIMEType: "application/json", Description: seasonsDescription,
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI: req.Params.URI, MIMEType: "application/json", Text: "{}",
		}}}, nil
	})
}
