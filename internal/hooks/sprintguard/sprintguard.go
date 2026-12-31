// Package sprintguard is the sprint guard, a Claude Code PreToolUse hook run as
// `agi run hook sprint-guard` (Go only: it has no TypeScript counterpart). It is a copy of the prd
// guard (internal/hooks/prdguard) with a different boundary: while /sprint is the most recently
// invoked action in the transcript, tool calls run through Rules and the first rule that objects
// denies the call.
//
// A /sprint run may change only the plan repo that the last commit of the repository names. File tools may write the
// sprint pages (sprint-*.md) and roadmap.md in sprints/ and the PRDs in the folder of a product (their frontmatter), all of
// which must exist. The commands of agi that the sprint item owns make and remove pages, put tickets into a sprint and
// read (internal/commands), and the core command `guide`, which only prints, runs too. agi itself commits and pushes, so no git call that writes passes. Everything else the
// planning rules refuse is refused here too: writes elsewhere, writer sub-agents and T3 Code launch tools.
//
// Like the prd guard, unexpected hook input or an error outside a rule lets the call through,
// and the guard always exits 0. Other runtimes keep the text rule in the /sprint action.
package sprintguard

import (
	"io"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
	"github.com/elvisgastelum/agent-config/internal/hooks/prdguard"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// Name is the hook name: `agi run hook sprint-guard`.
const Name = "sprint-guard"

// Action is the slash command and skill that start a /sprint run.
const Action = "sprint"

// item is the catalog item whose read-only commands a run may use.
const item = "sprint"

// Host is what a run reads from its process.
type Host = planningguard.Host

const (
	// FileWriteDetail is the detail the file-write rule denies with.
	FileWriteDetail = "file writes are allowed only to the sprint pages (sprint-*.md) and roadmap.md in sprints/ of the plan repo, and to the PRDs in the prd_path of a product."
	// NewPageDetail is the detail a write to a page that does not exist is denied with.
	NewPageDetail = "a new sprint page is made with agi run sprint new, a new roadmap with agi run sprint roadmap, and a new PRD in a /prd session; then edit that file."
	// ShellWriteDetail is the detail the shell-write rule denies with.
	ShellWriteDetail = "shell commands may write no file: change the pages with the file tools, and make or remove one with agi run sprint new, roadmap and remove."
	// GitDetail is the detail a git call that is no read is denied with.
	GitDetail = "git may only read, such as git status, git diff and git log: agi commits and pushes the pages by itself with every agi command."
	// CLIDetail is the detail an agent-config call outside its allowed forms is denied with.
	CLIDetail = "agent-config runs only guide, run find, run products list --json, run company show --json, run sprint next, new, roadmap, backlog, take, drop, tally and remove, and run prd id, find, check and scan."
	// SettingsDetail is the detail a call is denied with when the plan repo it would work on is not the committed one.
	SettingsDetail = ".plans/settings.json names the plan repo: /sprint may not change it, and works only on the plan repo that the last commit of this repository names, in a file that is not a link."
)

// allowedNames are the only commands a /sprint Bash call may run. There is no mkdir, mv, cp,
// rm or touch: a /sprint run writes its files with the file tools and makes them with agi.
var allowedNames = []string{"cd", "git", "agent-config", "agi", "pwd", "ls", "cat", "head", "tail", "wc",
	"grep", "find", "echo", "printf", "test"}

var allowList = planningguard.NewAllowList(allowedNames...)

// NotAllowedDetail is the detail a command outside the allow-list is denied with.
func NotAllowedDetail(name string) string {
	return "the command " + name + " is not on the /sprint allow-list: Bash may run only " +
		strings.Join(allowedNames[:len(allowedNames)-1], ", ") + " and " + allowedNames[len(allowedNames)-1] + "."
}

// BlockMessage is the deny message every rule shares; detail is one sentence saying what was
// refused.
func BlockMessage(detail string) string {
	return "This session is running /sprint: " + detail + " /sprint writes only the sprint pages, the roadmap and the PRDs of the plan repo (agent-config run sprint next --json prints the folder of the pages, agent-config run products list --json the prd_path of each product). To do other work, start a fresh session (/clear or a new session)."
}

// ---------------------------------------------------------------- activation

// SprintActive reports whether /sprint is the most recent action in the JSONL transcript. The
// latest slash command the user typed decides: /sprint then /prd is inactive, /prd then /sprint
// is active. Maintenance commands do not count: /sprint then /compact is active. Lines that are
// not JSON are skipped.
func SprintActive(r io.Reader) bool {
	return planningguard.MostRecentAction(r, Action) == Action
}

func transcriptActive(path any) bool {
	return planningguard.MostRecentActionAt(path, Action) == Action
}

// ---------------------------------------------------------------- policy

// policy is what a run may do.
func policy() planningguard.Policy {
	return planningguard.Policy{
		Allowed: func(*planningguard.Guard, string, string) bool { return false },
		File:    file,
		Command: command,
	}
}

// file is Policy.File: a file tool may write a sprint page, the roadmap or a PRD that exists.
func file(g *planningguard.Guard, path, cwd string) string {
	clone, detail := g.CloneOf(path, cwd)
	if detail != "" {
		return detail
	}
	name, there := g.PageOf(filepath.Join(clone.Root, planrepo.SprintsDir), path, cwd)
	isPage := sprintFile(name)
	if !isPage {
		isPage, there = prdguard.Page(g, clone, path, cwd)
	}
	switch {
	case !isPage:
		return FileWriteDetail
	case !there:
		return NewPageDetail
	}
	return ""
}

// sprintFile reports whether name is a sprint page or the roadmap: roadmap.md or sprint-<name>.md, in any letter case.
func sprintFile(name string) bool {
	lower := strings.ToLower(name)
	return lower == "roadmap.md" || strings.HasPrefix(lower, "sprint-") && len(lower) > len("sprint-.md")
}

// command is Policy.Command: the command word must be on the allow-list, and a few commands have
// limits of their own.
func command(g *planningguard.Guard, c planningguard.Call) string {
	args := c.Args
	name, detail := allowList.Check(c.Word, NotAllowedDetail)
	if detail != "" {
		return detail
	}
	switch name {
	case "git":
		// GitCall refuses every call inside .plans/ and in a folder it cannot tell.
		_, sub, rest, detail := g.GitCall(args, c.Dir)
		if detail != "" || sub == "" {
			return detail
		}
		return planningguard.GitReads(sub, rest)
	case "agent-config", "agi":
		if planningguard.CLIWritesPages(args, item) {
			if !g.OwnPlanRepo(c.Dir) {
				return SettingsDetail
			}
			return ""
		}
		if !planningguard.CLIReads(args, item) {
			return CLIDetail
		}
	case "find":
		if planningguard.FindRuns(args) {
			return planningguard.FindDetail
		}
	case "printf", "test":
		// The planning guard's rule: zsh evaluates numeric printf arguments and test operands
		// as arithmetic, where NAME[$(cmd)] runs cmd.
		return planningguard.ArithCallDetail(name, args)
	}
	return ""
}

// ---------------------------------------------------------------- rules

// translate maps a planning rule's detail onto the sprint one.
func translate(rule planningguard.Rule) planningguard.Rule {
	return func(g *planningguard.Guard, input any) string {
		switch detail := rule(g, input); detail {
		case planningguard.FileWriteDetail:
			return FileWriteDetail
		case planningguard.ShellWriteDetail:
			return ShellWriteDetail
		case planningguard.GitWriteDetail:
			return GitDetail
		case planningguard.PlanRepoSettingsDetail:
			return SettingsDetail
		default:
			return detail
		}
	}
}

// Rules are the guard's rules in order.
var Rules = []planningguard.Rule{
	translate(planningguard.FileWriteRule),
	translate(planningguard.WriterAgentRule),
	translate(planningguard.T3LaunchRule),
	translate(planningguard.MCPWriteRule),
	translate(planningguard.ShellWriteRule),
}

// Run is the hook: it reads the hook JSON from stdin and writes the PreToolUse deny decision to
// stdout, or nothing to let the call through. Input that is not JSON, a transcript where
// /sprint is not the latest action, and any error outside a rule lets the call through. It always
// returns exit code 0.
func Run(stdin io.Reader, stdout io.Writer, h Host) (code int) {
	defer func() {
		if recover() != nil {
			code = 0
		}
	}()
	data, err := io.ReadAll(stdin)
	if err != nil {
		return 0
	}
	input, ok := planningguard.ParseInput(data)
	if !ok || !transcriptActive(planningguard.Field(input, "transcript_path")) {
		return 0
	}
	g := planningguard.NewWithPolicy(h, policy())
	for _, rule := range Rules {
		if detail := rule(g, input); detail != "" {
			planningguard.WriteDeny(stdout, BlockMessage(detail))
			return 0
		}
	}
	return 0
}
