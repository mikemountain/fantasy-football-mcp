package mcpserver

import (
	"context"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const rulesQuestionName = "rules_question"

const rulesQuestionDescription = `Answer a question about the league rules from the constitution, quoting the section
relied on, and saying plainly when the constitution does not answer it.
Example: "Can a team keep two players?"`

// rulesQuestionInstructions follows the embedded constitution; the question is appended.
const rulesQuestionInstructions = `The league constitution (` + constitutionURI + `) is attached above. Answer the question below from it alone.

- Quote the section you rely on: give its heading and the exact sentence or sentences, in quotation marks.
- If the constitution does not answer the question, say plainly that the constitution does not answer it. Do not guess, and do not fill the gap with general fantasy football conventions.
- Keep the answer short: the ruling first, then the quote.

Question: `

// registerRulesQuestionPrompt adds the rules_question prompt, which embeds the
// constitution at path.
func registerRulesQuestionPrompt(s *mcp.Server, path string) {
	s.AddPrompt(&mcp.Prompt{
		Name: rulesQuestionName, Title: "Rules question", Description: rulesQuestionDescription,
		Arguments: []*mcp.PromptArgument{{
			Name: "question", Description: "The rules question to answer.", Required: true,
		}},
	}, func(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		// A missing argument is rejected by the SDK; a blank one is caught here.
		question := strings.TrimSpace(req.Params.Arguments["question"])
		if question == "" {
			return nil, errors.New("rules_question: question must not be blank")
		}
		contents, err := constitutionContents(path)
		if err != nil {
			return nil, err
		}
		return &mcp.GetPromptResult{
			Description: "Answer a rules question from the league constitution.",
			Messages: []*mcp.PromptMessage{
				{Role: "user", Content: &mcp.EmbeddedResource{Resource: contents}},
				{Role: "user", Content: &mcp.TextContent{Text: rulesQuestionInstructions + question}},
			},
		}, nil
	})
}
