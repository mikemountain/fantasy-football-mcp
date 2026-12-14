package mcpserver_test

import (
	"context"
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
