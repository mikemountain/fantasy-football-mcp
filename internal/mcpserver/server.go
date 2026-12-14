// Package mcpserver registers the ffmcp tools, resources and prompts on an MCP server.
package mcpserver

import (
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

// New returns the ffmcp MCP server. It registers no tools yet.
func New(deps Deps) *mcp.Server {
	_ = deps // wired now so later tickets only add registrations
	return mcp.NewServer(&mcp.Implementation{Name: Name, Version: Version}, nil)
}
