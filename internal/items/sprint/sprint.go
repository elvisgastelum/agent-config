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

// SprintGuardName is the sprint guard hook's name, run as `agi run hook sprint-guard`.
const SprintGuardName = "sprint-guard"

// description is the action's summary.
const description = "Plan a sprint from the ready PRDs, report its progress from the tracker, and close it with its velocity: PRD frontmatter and the sprint page, checked, committed and pushed."

// hint is the action's argument hint.
const hint = "[plan | status | close] [<sprint label>]"

// claudeQuestionTool is Claude's tool for asking the user a question with options.
const claudeQuestionTool = "AskUserQuestion"

const (
	actionTemplate         = "sprint/sprint.md.tmpl"
	pageTemplate           = "sprint/templates/sprint.md.tmpl"
	roadmapTemplate        = "sprint/templates/roadmap.md.tmpl"
	partnerSummaryTemplate = "sprint/templates/partner-summary.md.tmpl"
)

// PageTemplate returns the sprint page template, in Spanish, with the partner summary injected.
func PageTemplate() string {
	return content.MustRender(pageTemplate, pageData{
		PartnerSummary: strings.TrimRight(PartnerSummaryTemplate(), "\n"),
	})
}

// RoadmapTemplate returns the roadmap file template, in Spanish.
func RoadmapTemplate() string { return content.MustRender(roadmapTemplate, nil) }

// PartnerSummaryTemplate returns the partner summary block the sprint page ends with, in Spanish.
func PartnerSummaryTemplate() string { return content.MustRender(partnerSummaryTemplate, nil) }

type pageData struct {
	PartnerSummary string
}

type sprintData struct {
	Part, Frontmatter, Args, Ask, Scribe, ScribeCall string
	Page, Roadmap                                    string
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
		Args:        args, Ask: ask, Page: PageTemplate(), Roadmap: RoadmapTemplate(),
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
// both the action and its Kaneo section, so it is one output; the page, roadmap and partner
// summary templates are one each.
func Outputs() []content.Output {
	const kind = content.Kind("text")
	return []content.Output{
		{Kind: kind, Name: "sprintMarkdown", Template: actionTemplate},
		{Kind: kind, Name: "sprintPageTemplate", Template: pageTemplate},
		{Kind: kind, Name: "sprintRoadmapTemplate", Template: roadmapTemplate},
		{Kind: kind, Name: "sprintPartnerSummaryTemplate", Template: partnerSummaryTemplate},
	}
}
