package mcpserver_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const constitutionTool = "get_constitution"

// sectionsXML is a tiny word/document.xml with two articles; Article IV has a subsection.
//
//	# Article III Dues
//	# Article IV Keepers
//	## Section 4.2 Deadlines
const sectionsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
	`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` +
	`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Article III Dues</w:t></w:r></w:p>` +
	`<w:p><w:r><w:t>Dues are 100 dollars.</w:t></w:r></w:p>` +
	`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Article IV Keepers</w:t></w:r></w:p>` +
	`<w:p><w:r><w:t>Each team may keep one player.</w:t></w:r></w:p>` +
	`<w:p><w:pPr><w:pStyle w:val="Heading2"/></w:pPr><w:r><w:t>Section 4.2 Deadlines</w:t></w:r></w:p>` +
	`<w:p><w:r><w:t>Keepers are due before the draft.</w:t></w:r></w:p>` +
	`</w:body></w:document>`

// The sections of sectionsXML as markdown. Blocks are separated by a blank line and
// each result ends in a newline, as in rules.ExtractText.
const (
	duesMD = "# Article III Dues\n\nDues are 100 dollars.\n"
	// Article IV runs to the end of the document, so it includes its "##" subsection.
	keepersMD   = "# Article IV Keepers\n\nEach team may keep one player.\n\n" + deadlinesMD
	deadlinesMD = "## Section 4.2 Deadlines\n\nKeepers are due before the draft.\n"
	wholeMD     = duesMD + "\n" + keepersMD
)

func callConstitution(t *testing.T, cs *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: constitutionTool, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s, %v): %v", constitutionTool, args, err)
	}
	return res
}

func listedTool(t *testing.T, cs *mcp.ClientSession, name string) *mcp.Tool {
	t.Helper()
	res, err := cs.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if i := slices.IndexFunc(res.Tools, func(tool *mcp.Tool) bool { return tool.Name == name }); i >= 0 {
		return res.Tools[i]
	}
	return nil
}

// Definition of done: the description has an example question and names the default.
// The tool exists because chat clients can't read league://constitution as a resource.
func TestGetConstitutionListed(t *testing.T) {
	cs := connectWithConstitution(t, writeDocx(t, sectionsXML))

	tool := listedTool(t, cs, constitutionTool)
	if tool == nil {
		t.Fatalf("tool %s is not registered", constitutionTool)
	}
	if !strings.Contains(tool.Description, "Example:") {
		t.Errorf("description %q has no \"Example:\"", tool.Description)
	}
	if !strings.Contains(tool.Description, "Default") {
		t.Errorf("description %q does not name the default (the whole constitution)", tool.Description)
	}
}

// No section: the whole constitution, as the markdown the resource serves.
func TestGetConstitutionWhole(t *testing.T) {
	cs := connectWithConstitution(t, writeDocx(t, sectionsXML))

	res := callConstitution(t, cs, nil)
	if res.IsError {
		t.Fatalf("IsError: %s", resultText(res))
	}
	if got := resultText(res); got != wholeMD {
		t.Errorf("text =\n%q\nwant\n%q", got, wholeMD)
	}
}

// A section is a heading plus everything under it, up to the next heading of the same
// or a higher level. section matches heading text as a case-insensitive substring.
func TestGetConstitutionSection(t *testing.T) {
	cs := connectWithConstitution(t, writeDocx(t, sectionsXML))

	tests := []struct {
		name    string
		section string
		want    string
	}{
		// "keepers" is in "Article IV Keepers" only; its subsection comes with it.
		{"article with its subsection", "keepers", keepersMD},
		// "4.2" is in the "##" heading only; the parent's own paragraph is not included.
		{"subsection alone", "4.2", deadlinesMD},
		// Case-insensitive; stops at the next "#" heading, so Article IV is excluded.
		{"first article stops at the next", "ARTICLE III", duesMD},
		// Matches both "#" headings, returned in document order.
		{"several matches in order", "article", wholeMD},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := callConstitution(t, cs, map[string]any{"section": tt.section})
			if res.IsError {
				t.Fatalf("IsError: %s", resultText(res))
			}
			if got := resultText(res); got != tt.want {
				t.Errorf("section %q: text =\n%q\nwant\n%q", tt.section, got, tt.want)
			}
		})
	}
}

// A section that matches nothing is bad input: IsError, naming what was asked for and
// the headings that exist, so the model can retry.
func TestGetConstitutionUnknownSection(t *testing.T) {
	cs := connectWithConstitution(t, writeDocx(t, sectionsXML))

	res := callConstitution(t, cs, map[string]any{"section": "nope"})
	if !res.IsError {
		t.Fatalf("section \"nope\" succeeded: %s", resultText(res))
	}
	text := resultText(res)
	for _, want := range []string{"nope", "Article III Dues", "Article IV Keepers", "Section 4.2 Deadlines"} {
		if !strings.Contains(text, want) {
			t.Errorf("error %q does not mention %q", text, want)
		}
	}
}

// Like the resource and prompt, the tool is absent when the file is.
func TestGetConstitutionAbsent(t *testing.T) {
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

			if listedTool(t, cs, constitutionTool) != nil {
				t.Errorf("tool %s is listed without a constitution, want absent", constitutionTool)
			}
			if listedTool(t, cs, "resolve_manager") == nil {
				t.Error("resolve_manager is not listed; the rest of the server should still work")
			}
		})
	}
}

// A corrupt file is a tool error the model can read, not a protocol error or a panic,
// and the session keeps serving.
func TestGetConstitutionCorrupt(t *testing.T) {
	cs := connectWithConstitution(t, writeFile(t, "constitution.docx", []byte("not a docx")))

	res := callConstitution(t, cs, nil)
	if !res.IsError {
		t.Fatalf("a corrupt constitution succeeded: %s", resultText(res))
	}
	if listedTool(t, cs, "resolve_manager") == nil {
		t.Error("resolve_manager is not listed after a corrupt read")
	}
}
