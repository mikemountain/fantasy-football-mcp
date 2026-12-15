package mcpserver

import (
	"context"
	"errors"
	"fmt"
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

const rivalryReportName = "rivalry_report"

const rivalryReportDescription = `Write a short rivalry report on two managers from their head-to-head record and game splits,
regular season by default with playoff meetings noted separately.
Example: "How has Mike done against Dave?"`

// rivalryReportInstructions is formatted with manager_a, then manager_b. Tool
// names are in backticks and must match the registered names.
const rivalryReportInstructions = "Write a rivalry report on %q (manager A) and %q (manager B) of this fantasy football league.\n\n" +
	"1. Call `resolve_manager` for each name. If a name matches several managers, stop and ask which one is meant, " +
	"listing the candidates. If a name matches nobody, say so and stop. If both names resolve to the same `manager_id`, say so and stop.\n" +
	"2. Call `get_head_to_head` with manager = A and opponent = B (regular season, the default), " +
	"then again with scope = \"playoffs\" for their playoff meetings (winners bracket only).\n" +
	"3. Call `query_game_splits` for A with opponent = B, then again with `max_margin` = 5 for their close games.\n" +
	"4. Write the report in about 150 words: the record (a tie counts as half a win), the point differential, " +
	"each manager's biggest win over the other, the close-game record and any playoff meetings.\n\n" +
	"Use only numbers the tools returned. Do not predict future games: there is no projection data."

// registerRivalryReportPrompt adds the rivalry_report prompt. It needs neither
// the database nor the constitution: the model makes the tool calls.
func registerRivalryReportPrompt(s *mcp.Server) {
	s.AddPrompt(&mcp.Prompt{
		Name: rivalryReportName, Title: "Rivalry report", Description: rivalryReportDescription,
		Arguments: []*mcp.PromptArgument{
			{Name: "manager_a", Description: "The first manager: name, Sleeper display name or username.", Required: true},
			{Name: "manager_b", Description: "The second manager: name, Sleeper display name or username.", Required: true},
		},
	}, func(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		// Missing arguments are rejected by the SDK; blank ones are caught here.
		a := strings.TrimSpace(req.Params.Arguments["manager_a"])
		b := strings.TrimSpace(req.Params.Arguments["manager_b"])
		if a == "" {
			return nil, errors.New("rivalry_report: manager_a must not be blank")
		}
		if b == "" {
			return nil, errors.New("rivalry_report: manager_b must not be blank")
		}
		return &mcp.GetPromptResult{
			Description: "Write a rivalry report on two managers.",
			Messages: []*mcp.PromptMessage{
				{Role: "user", Content: &mcp.TextContent{Text: fmt.Sprintf(rivalryReportInstructions, a, b)}},
			},
		}, nil
	})
}
