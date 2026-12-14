// Package mcpserver registers the ffmcp tools, resources and prompts on an MCP server.
package mcpserver

import (
	"time"

	"ffmcp/internal/analytics"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Name is the server name reported to MCP clients during initialization.
const Name = "ffmcp"

// Version is the server version reported to MCP clients.
const Version = "0.1.0"

// Deps holds what the server's handlers need.
type Deps struct {
	// Repo answers league queries. Used by tools from TASKS.md ticket 2 on.
	Repo *analytics.Repository
	// ConstitutionPath is the league constitution .docx. The file may not exist.
	ConstitutionPath string
}

// queryTimeout bounds the database work of one tool call.
const queryTimeout = 2 * time.Second

// New returns the ffmcp MCP server with its tools registered.
func New(deps Deps) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: Name, Version: Version}, nil)
	registerResolveManager(s, deps.Repo)
	registerQueryGameSplits(s, deps.Repo)
	registerGetHeadToHead(s, deps.Repo)
	registerGetLeaderboard(s, deps.Repo)
	registerSeasonsResource(s, deps.Repo)
	return s
}
