// Package sprint holds the sprint catalog item (Go only): a manual-only action that plans a
// sprint from the ready PRDs, reports its progress from the tracker and closes it with its
// velocity. The text renders from content/sprint.
package sprint

import (
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gueypaction"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// Sprint is the item's id and the action's name.
const Sprint = "sprint"

// description is the action's summary.
const description = "Plan a sprint from the ready PRDs, report its progress from the tracker, and close it with its velocity: PRD frontmatter and the sprint page, checked, committed and pushed."

// hint is the action's argument hint.
const hint = "[plan | status | close] [<sprint label>]"

// claudeQuestionTool is Claude's tool for asking the user a question with options.
const claudeQuestionTool = "AskUserQuestion"

const actionTemplate = "sprint/sprint.md.tmpl"

type sprintData struct {
	Part, Frontmatter, Args, Ask, Scribe, ScribeCall string
}

// SprintMarkdown returns the action's text for a runtime, without any tracker section.
func SprintMarkdown(runtime tiers.Runtime) string {
	cmd := gueypaction.ActionCommand(runtime, Sprint)
	args := "Argument: `$ARGUMENTS`."
	if runtime == tiers.Codex {
		args = "Argument: the user's message after `" + cmd + "`."
	}
	ask := "in one message, numbered, with lettered options"
	if runtime == tiers.Claude {
		ask = "with the " + claudeQuestionTool + " tool"
	}
	return content.MustRender(actionTemplate, sprintData{
		Frontmatter: gueypaction.ActionFrontmatter(runtime, Sprint, description, hint),
		Args:        args, Ask: ask,
	}) + "\n"
}

// KaneoSection returns the lines kaneo adds to the action: how the tracker steps go through
// the scribe agent.
func KaneoSection(runtime tiers.Runtime) string {
	return strings.TrimRight(content.MustRender(actionTemplate, sprintData{
		Part: "kaneo", Scribe: content.Scribe, ScribeCall: content.Call(runtime, content.Scribe),
	}), "\n")
}

// Outputs lists every text the sprint item renders from content/sprint. One template renders
// both the action and its Kaneo section, so it is one output.
func Outputs() []content.Output {
	return []content.Output{
		{Kind: content.Kind("text"), Name: "sprintMarkdown", Template: actionTemplate},
	}
}
