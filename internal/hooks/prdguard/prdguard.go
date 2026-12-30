// Package prdguard is the prd guard, a Claude Code PreToolUse hook run as `agi run hook prd-guard`
// (Go only: it has no TypeScript counterpart). It is modelled on the planning guard and reuses
// its rules and shell checks with a different boundary: while /prd is the most recently invoked
// action in the transcript, tool calls run through Rules and the first rule that objects denies
// the call.
//
// A /prd run may change only the PRDs of the plan repo that the last commit of the repository names. File tools
// may write a page that exists in the folder of a product, and the commands of agi that the prd item owns make,
// remove, find and check pages (internal/commands). agi itself commits and pushes, so no git call that writes
// passes. The core command `guide`, which only prints, runs too. Everything else the planning rules refuse is refused here too: writes elsewhere, writer
// sub-agents and T3 Code launch tools.
//
// Like the planning guard, unexpected hook input or an error outside a rule lets the call
// through, and the guard always exits 0. Other runtimes keep the text rule in the /prd action.
package prdguard

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// Name is the hook name: `agi run hook prd-guard`.
const Name = "prd-guard"

// Action is the slash command and skill that start a /prd run.
const Action = "prd"

// item is the catalog item whose commands a run may use.
const item = "prd"

// Host is what a run reads from its process.
type Host = planningguard.Host

const (
	// FileWriteDetail is the detail the file-write rule denies with.
	FileWriteDetail = "file writes are allowed only to the PRDs in the prd_path of a product of the plan repo."
	// NewPageDetail is the detail a write to a PRD that does not exist is denied with.
	NewPageDetail = "a new PRD is made with agi run prd new <product> <slug>, which gives it an id and shares it; then edit that file."
	// ShellWriteDetail is the detail the shell-write rule denies with.
	ShellWriteDetail = "shell commands may write no file: change a PRD with the file tools, and make or remove one with agi run prd new and agi run prd remove."
	// GitDetail is the detail a git call that is no read is denied with.
	GitDetail = "git may only read, such as git status, git diff and git log: agi commits and pushes the PRDs by itself with every agi command."
	// CLIDetail is the detail an agent-config call outside its allowed forms is denied with.
	CLIDetail = "agent-config runs only guide, run products list --json and run prd new, remove, id, find, check and scan."
	// SettingsDetail is the detail a call is denied with when the plan repo it would work on is not the committed one.
	SettingsDetail = ".plans/settings.json names the plan repo: /prd may not change it, and works only on the plan repo that the last commit of this repository names, in a file that is not a link."
)

// allowedNames are the only commands a /prd Bash call may run.
var allowedNames = []string{"cd", "git", "agent-config", "agi", "pwd", "ls", "cat", "head", "tail", "wc",
	"grep", "find", "echo", "printf", "test"}

var allowList = planningguard.NewAllowList(allowedNames...)

// NotAllowedDetail is the detail a command outside the allow-list is denied with.
func NotAllowedDetail(name string) string {
	return "the command " + name + " is not on the /prd allow-list: Bash may run only " +
		strings.Join(allowedNames[:len(allowedNames)-1], ", ") + " and " + allowedNames[len(allowedNames)-1] + "."
}

// BlockMessage is the deny message every rule shares; detail is one sentence saying what was
// refused.
func BlockMessage(detail string) string {
	return "This session is running /prd: " + detail + " /prd writes only the PRDs of the plan repo, in the prd_path of a product (agent-config run products list --json). To do other work, start a fresh session (/clear or a new session)."
}

// ---------------------------------------------------------------- activation

// PRDActive reports whether /prd is the most recent action in the JSONL transcript. The latest
// slash command the user typed decides: /prd then /brief is inactive, /brief then /prd is
// active. Maintenance commands do not count: /prd then /compact is active. Lines that are not
// JSON are skipped.
func PRDActive(r io.Reader) bool {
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

// file is Policy.File: a file tool may write a PRD that exists, which is a .md file directly in the folder of a
// product that the settings of the plan repo list.
func file(g *planningguard.Guard, path, cwd string) string {
	clone, detail := g.CloneOf(path, cwd)
	if detail != "" {
		return detail
	}
	settings, _, err := planrepo.Load(clone.Root)
	if err != nil {
		return FileWriteDetail
	}
	for _, p := range settings.Products {
		dir := filepath.Join(clone.Root, planrepo.PRDsDir, p.ID)
		rel, ok := g.Rel(dir, path, cwd)
		if !ok || filepath.Base(rel) != rel || strings.HasPrefix(rel, ".") || !markdown(rel) || !markdown(path) {
			continue
		}
		if st, err := os.Lstat(filepath.Join(dir, rel)); err != nil || !st.Mode().IsRegular() {
			return NewPageDetail
		}
		return ""
	}
	return FileWriteDetail
}

// markdown reports whether path names a .md file, in any letter case.
func markdown(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".md")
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

// translate maps a planning rule's detail onto the prd one.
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
	translate(planningguard.ShellWriteRule),
}

// Run is the hook: it reads the hook JSON from stdin and writes the PreToolUse deny decision to
// stdout, or nothing to let the call through. Input that is not JSON, a transcript where /prd
// is not the latest action, and any error outside a rule lets the call through. It always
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
