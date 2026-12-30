package loop

import (
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// The texts that a plan repo adds a section to. The planning package has its own names for the last two, which it
// cannot give to this one.
const (
	planningItem = "planning"
	// PlannerAgent is the target of the lines for the planner agents, which are no item of their own.
	PlannerAgent = "planner"
)

// PlanRepoTargets are the targets of PlanRepoSection.
func PlanRepoTargets() []string {
	return []string{content.Continue, content.Brief, planningItem, PlannerAgent}
}

type planRepoData struct {
	Server, Cont, ListPlans, SessionsTable, EpicPRURLColumn string
	Inbox, InboxShort, Sharing, WrittenStatus               string
	Claude, Brief, UnknownSession                           bool
}

// PlanRepoSection is what the text of target adds for a repository that is connected to a plan repo. The items that
// install the tools for one compose it into the texts of their scope, so other installs do not have it.
func PlanRepoSection(target string, rt tiers.Runtime) (string, bool) {
	d := planRepoData{
		Sharing: strings.TrimSpace(content.MustRender("loop/plan-repo-sharing.md.tmpl", nil)),
		Server:  content.MCPServer, ListPlans: strings.Replace(ListPlans, " --project <main checkout root>", "", 1),
		Cont: "`/" + content.Continue + "`", SessionsTable: SessionsTable, EpicPRURLColumn: EpicPRURLColumn,
		WrittenStatus: WrittenStatus,
		Inbox:         "Call the `inbox` tool of the `" + content.MCPServer + "` MCP server, or run `agi run inbox`,",
		InboxShort:    "call the `inbox` tool of the `" + content.MCPServer + "` MCP server",
		Claude:        rt == tiers.Claude, Brief: target == content.Brief,
		UnknownSession: rt == tiers.OpenCode || rt == tiers.Pi,
	}
	if rt == tiers.Codex {
		d.Cont = "`$" + content.Continue + "`"
	}
	if rt == tiers.Claude {
		d.Inbox = "Run `agi run inbox`"
		d.InboxShort = "run `agi run inbox`"
	}
	var file string
	switch target {
	case content.Continue, content.Brief:
		file = "loop/plan-repo.md.tmpl"
	case planningItem:
		file = "loop/plan-repo-planning.md.tmpl"
	case PlannerAgent:
		file = "loop/plan-repo-planner.md.tmpl"
	default:
		return "", false
	}
	return strings.TrimSpace(content.MustRender(file, d)), true
}
