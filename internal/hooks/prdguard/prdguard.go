// Package prdguard is the prd guard, a Claude Code PreToolUse hook run as `agi run hook prd-guard`
// (Go only: it has no TypeScript counterpart). It is modelled on the planning guard and reuses
// its rules and shell checks with a different boundary: while /prd is the most recently invoked
// action in the transcript, tool calls run through Rules and the first rule that objects denies
// the call.
//
// A /prd run may write only the .md files inside the prd_path of a product in products.json whose
// checkout has an origin remote, commit there, push there only when every push URL of origin names the
// product's prd_remote (products.RemoteKey decides; an unset prd_remote denies every push),
// and run `guide` and the read-only commands of agent-config that the prd item owns (internal/commands):
// `run products list --json` and `run prd id|find|check|scan`. Everything else the planning rules refuse is refused
// here too: writes elsewhere, writer sub-agents, T3 Code launch tools and history-changing git.
//
// Like the planning guard, unexpected hook input or an error outside a rule lets the call
// through, and the guard always exits 0. Other runtimes keep the text rule in the /prd action.
package prdguard

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// Name is the hook name: `agi run hook prd-guard`.
const Name = "prd-guard"

// Action is the slash command and skill that start a /prd run.
const Action = "prd"

// item is the catalog item whose read-only commands a run may use.
const item = "prd"

// Host is what a run reads from its process.
type Host = planningguard.Host

const (
	// FileWriteDetail is the detail the file-write rule denies with.
	FileWriteDetail = "file writes are allowed only to the .md files inside a product's prd_path that has an origin remote."
	// ShellWriteDetail is the detail the shell-write rule denies with.
	ShellWriteDetail = "shell commands may write only the .md files inside a product's prd_path that has an origin remote."
	// GitDetail is the detail a git add, commit or push outside the allowed form is denied with.
	GitDetail = "git add, commit and push run only in a product's prd_path checkout that has an origin remote, and git push goes only to origin without force or delete; read forms such as git status, git diff and git log pass."
	// GitHistoryDetail is the detail any other history, branch or checked-out tree change is
	// denied with.
	GitHistoryDetail = "git may not change other history, branches or the checked-out tree; read forms such as git status, git diff and git log pass."
	// CLIDetail is the detail an agent-config call outside its read-only forms is denied with.
	CLIDetail = "agent-config runs only its read-only forms: guide, run products list --json and run prd id, find, check and scan."
	// GitAloneDetail is the detail a git add, commit or push that shares its command with
	// anything but cd and git is denied with.
	GitAloneDetail = "git add, commit and push must run in a command of their own: only cd and git may share it, so run every other command in a separate call."
)

// allowedNames are the only commands a /prd Bash call may run.
var allowedNames = []string{"cd", "git", "agent-config", "agi", "pwd", "ls", "cat", "head", "tail", "wc",
	"grep", "find", "mkdir", "mv", "cp", "rm", "touch", "echo", "printf", "test"}

var allowList = planningguard.NewAllowList(allowedNames...)

// PRDRemoteUnsetDetail is the detail a git push is denied with when the product that owns the
// checkout has no prd_remote in products.json.
func PRDRemoteUnsetDetail(id string) string {
	return "git push needs the prd_remote of product " + id + " in products.json, and it is not set: the user sets it with agent-config run products set " + id + " --prd-remote <url> (see docs/products.md)."
}

// PRDRemoteMismatchDetail is the detail a git push is denied with when a push URL of origin
// does not name the product's prd_remote. origin is shown as host/path (no credentials), or as
// "an unsupported URL" when it has no such form.
func PRDRemoteMismatchDetail(id, remote, origin string) string {
	shown := "an unsupported URL"
	if key, ok := products.RemoteKey(origin); ok {
		shown = key
	}
	return "git push goes only to the prd_remote of product " + id + " (" + remote + "), and origin pushes to " + shown + ": the user fixes the origin remote or prd_remote (see docs/products.md)."
}

// NotAllowedDetail is the detail a command outside the allow-list is denied with.
func NotAllowedDetail(name string) string {
	return "the command " + name + " is not on the /prd allow-list: Bash may run only " +
		strings.Join(allowedNames[:len(allowedNames)-1], ", ") + " and " + allowedNames[len(allowedNames)-1] + "."
}

// BlockMessage is the deny message every rule shares; detail is one sentence saying what was
// refused.
func BlockMessage(detail string) string {
	return "This session is running /prd: " + detail + " /prd writes only the PRD files in a product's prd_path from products.json (agent-config run products list --json). To do other work, start a fresh session (/clear or a new session)."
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

// dirs are the PRD folders of a run: loaded once, on first use.
type dirs struct {
	loaded bool
	list   []planningguard.Owner
	// gitWrite is set once the shell check sees a git add, commit or push; others once it sees
	// any command but cd and git. Together they deny the command: whatever else runs beside a
	// git write could set up its environment (set -a with read or printf -v, source, ...).
	gitWrite, others bool
}

// get returns every product whose prd_path checkout has an origin remote. A products.json that
// cannot be loaded gives none, so everything is denied.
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
	for _, p := range file.Products {
		if p.PRDPath != "" && g.HasOrigin(p.PRDPath) {
			d.list = append(d.list, planningguard.Owner{ID: p.ID, Dir: p.PRDPath, Remote: p.PRDRemote})
		}
	}
	return d.list
}

// allowed reports whether path, resolved from cwd, is a .md file strictly inside a qualified PRD
// folder. Any other name could build a bare repository (HEAD, config, objects/, refs/), and git
// runs the programs its config names. The name as written counts too, not only where it leads: mv
// replaces a symlink instead of writing through it. A folder is no .md file whatever its name: cp -r
// and mv would bring along all it holds, such as a repository /planning wrote under .plans/.
func (d *dirs) allowed(g *planningguard.Guard, path, cwd string) bool {
	if !markdown(path) {
		return false
	}
	for _, p := range d.get(g) {
		if rel, ok := g.Rel(p.Dir, path, cwd); ok && markdown(rel) && !planningguard.HasGitComponent(rel) && !folder(filepath.Join(p.Dir, rel)) {
			return true
		}
	}
	return false
}

// markdown reports whether path names a .md file, in any letter case.
func markdown(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".md")
}

// folder reports whether path is an existing folder, or something that cannot be read.
func folder(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		// ENOTDIR: WriteDetail also asks for b.md/a.md in cp a.md b.md, below a file.
		return !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR)
	}
	return info.IsDir()
}

// inside reports whether folder's repository root is a qualified PRD folder or inside one.
func (d *dirs) inside(g *planningguard.Guard, folder string) bool {
	return len(g.OwnersOf(d.get(g), folder)) > 0
}

// pushRemote checks a git push from folder: every product that owns the checkout must have a
// prd_remote, and every push URL of origin must name it (planningguard.Guard.PushDenial).
func (d *dirs) pushRemote(g *planningguard.Guard, folder string) string {
	owners := g.OwnersOf(d.get(g), folder)
	if len(owners) == 0 {
		return GitDetail
	}
	return g.PushDenial(owners, folder,
		func(o planningguard.Owner) string { return PRDRemoteUnsetDetail(o.ID) },
		func(o planningguard.Owner, origin string) string {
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
	case "cp", "mv", "rm", "touch", "mkdir":
		return g.WriteDetail(name, args, c.Dir)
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

// translate maps a planning rule's detail onto the prd one.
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
