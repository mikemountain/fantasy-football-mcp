package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"ffmcp/internal/rules"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const getConstitutionDescription = `Returns the league constitution as markdown: the written rules on keepers, dues, deadlines,
scoring, trades and disputes. Sleeper settings (the data tools) do not hold these rules; this does.
Default: the whole constitution. Pass section to get only part of it: it matches heading text, ignoring
case (for example "keepers"), and returns that heading with everything under it, up to the next heading of
the same or a higher level. Several matching headings are all returned, in document order. A section that
matches nothing is an error that lists the headings.
Example: "How many times can a player be kept?" starts with get_constitution(section: "keepers").`

type getConstitutionInput struct {
	Section string `json:"section,omitempty" jsonschema:"part of a heading to return, e.g. keepers; omit for the whole constitution"`
}

// registerGetConstitution adds the get_constitution tool backed by the .docx at path.
// Chat clients often cannot read the league://constitution resource, so the same text
// is offered as a tool.
func registerGetConstitution(s *mcp.Server, path string) {
	mcp.AddTool(s, &mcp.Tool{Name: "get_constitution", Description: getConstitutionDescription},
		func(_ context.Context, _ *mcp.CallToolRequest, in getConstitutionInput) (*mcp.CallToolResult, any, error) {
			text, err := rules.ExtractText(path)
			if err != nil {
				return toolError(fmt.Sprintf("the constitution could not be read: %v", err)), nil, nil
			}
			if section := strings.TrimSpace(in.Section); section != "" {
				picked, headings := pickSections(text, section)
				if picked == "" {
					return toolError(fmt.Sprintf("no heading contains %q. Headings: %s. Retry with part of one of these, or omit section for the whole constitution.",
						section, strings.Join(headings, "; "))), nil, nil
				}
				text = picked
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
		})
}

// block is one paragraph of the constitution markdown; level is its heading level, 0 for body text.
type block struct {
	text  string
	level int
}

// parseBlocks splits the markdown from rules.ExtractText into blocks. A heading is a
// single-line block of one or more "#", a space, then its title.
func parseBlocks(markdown string) []block {
	var blocks []block
	for _, raw := range strings.Split(strings.TrimSuffix(markdown, "\n"), "\n\n") {
		if raw == "" {
			continue
		}
		b := block{text: raw}
		if !strings.Contains(raw, "\n") {
			hashes := len(raw) - len(strings.TrimLeft(raw, "#"))
			if hashes > 0 && hashes < len(raw) && raw[hashes] == ' ' {
				b.level = hashes
			}
		}
		blocks = append(blocks, b)
	}
	return blocks
}

func (b block) title() string { return strings.TrimSpace(strings.TrimLeft(b.text, "#")) }

// pickSections returns the sections whose heading contains query, ignoring case, as
// markdown in document order, and every heading title. A section is a heading plus
// everything up to the next heading of the same or a higher level; a section already
// inside an earlier match is not repeated. picked is "" when nothing matched.
func pickSections(markdown, query string) (picked string, headings []string) {
	blocks := parseBlocks(markdown)
	q := strings.ToLower(query)
	var out []string
	covered := 0 // blocks before this index are already in out
	for i, b := range blocks {
		if b.level == 0 {
			continue
		}
		headings = append(headings, b.title())
		if i < covered || !strings.Contains(strings.ToLower(b.title()), q) {
			continue
		}
		end := len(blocks)
		for j := i + 1; j < len(blocks); j++ {
			if blocks[j].level != 0 && blocks[j].level <= b.level {
				end = j
				break
			}
		}
		for _, sb := range blocks[i:end] {
			out = append(out, sb.text)
		}
		covered = end
	}
	if len(out) == 0 {
		return "", headings
	}
	return strings.Join(out, "\n\n") + "\n", headings
}
