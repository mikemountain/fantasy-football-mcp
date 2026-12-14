package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const rulesQuestionName = "rules_question"

const rulesQuestionDescription = `Answer a question about the league rules from the constitution, quoting the section
relied on, and saying plainly when the constitution does not answer it.
Example: "Can a team keep two players?"`

// registerRulesQuestionPrompt adds the rules_question prompt, which embeds the
// constitution at path.
func registerRulesQuestionPrompt(s *mcp.Server, path string) {
	s.AddPrompt(&mcp.Prompt{
		Name: rulesQuestionName, Title: "Rules question", Description: rulesQuestionDescription,
		Arguments: []*mcp.PromptArgument{{
			Name: "question", Description: "The rules question to answer.", Required: true,
		}},
	}, func(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		// Stub for the [red] commit.
		return &mcp.GetPromptResult{}, nil
	})
}
