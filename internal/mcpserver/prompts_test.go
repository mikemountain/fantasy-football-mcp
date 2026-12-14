package mcpserver_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const rulesQuestion = "rules_question"

func getPrompt(t *testing.T, cs *mcp.ClientSession, name string, args map[string]string) (*mcp.GetPromptResult, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	return cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: name, Arguments: args})
}

// Definition of done: one required argument and an example question in the description.
func TestRulesQuestionPromptListed(t *testing.T) {
	cs := connectWithConstitution(t, writeDocx(t, constitutionXML))

	p := listedPrompt(t, cs, rulesQuestion)
	if p == nil {
		t.Fatalf("prompt %s is not registered", rulesQuestion)
	}
	if len(p.Arguments) != 1 || p.Arguments[0].Name != "question" || !p.Arguments[0].Required {
		t.Errorf("arguments = %+v, want exactly one required \"question\"", p.Arguments)
	}
	if !strings.Contains(p.Description, "Example:") {
		t.Errorf("description %q has no \"Example:\"", p.Description)
	}
}

// The prompt embeds the constitution, then asks the model to quote the section it
// relies on and to say plainly when the document does not answer.
func TestRulesQuestionPrompt(t *testing.T) {
	cs := connectWithConstitution(t, writeDocx(t, constitutionXML))
	const question = "Can a team keep two players?"

	res, err := getPrompt(t, cs, rulesQuestion, map[string]string{"question": question})
	if err != nil {
		t.Fatalf("GetPrompt(%s): %v", rulesQuestion, err)
	}
	if len(res.Messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(res.Messages))
	}
	for i, m := range res.Messages {
		if m.Role != "user" {
			t.Errorf("message %d role = %q, want user", i, m.Role)
		}
	}

	doc, ok := res.Messages[0].Content.(*mcp.EmbeddedResource)
	if !ok {
		t.Fatalf("message 0 content is %T, want *mcp.EmbeddedResource", res.Messages[0].Content)
	}
	if doc.Resource == nil {
		t.Fatal("message 0 embeds no resource")
	}
	if doc.Resource.URI != constitutionURI || doc.Resource.MIMEType != "text/markdown" {
		t.Errorf("embedded URI/MIMEType = %q/%q, want %q/text/markdown",
			doc.Resource.URI, doc.Resource.MIMEType, constitutionURI)
	}
	if doc.Resource.Text != constitutionMD {
		t.Errorf("embedded text =\n%q\nwant\n%q", doc.Resource.Text, constitutionMD)
	}

	text, ok := res.Messages[1].Content.(*mcp.TextContent)
	if !ok {
		t.Fatalf("message 1 content is %T, want *mcp.TextContent", res.Messages[1].Content)
	}
	for _, want := range []string{question, constitutionURI, "Quote", "does not answer"} {
		if !strings.Contains(text.Text, want) {
			t.Errorf("instructions %q do not contain %q", text.Text, want)
		}
	}
}

// A missing or blank question is an error, not an empty prompt.
func TestRulesQuestionPromptInvalid(t *testing.T) {
	cs := connectWithConstitution(t, writeDocx(t, constitutionXML))

	tests := []struct {
		name     string
		args     map[string]string
		mentions string // the error must contain this, when non-empty
	}{
		{"missing question", map[string]string{}, ""},
		{"blank question", map[string]string{"question": "   "}, "question"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := getPrompt(t, cs, rulesQuestion, tt.args)
			if err == nil {
				t.Fatalf("GetPrompt(%v) = %+v, want an error", tt.args, res)
			}
			if tt.mentions != "" && !strings.Contains(err.Error(), tt.mentions) {
				t.Errorf("err = %v, want it to mention %q", err, tt.mentions)
			}
		})
	}
}

const rivalryReport = "rivalry_report"

// rivalryTools are the tools the rivalry_report prompt must name, as registered.
var rivalryTools = []string{"resolve_manager", "get_head_to_head", "query_game_splits"}

// rivalryNonTools are backticked words the prompt may use that are tool
// arguments or output fields, not tool names.
var rivalryNonTools = map[string]bool{
	"manager_a": true, "manager_b": true, "manager_id": true, "max_margin": true,
}

// backticked matches a snake_case word in backticks, e.g. `get_head_to_head`.
var backticked = regexp.MustCompile("`([a-z]+(?:_[a-z]+)+)`")

func rivalryText(t *testing.T, cs *mcp.ClientSession, a, b string) string {
	t.Helper()
	res, err := getPrompt(t, cs, rivalryReport, map[string]string{"manager_a": a, "manager_b": b})
	if err != nil {
		t.Fatalf("GetPrompt(%s): %v", rivalryReport, err)
	}
	if len(res.Messages) != 1 {
		t.Fatalf("got %d messages, want 1", len(res.Messages))
	}
	if res.Messages[0].Role != "user" {
		t.Errorf("message role = %q, want user", res.Messages[0].Role)
	}
	text, ok := res.Messages[0].Content.(*mcp.TextContent)
	if !ok {
		t.Fatalf("message content is %T, want *mcp.TextContent", res.Messages[0].Content)
	}
	return text.Text
}

// Definition of done: two required arguments and an example question. The
// prompt needs no constitution, so it is listed on a server without one.
func TestRivalryReportPromptListed(t *testing.T) {
	cs := connectFixture(t)

	p := listedPrompt(t, cs, rivalryReport)
	if p == nil {
		t.Fatalf("prompt %s is not registered", rivalryReport)
	}
	if len(p.Arguments) != 2 ||
		p.Arguments[0].Name != "manager_a" || !p.Arguments[0].Required ||
		p.Arguments[1].Name != "manager_b" || !p.Arguments[1].Required {
		t.Errorf("arguments = %+v, want required manager_a, manager_b", p.Arguments)
	}
	if !strings.Contains(p.Description, "Example:") {
		t.Errorf("description %q has no \"Example:\"", p.Description)
	}
}

// The prompt names its tools exactly as the server registers them: renaming a
// tool, or naming one that does not exist, fails here.
func TestRivalryReportPromptNamesRegisteredTools(t *testing.T) {
	cs := connectFixture(t)
	text := rivalryText(t, cs, "Michael", "Dave")

	tools, err := cs.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	registered := map[string]bool{}
	for _, tool := range tools.Tools {
		registered[tool.Name] = true
	}

	for _, name := range rivalryTools {
		if !registered[name] {
			t.Errorf("tool %s is not registered", name)
		}
		if !strings.Contains(text, "`"+name+"`") {
			t.Errorf("prompt does not name `%s`", name)
		}
	}
	for _, m := range backticked.FindAllStringSubmatch(text, -1) {
		if word := m[1]; !registered[word] && !rivalryNonTools[word] {
			t.Errorf("prompt names `%s`, which is not a registered tool", word)
		}
	}
}

// The prompt carries both names verbatim and tells the model how to use the tools.
func TestRivalryReportPrompt(t *testing.T) {
	cs := connectFixture(t)
	text := rivalryText(t, cs, "Michael", "Dave")

	for _, want := range []string{"Michael", "Dave", "scope", "max_margin", "candidates"} {
		if !strings.Contains(text, want) {
			t.Errorf("prompt %q does not contain %q", text, want)
		}
	}
}

// Playoff meetings come from scope "playoffs" (winners bracket only). Scope "all"
// adds losers-bracket and consolation games, which are not playoff meetings.
func TestRivalryReportPromptPlayoffScope(t *testing.T) {
	cs := connectFixture(t)
	text := rivalryText(t, cs, "Michael", "Dave")

	if !strings.Contains(text, `scope = "playoffs"`) {
		t.Errorf("prompt %q does not ask for scope = \"playoffs\"", text)
	}
	if strings.Contains(text, `scope = "all"`) {
		t.Errorf("prompt %q asks for scope = \"all\", which counts losers-bracket and consolation games as playoff meetings", text)
	}
}

// A missing or blank manager is an error, not an empty prompt.
func TestRivalryReportPromptInvalid(t *testing.T) {
	cs := connectFixture(t)

	tests := []struct {
		name     string
		args     map[string]string
		mentions string // the error must contain this, when non-empty
	}{
		{"missing both", map[string]string{}, ""},
		{"missing manager_b", map[string]string{"manager_a": "Michael"}, ""},
		{"blank manager_a", map[string]string{"manager_a": "  ", "manager_b": "Dave"}, "manager_a"},
		{"blank manager_b", map[string]string{"manager_a": "Michael", "manager_b": ""}, "manager_b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := getPrompt(t, cs, rivalryReport, tt.args)
			if err == nil {
				t.Fatalf("GetPrompt(%v) = %+v, want an error", tt.args, res)
			}
			if tt.mentions != "" && !strings.Contains(err.Error(), tt.mentions) {
				t.Errorf("err = %v, want it to mention %q", err, tt.mentions)
			}
		})
	}
}
