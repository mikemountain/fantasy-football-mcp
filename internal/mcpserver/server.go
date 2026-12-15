// Package mcpserver registers the ffmcp tools, resources and prompts on an MCP server.
package mcpserver

import (
	"fmt"
	"strings"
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
	// QueryTimeout bounds the database work of one tool call or resource read.
	// Zero means DefaultQueryTimeout; a negative value has already expired.
	QueryTimeout time.Duration
}

// DefaultQueryTimeout is the query timeout when Deps.QueryTimeout is zero.
const DefaultQueryTimeout = 2 * time.Second

// maxNameList caps lists of manager names: resolve_manager candidates and the
// names suggested in error messages (AGENTS.md: lists default to 25).
const maxNameList = 25

// capList returns at most the first n items of s and whether any were dropped.
func capList[T any](s []T, n int) ([]T, bool) {
	if len(s) <= n {
		return s, false
	}
	return s[:n], true
}

// joinCapped joins at most maxNameList names, then says how many were left out.
func joinCapped(names []string) string {
	shown, truncated := capList(names, maxNameList)
	text := strings.Join(shown, ", ")
	if truncated {
		text += fmt.Sprintf(", and %d more", len(names)-len(shown))
	}
	return text
}

// New returns the ffmcp MCP server with its tools, resources and prompts registered.
func New(deps Deps) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: Name, Version: Version}, nil)
	timeout := deps.QueryTimeout
	if timeout == 0 {
		timeout = DefaultQueryTimeout
	}
	registerResolveManager(s, deps.Repo, timeout)
	registerQueryGameSplits(s, deps.Repo, timeout)
	registerGetHeadToHead(s, deps.Repo, timeout)
	registerGetLeaderboard(s, deps.Repo, timeout)
	registerGetKeeperHistory(s, deps.Repo, timeout)
	registerGetWaiverActivity(s, deps.Repo, timeout)
	registerGetDraftReport(s, deps.Repo, timeout)
	registerSeasonsResource(s, deps.Repo, timeout)
	registerRivalryReportPrompt(s)
	// The constitution is optional: without the file, its resource, tool and prompt are absent.
	if constitutionAvailable(deps.ConstitutionPath) {
		registerConstitutionResource(s, deps.ConstitutionPath)
		registerGetConstitution(s, deps.ConstitutionPath)
		registerRulesQuestionPrompt(s, deps.ConstitutionPath)
	}
	return s
}
