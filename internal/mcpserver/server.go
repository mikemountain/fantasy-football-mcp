// Package mcpserver registers the ffmcp tools, resources and prompts on an MCP server.
package mcpserver

import (
	"ffmcp/internal/analytics"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Name is the server name reported to MCP clients during initialization.
const Name = "ffmcp"

// Deps holds what the server's handlers need.
type Deps struct {
	// Repo answers league queries. Used by tools from TASKS.md ticket 2 on.
	Repo *analytics.Repository
	// ConstitutionPath is the league constitution .docx. The file may not exist.
	ConstitutionPath string
}

// New returns the ffmcp MCP server.
// TODO(ticket 0 [red]): stub; the [green] commit sets the real name.
func New(deps Deps) *mcp.Server {
	return mcp.NewServer(&mcp.Implementation{Name: "todo"}, nil)
}
