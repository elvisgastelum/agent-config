// Package prd holds the prd catalog item (Go only): a manual-only action that interviews the
// tech lead about what a partner asked for and writes the PRD file into the product's checkout.
// The texts render from content/prd.
package prd

import (
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gueypaction"
	"github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// PRD is the item's id and the action's name.
const PRD = "prd"

// PRDGuardName is the prd guard hook's name, run as `agi run hook prd-guard`.
const PRDGuardName = "prd-guard"

// description is the action's summary.
const description = "Interview you about what a partner asked for and write the PRD file into the product's checkout: business rules with examples, SaaS scope, edge cases, open questions and decisions, checked and committed."

// hint is the action's argument hint.
const hint = "[<product id> | <PRD id or file>]"

// claudeQuestionTool is Claude's tool for asking the user a question with options.
const claudeQuestionTool = "AskUserQuestion"

// roundSize is the most questions one round asks.
const roundSize = 4

const (
	actionTemplate   = "prd/prd.md.tmpl"
	prdTemplate      = "prd/templates/prd.md.tmpl"
	planningTemplate = "prd/planning.md.tmpl"
	designTemplate   = "prd/design.md.tmpl"
)

// Template returns the PRD file template, in Spanish.
func Template() string { return content.MustRender(prdTemplate, nil) }

type prdData struct {
	Frontmatter, Args, Cmd, Ask, ReviewCall, Reviewer, Template string
	RoundSize                                                   int
}

// PRDMarkdown returns the action's text for a runtime.
func PRDMarkdown(runtime tiers.Runtime) string {
	cmd := gueypaction.ActionCommand(runtime, PRD)
	args := "Argument: `$ARGUMENTS`."
	if runtime == tiers.Codex {
		args = "Argument: the user's message after `" + cmd + "`."
	}
	ask := "in one message, numbered, with lettered options"
	if runtime == tiers.Claude {
		ask = "with the " + claudeQuestionTool + " tool"
	}
	reviewer := planning.PlannerName(tiers.Deep)
	return content.MustRender(actionTemplate, prdData{
		Frontmatter: gueypaction.ActionFrontmatter(runtime, PRD, description, hint),
		Args:        args, Cmd: cmd, Ask: ask, RoundSize: roundSize,
		ReviewCall: content.Call(runtime, reviewer), Reviewer: reviewer, Template: Template(),
	}) + "\n"
}

// PlanningSection returns the lines prd adds to the planning action: how /planning takes a
// ready PRD as its input.
func PlanningSection(runtime tiers.Runtime) string {
	return strings.TrimRight(content.MustRender(planningTemplate, planningData{
		Cmd:    gueypaction.ActionCommand(runtime, planning.Planning),
		PRDCmd: gueypaction.ActionCommand(runtime, PRD),
	}), "\n")
}

type planningData struct{ Cmd, PRDCmd string }

// DesignSection returns the lines prd adds to the design-source-of-truth skill: a ticket's PRD
// rules join its design trace, its status is read from the PRD file at run time, and FigCraft
// links in the PRD resolve against the design root that products list prints.
func DesignSection(runtime tiers.Runtime) string {
	return strings.TrimRight(content.MustRender(designTemplate, designData{
		PRDCmd: gueypaction.ActionCommand(runtime, PRD),
	}), "\n")
}

type designData struct{ PRDCmd string }

// Outputs lists every text the prd item renders from content/prd.
func Outputs() []content.Output {
	const kind = content.Kind("text")
	return []content.Output{
		{Kind: kind, Name: "prdMarkdown", Template: actionTemplate},
		{Kind: kind, Name: "prdTemplate", Template: prdTemplate},
		{Kind: kind, Name: "prdPlanningSection", Template: planningTemplate},
		{Kind: kind, Name: "prdDesignSection", Template: designTemplate},
	}
}
