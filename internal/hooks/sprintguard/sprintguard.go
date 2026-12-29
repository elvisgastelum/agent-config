// Package sprintguard is the sprint guard, a Claude Code PreToolUse hook run as
// `agi run hook sprint-guard` (Go only: it has no TypeScript counterpart). It is a copy of the prd
// guard (internal/hooks/prdguard) with a different boundary: while /sprint is the most recently
// invoked action in the transcript, tool calls run through Rules and the first rule that objects
// denies the call.
//
// A /sprint run may write only the sprint pages (sprint-*.md) and roadmap.md directly in the
// company.path of products.json, and the .md files under a product's prd_path (the PRD
// frontmatter), in checkouts that have an origin remote. It may commit there, and push there only
// when company.remote is set (an unset company.remote denies every push) and every push URL of
// origin names the owner's remote: company.remote for the company checkout, prd_remote for a PRD
// checkout (products.SameRemote decides). It runs `guide` and the read-only commands of agent-config that the sprint
// item owns (internal/commands): `run products list --json`, `run company show --json`,
// `run sprint next`, `run sprint tally --json` and `run prd id|find|check|scan`. Everything else the planning rules refuse is refused here too:
// writes elsewhere, writer sub-agents, T3 Code launch tools and history-changing git.
//
// Like the prd guard, unexpected hook input or an error outside a rule lets the call through,
// and the guard always exits 0. Other runtimes keep the text rule in the /sprint action.
package sprintguard

import (
	"io"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
	"github.com/elvisgastelum/agent-config/internal/products"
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
	FileWriteDetail = "file writes are allowed only to the sprint pages (sprint-*.md) and roadmap.md directly in company.path, and to the .md files in a product's prd_path, in checkouts that have an origin remote."
	// ShellWriteDetail is the detail the shell-write rule denies with.
	ShellWriteDetail = "shell commands may write only the sprint pages (sprint-*.md) and roadmap.md directly in company.path, and the .md files in a product's prd_path, in checkouts that have an origin remote."
	// GitDetail is the detail a git add, commit or push outside the allowed form is denied with.
	GitDetail = "git add, commit and push run only in the company.path checkout or a product's prd_path checkout that has an origin remote, and git push goes only to origin without force or delete; read forms such as git status, git diff and git log pass."
	// GitHistoryDetail is the detail any other history, branch or checked-out tree change is
	// denied with.
	GitHistoryDetail = "git may not change other history, branches or the checked-out tree; read forms such as git status, git diff and git log pass."
	// CLIDetail is the detail an agent-config call outside its read-only forms is denied with.
	CLIDetail = "agent-config runs only its read-only forms: guide, run products list --json, run company show --json, run sprint next, run sprint tally --json and run prd id, find, check and scan."
	// GitAloneDetail is the detail a git add, commit or push that shares its command with
	// anything but cd and git is denied with.
	GitAloneDetail = "git add, commit and push must run in a command of their own: only cd and git may share it, so run every other command in a separate call."
)

// allowedNames are the only commands a /sprint Bash call may run. Unlike /prd there is no
// mkdir, mv, cp, rm or touch: a /sprint run writes its files with the Write and Edit tools.
var allowedNames = []string{"cd", "git", "agent-config", "agi", "pwd", "ls", "cat", "head", "tail", "wc",
	"grep", "find", "echo", "printf", "test"}

var allowList = planningguard.NewAllowList(allowedNames...)

// CompanyRemoteUnsetDetail is the detail every git push is denied with when products.json has
// no company.remote: the sprint pages cannot be pushed, so no push of the run starts.
const CompanyRemoteUnsetDetail = "git push needs company.remote in products.json, and it is not set: the user sets remote in the company block of products.json (see docs/products.md)."

// CompanyRemoteMismatchDetail is the detail a git push from the company checkout is denied with
// when a push URL of origin does not name company.remote. origin is shown as host/path (no
// credentials), or as "an unsupported URL" when it has no such form.
func CompanyRemoteMismatchDetail(remote, origin string) string {
	return "git push goes only to company.remote (" + remote + "), and origin pushes to " + shownRemote(origin) + ": the user fixes the origin remote or company.remote (see docs/products.md)."
}

// shownRemote is origin as host/path, or "an unsupported URL".
func shownRemote(origin string) string {
	if key, ok := products.RemoteKey(origin); ok {
		return key
	}
	return "an unsupported URL"
}

// PRDRemoteUnsetDetail is the detail a git push is denied with when the product that owns the
// checkout has no prd_remote in products.json.
func PRDRemoteUnsetDetail(id string) string {
	return "git push needs the prd_remote of product " + id + " in products.json, and it is not set: the user sets it with agent-config run products set " + id + " --prd-remote <url> (see docs/products.md)."
}

// PRDRemoteMismatchDetail is the detail a git push is denied with when a push URL of origin
// does not name the product's prd_remote. origin is shown as host/path (no credentials), or as
// "an unsupported URL" when it has no such form.
func PRDRemoteMismatchDetail(id, remote, origin string) string {
	return "git push goes only to the prd_remote of product " + id + " (" + remote + "), and origin pushes to " + shownRemote(origin) + ": the user fixes the origin remote or prd_remote (see docs/products.md)."
}

// NotAllowedDetail is the detail a command outside the allow-list is denied with.
func NotAllowedDetail(name string) string {
	return "the command " + name + " is not on the /sprint allow-list: Bash may run only " +
		strings.Join(allowedNames[:len(allowedNames)-1], ", ") + " and " + allowedNames[len(allowedNames)-1] + "."
}

// BlockMessage is the deny message every rule shares; detail is one sentence saying what was
// refused.
func BlockMessage(detail string) string {
	return "This session is running /sprint: " + detail + " /sprint writes only the sprint page and roadmap in company.path (agent-config run company show --json) and the PRD frontmatter in a product's prd_path (agent-config run products list --json). To do other work, start a fresh session (/clear or a new session)."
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

// dirs are the folders of a run: loaded once, on first use. An owner with Company set is the
// company folder; the others are products' PRD folders.
type dirs struct {
	loaded bool
	list   []planningguard.Owner
	// companyRemote is company.remote from products.json; empty denies every push.
	companyRemote string
	// gitWrite is set once the shell check sees a git add, commit or push; others once it sees
	// any command but cd and git. Together they deny the command: whatever else runs beside a
	// git write could set up its environment (set -a with read or printf -v, source, ...).
	gitWrite, others bool
}

// get returns the company folder and every product's prd_path whose checkout has an origin
// remote. A products.json that cannot be loaded gives none, so everything is denied.
func (d *dirs) get(g *planningguard.Guard) []planningguard.Owner {
	if d.loaded {
		return d.list
	}
	d.loaded = true
	path, err := products.DefaultPath()
	if err != nil {
		return nil
	}
	file, err := products.Load(path)
	if err != nil {
		return nil
	}
	if c := file.Company; c != nil {
		d.companyRemote = c.Remote
		if c.Path != "" && g.HasOrigin(c.Path) {
			d.list = append(d.list, planningguard.Owner{ID: "company", Dir: c.Path, Remote: c.Remote, Company: true})
		}
	}
	for _, p := range file.Products {
		if p.PRDPath != "" && g.HasOrigin(p.PRDPath) {
			d.list = append(d.list, planningguard.Owner{ID: p.ID, Dir: p.PRDPath, Remote: p.PRDRemote})
		}
	}
	return d.list
}

// allowed reports whether path, resolved from cwd, is a file a /sprint run may write: a sprint
// page (sprint-*.md) or roadmap.md directly in the company folder, or a .md file strictly inside
// a PRD folder. No component may be .git.
func (d *dirs) allowed(g *planningguard.Guard, path, cwd string) bool {
	for _, f := range d.get(g) {
		rel, ok := g.Rel(f.Dir, path, cwd)
		if !ok || rel == "." || planningguard.HasGitComponent(rel) {
			continue
		}
		if f.Company && companyFile(rel) || !f.Company && strings.HasSuffix(strings.ToLower(rel), ".md") {
			return true
		}
	}
	return false
}

// companyFile reports whether rel, relative to the company folder, names a sprint page or the
// roadmap directly in it: roadmap.md or sprint-<name>.md, in any letter case.
func companyFile(rel string) bool {
	rel = filepath.ToSlash(rel)
	if strings.Contains(rel, "/") {
		return false
	}
	lower := strings.ToLower(rel)
	if lower == "roadmap.md" {
		return true
	}
	name, ok := strings.CutSuffix(lower, ".md")
	return ok && strings.HasPrefix(name, "sprint-") && len(name) > len("sprint-")
}

// inside reports whether folder's repository root is a qualified folder or inside one.
func (d *dirs) inside(g *planningguard.Guard, folder string) bool {
	return len(g.OwnersOf(d.get(g), folder)) > 0
}

// pushRemote checks a git push from dir: company.remote must be set (unset denies every push,
// PRD pushes too), every folder that owns the checkout must have its remote (company.remote or
// prd_remote), and every push URL of origin must name it (planningguard.Guard.PushDenial).
func (d *dirs) pushRemote(g *planningguard.Guard, dir string) string {
	owners := g.OwnersOf(d.get(g), dir)
	if len(owners) == 0 {
		return GitDetail
	}
	if d.companyRemote == "" {
		return CompanyRemoteUnsetDetail
	}
	return g.PushDenial(owners, dir,
		func(o planningguard.Owner) string {
			if o.Company {
				return ""
			}
			return PRDRemoteUnsetDetail(o.ID)
		},
		func(o planningguard.Owner, origin string) string {
			if o.Company {
				return CompanyRemoteMismatchDetail(o.Remote, origin)
			}
			return PRDRemoteMismatchDetail(o.ID, o.Remote, origin)
		})
}

// command is Policy.Command: the command word must be on the allow-list, and a few commands have
// limits of their own.
func (d *dirs) command(g *planningguard.Guard, c planningguard.Call) string {
	args := c.Args
	name, detail := allowList.Check(c.Word, NotAllowedDetail)
	if detail != "" {
		return detail
	}
	if name != "cd" && name != "git" {
		d.others = true
	}
	switch name {
	case "git":
		return d.git(g, args, c.Dir)
	case "agent-config", "agi":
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

// git checks git add, commit and push: they run only in a qualified checkout, and push goes only to
// origin. Every other subcommand must be one of the read forms.
// GitCall refuses all of them inside .plans/ and in a folder it cannot tell.
func (d *dirs) git(g *planningguard.Guard, args []string, dir string) string {
	folder, sub, rest, detail := g.GitCall(args, dir)
	if detail != "" || sub == "" {
		return detail
	}
	switch sub {
	case "add", "commit", "push":
		d.gitWrite = true
		if !d.inside(g, folder) || sub == "push" && !planningguard.PushAllowed(rest) {
			return GitDetail
		}
		if sub == "push" {
			return d.pushRemote(g, folder)
		}
		return ""
	}
	return planningguard.GitReads(sub, rest)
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
			return GitHistoryDetail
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
	d := &dirs{}
	g := planningguard.NewWithPolicy(h, planningguard.Policy{Allowed: d.allowed, Command: d.command})
	for _, rule := range Rules {
		if detail := rule(g, input); detail != "" {
			planningguard.WriteDeny(stdout, BlockMessage(detail))
			return 0
		}
	}
	if d.gitWrite && d.others {
		planningguard.WriteDeny(stdout, BlockMessage(GitAloneDetail))
	}
	return 0
}
