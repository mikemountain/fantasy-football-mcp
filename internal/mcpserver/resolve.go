package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"ffmcp/internal/analytics"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const resolveManagerDescription = `Resolves a name to one league manager's canonical manager_id.
Matches manager ids (exact only), canonical names, Sleeper display names and usernames, ignoring case:
exact matches win, otherwise names that start with the input. One match returns manager_id and name;
several return candidates and no manager_id (it never guesses: ask the user which one). candidates holds
at most 25 managers; truncated and total_candidates say when more matched.
No match is an error that lists the managers (at most 25). Use the manager_id with the other tools.
Example: "How has mikey2019 done against Dave?" starts with resolve_manager("mikey2019").`

type resolveManagerInput struct {
	Name string `json:"name" jsonschema:"a manager's name, Sleeper display name or username, e.g. Mike"`
}

type managerRef struct {
	ManagerID string `json:"manager_id"`
	Name      string `json:"name"`
}

type resolveManagerOutput struct {
	ManagerID       string       `json:"manager_id,omitempty" jsonschema:"set when exactly one manager matched"`
	Name            string       `json:"name,omitempty" jsonschema:"canonical name of the matched manager"`
	Candidates      []managerRef `json:"candidates,omitempty" jsonschema:"set when the name matched several managers; at most 25, sorted by name"`
	TotalCandidates int          `json:"total_candidates,omitempty" jsonschema:"how many managers matched, when there were several"`
	Truncated       bool         `json:"truncated,omitempty" jsonschema:"true when candidates was cut to 25"`
	Note            string       `json:"note,omitempty"`
}

func registerResolveManager(s *mcp.Server, repo *analytics.Repository, timeout time.Duration) {
	mcp.AddTool(s, &mcp.Tool{Name: "resolve_manager", Description: resolveManagerDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, in resolveManagerInput) (*mcp.CallToolResult, resolveManagerOutput, error) {
			query := strings.TrimSpace(in.Name)
			if query == "" {
				return toolError("name is required: give a manager's name, Sleeper display name or username"), resolveManagerOutput{}, nil
			}

			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			managers, err := repo.ListManagers(ctx)
			if err != nil {
				return nil, resolveManagerOutput{}, fmt.Errorf("resolve_manager: %w", err)
			}

			matches := matchManagers(managers, query)
			switch len(matches) {
			case 0:
				return toolError(fmt.Sprintf("no manager matches %q. Managers: %s. Retry with one of these names.",
					query, joinCapped(managerNames(managers)))), resolveManagerOutput{}, nil
			case 1:
				return nil, resolveManagerOutput{ManagerID: matches[0].ManagerID, Name: matches[0].Name}, nil
			default:
				shown, truncated := capList(matches, maxNameList)
				out := resolveManagerOutput{Candidates: shown, TotalCandidates: len(matches), Truncated: truncated}
				if truncated {
					out.Note = fmt.Sprintf("candidates shows the first %d of %d matching managers; retry with more of the name to narrow it",
						maxNameList, len(matches))
				}
				return nil, out, nil
			}
		})
}

// matchManagers returns the managers with an ID or name equal to query, ignoring case,
// or, when there are none, the managers with a name that starts with query.
// IDs (manager_id and merged sleeper_user_id) only match on exact equality.
// Each manager appears once; the result is sorted by name.
func matchManagers(managers []analytics.ManagerInfo, query string) []managerRef {
	q := strings.ToLower(query)
	var exact, prefix []managerRef
	for _, m := range managers {
		ref := managerRef{ManagerID: m.ManagerID, Name: m.CanonicalName}
		isExact := strings.EqualFold(m.ManagerID, query)
		for _, a := range m.Aliases {
			isExact = isExact || strings.EqualFold(a.SleeperUserID, query)
		}
		isPrefix := false
		for _, n := range managerSearchNames(m) {
			n = strings.ToLower(strings.TrimSpace(n))
			if n == "" {
				continue
			}
			isExact = isExact || n == q
			isPrefix = isPrefix || strings.HasPrefix(n, q)
		}
		switch {
		case isExact:
			exact = append(exact, ref)
		case isPrefix:
			prefix = append(prefix, ref)
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = prefix
	}
	slices.SortFunc(matches, func(a, b managerRef) int { return strings.Compare(a.Name, b.Name) })
	return matches
}

func managerSearchNames(m analytics.ManagerInfo) []string {
	names := []string{m.CanonicalName}
	for _, a := range m.Aliases {
		names = append(names, a.DisplayName, a.Username)
	}
	return names
}

func managerNames(managers []analytics.ManagerInfo) []string {
	names := make([]string, 0, len(managers))
	for _, m := range managers {
		names = append(names, m.CanonicalName)
	}
	slices.Sort(names)
	return names
}

// toolError is a tool result the model can act on: bad input, not a server fault.
func toolError(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}
}
