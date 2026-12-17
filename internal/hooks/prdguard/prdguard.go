// Package prdguard is the prd guard, a Claude Code PreToolUse hook run as `agi hook prd-guard`
// (Go only: it has no TypeScript counterpart). It is modelled on the planning guard and reuses
// its rules and shell checks with a different boundary: while /prd is the most recently invoked
// action in the transcript, tool calls run through Rules and the first rule that objects denies
// the call.
//
// A /prd run may write only inside the prd_path of a product in products.json whose checkout
// has an origin remote, commit there, push there only when every push URL of origin names the
// product's prd_remote (products.RemoteKey decides; an unset prd_remote denies every push),
// and run the read-only forms of agent-config: `products list --json` and
// `prd id|find|check|scan`. Everything else the planning rules refuse is refused
// here too: writes elsewhere, writer sub-agents, T3 Code launch tools and history-changing git.
//
// Like the planning guard, unexpected hook input or an error outside a rule lets the call
// through, and the guard always exits 0. Other runtimes keep the text rule in the /prd action.
package prdguard

import (
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// Name is the hook name: `agi hook prd-guard`.
const Name = "prd-guard"

// Action is the slash command and skill that start a /prd run.
const Action = "prd"

// Host is what a run reads from its process.
type Host = planningguard.Host

const (
	// FileWriteDetail is the detail the file-write rule denies with.
	FileWriteDetail = "file writes are allowed only inside a product's prd_path that has an origin remote."
	// ShellWriteDetail is the detail the shell-write rule denies with.
	ShellWriteDetail = "shell commands may write only inside a product's prd_path that has an origin remote."
	// GitDetail is the detail a git add, commit or push outside the allowed form is denied with.
	GitDetail = "git add, commit and push run only in a product's prd_path checkout that has an origin remote, and git push goes only to origin without force or delete; read forms such as git status, git diff and git log pass."
	// GitHistoryDetail is the detail any other history, branch or checked-out tree change is
	// denied with.
	GitHistoryDetail = "git may not change other history, branches or the checked-out tree; read forms such as git status, git diff and git log pass."
	// CLIDetail is the detail an agent-config call outside its read-only forms is denied with.
	CLIDetail = "agent-config runs only its read-only forms: products list --json and prd id, find, check and scan."
	// UnknownCommandDetail is the detail a command whose name cannot be known is denied with.
	UnknownCommandDetail = "a command whose name comes from a variable or substitution cannot be checked."
	// GitAloneDetail is the detail a git add, commit or push that shares its command with
	// anything but cd and git is denied with.
	GitAloneDetail = "git add, commit and push must run in a command of their own: only cd and git may share it, so run every other command in a separate call."
	// GitEnvDetail is the detail a command that sets GIT_* variables is denied with.
	GitEnvDetail = "commands may not set GIT_*, HOME or XDG_* variables, build a variable name at run time, or use $'...' quoting."
	// PathCommandDetail is the detail a command run by path is denied with.
	PathCommandDetail = "commands run by path (./x, /usr/bin/x, dir/x) cannot be checked: name an allow-listed command instead."
	// EnvAssignDetail is the detail a command that sets a variable in command position, or
	// through printf -v, is denied with.
	EnvAssignDetail = "commands may not set variables such as PATH that change which program runs: run allow-listed commands without assignments."
	// FindDetail is the detail a find that runs a command or writes a file is denied with.
	FindDetail = "find may not run -exec, -execdir, -ok, -okdir, -delete, -fprint, -fprint0, -fprintf or -fls."
	// GitOutputDetail is the detail a git read form that writes a file (--output) or runs a
	// command (git grep -O or --open-files-in-pager) is denied with.
	GitOutputDetail = "git may not write files or run commands through --output, git grep -O or --open-files-in-pager."
	// TargetDirDetail is the detail a cp or mv with a target-directory option is denied with.
	TargetDirDetail = "cp and mv may not use -t or --target-directory: name the destination as the last operand."
	// CpLinkDetail is the detail a cp that makes links instead of copies is denied with.
	CpLinkDetail = "cp may not use -s, -l, --symbolic-link or --link: a link could send a later write outside the PRD folder."
)

// allowedNames are the only commands a /prd Bash call may run.
var allowedNames = []string{"cd", "git", "agent-config", "agi", "pwd", "ls", "cat", "head", "tail", "wc",
	"grep", "find", "mkdir", "mv", "cp", "rm", "touch", "echo", "printf", "test", "["}

var allowList = planningguard.NewAllowList(allowedNames...)

// PRDRemoteUnsetDetail is the detail a git push is denied with when the product that owns the
// checkout has no prd_remote in products.json.
func PRDRemoteUnsetDetail(id string) string {
	return "git push needs the prd_remote of product " + id + " in products.json, and it is not set: the user sets it with agent-config products set " + id + " --prd-remote <url> (see docs/products.md)."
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

// words is Policy.Words: the command word of every simple command must be on the allow-list.
func (d *dirs) words(_ *planningguard.Guard, texts []string, _ string) string {
	if detail := planningguard.LoopHeadDetail(texts); detail != "" {
		d.others = true
		return detail
	}
	v := allowList.Check(texts)
	switch v.Kind {
	case planningguard.KindNotListed:
		d.others = true
		return NotAllowedDetail(v.Name)
	case planningguard.KindPath:
		d.others = true
		return PathCommandDetail
	case planningguard.KindAssignment:
		d.others = true
		return EnvAssignDetail
	case planningguard.KindUnknown:
		d.others = true
		return UnknownCommandDetail
	}
	return ""
}

// BlockMessage is the deny message every rule shares; detail is one sentence saying what was
// refused.
func BlockMessage(detail string) string {
	return "This session is running /prd: " + detail + " /prd writes only the PRD files in a product's prd_path from products.json (agent-config products list --json). To do other work, start a fresh session (/clear or a new session)."
}

// ---------------------------------------------------------------- activation

var commandName = regexp.MustCompile(`<command-name>/([^<]+)</command-name>`)

// maintenance lists the built-in Claude Code slash commands that are not actions: they look
// after the session (its context, model, cost, settings) and never end a /prd run, so /prd
// then /compact stays active. Any other slash command, /brief or a plugin command, ends it.
var maintenance = map[string]bool{
	"add-dir": true, "agents": true, "bug": true, "clear": true, "compact": true, "config": true,
	"context": true, "cost": true, "doctor": true, "exit": true, "export": true, "feedback": true,
	"help": true, "hooks": true, "ide": true, "login": true, "logout": true, "mcp": true,
	"memory": true, "model": true, "output-style": true, "permissions": true,
	"privacy-settings": true, "release-notes": true, "resume": true, "rewind": true,
	"status": true, "statusline": true, "terminal-setup": true, "theme": true, "todos": true,
	"usage": true, "vim": true,
}

// tracker follows the transcript for the latest action: the latest slash command the user
// typed decides, maintenance commands aside. A Skill call of prd from the assistant counts as
// /prd, but a call of any other skill does not change it, so helper skills a /prd run loads do
// not end it.
type tracker struct{ last string }

// visit reads one transcript line; it never stops the scan.
func (t *tracker) visit(line []byte) bool {
	if !strings.Contains(string(line), "command-name") && !strings.Contains(string(line), "Skill") {
		return false
	}
	entry, ok := planningguard.ParseLine(line)
	if !ok {
		return false
	}
	// A compact summary retells earlier turns, command tags included; it is not a new action.
	if planningguard.Field(entry, "isMeta") == true || planningguard.Field(entry, "isCompactSummary") == true {
		return false
	}
	content := planningguard.Field(planningguard.Field(entry, "message"), "content")
	switch planningguard.Field(entry, "type") {
	case "user":
		if s, ok := content.(string); ok {
			for _, m := range commandName.FindAllStringSubmatch(s, -1) {
				if !maintenance[m[1]] {
					t.last = m[1]
				}
			}
		}
	case "assistant":
		items, _ := content.([]any)
		for _, item := range items {
			if planningguard.Field(item, "type") == "tool_use" && planningguard.Field(item, "name") == "Skill" &&
				planningguard.Field(planningguard.Field(item, "input"), "skill") == Action {
				t.last = Action
			}
		}
	}
	return false
}

// PRDActive reports whether /prd is the most recent action in the JSONL transcript. The latest
// slash command the user typed decides: /prd then /brief is inactive, /brief then /prd is
// active. Maintenance commands do not count: /prd then /compact is active. Lines that are not
// JSON are skipped.
func PRDActive(r io.Reader) bool {
	var t tracker
	planningguard.ScanTranscript(r, t.visit)
	return t.last == Action
}

func transcriptActive(path any) bool {
	var t tracker
	planningguard.ReadTranscript(path, t.visit)
	return t.last == Action
}

// ---------------------------------------------------------------- policy

// product is a qualified PRD folder and the product it belongs to.
type product struct{ id, dir, remote string }

// dirs are the PRD folders of a run: loaded once, on first use.
type dirs struct {
	loaded bool
	list   []product
	// gitWrite is set once the shell check sees a git add, commit or push; others once it sees
	// any command but cd and git. Together they deny the command: whatever else runs beside a
	// git write could set up its environment (set -a with read or printf -v, source, ...).
	gitWrite, others bool
}

// get returns every product whose prd_path checkout has an origin remote. A products.json that
// cannot be loaded gives none, so everything is denied.
func (d *dirs) get(g *planningguard.Guard) []product {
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
		if p.PRDPath == "" {
			continue
		}
		if url, err := g.Git(p.PRDPath, "config", "--get", "remote.origin.url"); err == nil && url != "" {
			d.list = append(d.list, product{p.ID, p.PRDPath, p.PRDRemote})
		}
	}
	return d.list
}

// allowed reports whether path, resolved from cwd, lies strictly inside a qualified PRD folder:
// the folder itself is never a write target.
func (d *dirs) allowed(g *planningguard.Guard, path, cwd string) bool {
	for _, p := range d.get(g) {
		if rel, ok := g.Rel(p.dir, path, cwd); ok && rel != "." && !hasGitComponent(rel) {
			return true
		}
	}
	return false
}

// hasGitComponent reports whether any component of rel is .git, in any letter case: a write
// there (hooks, config) would run code or move git elsewhere.
func hasGitComponent(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	return false
}

// inside reports whether folder's repository root is a qualified PRD folder or inside one.
func (d *dirs) inside(g *planningguard.Guard, folder string) bool {
	return len(d.owners(g, folder)) > 0
}

// owners returns the products whose qualified PRD folder holds folder's repository root, the
// most specific folder only: of nested prd_paths the deepest wins, and products that share it
// all own the checkout.
func (d *dirs) owners(g *planningguard.Guard, folder string) []product {
	root := g.RepoRoot(folder)
	var found []product
	best := -1
	for _, p := range d.get(g) {
		rel, ok := g.Rel(p.dir, root, folder)
		if !ok {
			continue
		}
		// A smaller rel means a deeper folder: count the components rel still has to walk.
		depth := 0
		if rel != "." {
			depth = len(strings.Split(filepath.ToSlash(rel), "/"))
		}
		switch {
		case best < 0 || depth < best:
			best, found = depth, []product{p}
		case depth == best:
			found = append(found, p)
		}
	}
	return found
}

// pushRemote checks a git push from folder: every product that owns the checkout must have a
// prd_remote, and every push URL of origin (pushurl and insteadOf rewrites applied, as git
// remote get-url --push --all reports them) must name it.
func (d *dirs) pushRemote(g *planningguard.Guard, folder string) string {
	owners := d.owners(g, folder)
	if len(owners) == 0 {
		return GitDetail
	}
	out, err := g.Git(g.RepoRoot(folder), "remote", "get-url", "--push", "--all", "origin")
	urls := slices.DeleteFunc(strings.Split(out, "\n"), func(s string) bool { return strings.TrimSpace(s) == "" })
	for _, p := range owners {
		if p.remote == "" {
			return PRDRemoteUnsetDetail(p.id)
		}
		if err != nil || len(urls) == 0 {
			return PRDRemoteMismatchDetail(p.id, p.remote, "")
		}
		for _, u := range urls {
			if !products.SameRemote(p.remote, strings.TrimSpace(u)) {
				return PRDRemoteMismatchDetail(p.id, p.remote, strings.TrimSpace(u))
			}
		}
	}
	return ""
}

// gitUnsafe are the git global options that can point git at other state.
var gitUnsafe = map[string]bool{
	"-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true,
	"--config-env": true, "--exec-path": true, "--super-prefix": true, "--bare": true,
}

// gitValueOptions take the next word as their value (all of them are unsafe but -C).
var gitValueOptions = map[string]bool{
	"-C": true, "-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true,
	"--config-env": true, "--super-prefix": true,
}

// pushOptions are the only options git push may carry.
var pushOptions = map[string]bool{
	"-u": true, "--set-upstream": true, "-q": true, "--quiet": true, "-v": true, "--verbose": true,
}

// readGit are the git subcommands that pass to the planning git checks: they read, or they
// are the branch, tag, stash and worktree forms those checks judge themselves.
var readGit = map[string]bool{
	"status": true, "diff": true, "log": true, "show": true, "rev-parse": true, "ls-files": true,
	"ls-tree": true, "cat-file": true, "blame": true, "describe": true, "shortlog": true,
	"grep": true, "rev-list": true, "show-ref": true, "check-ignore": true, "help": true,
	"version": true, "var": true, "branch": true, "tag": true, "stash": true, "worktree": true,
}

// configReadOptions are the options a read-only git config may carry; configQueryOptions are
// the ones that make it a read.
var (
	configReadOptions = map[string]bool{
		"--get": true, "--get-all": true, "--get-regexp": true, "--list": true, "-l": true,
		"--show-origin": true, "--name-only": true, "-z": true, "--null": true, "--local": true,
	}
	configQueryOptions = map[string]bool{
		"--get": true, "--get-all": true, "--get-regexp": true, "--list": true, "-l": true,
	}
)

// command is Policy.Command.
func (d *dirs) command(g *planningguard.Guard, name string, args []string, dir string) (string, bool) {
	if planningguard.Unknown(name) {
		d.others = true
		return UnknownCommandDetail, true
	}
	// Command names are matched in lower case without .exe: Git, GIT and git.exe are git.
	name = strings.TrimSuffix(strings.ToLower(name), ".exe")
	if !allowList[name] {
		d.others = true
		return NotAllowedDetail(name), true
	}
	if name != "cd" && name != "git" {
		d.others = true
	}
	switch name {
	case "cp", "mv":
		if hasTargetDir(args) {
			return TargetDirDetail, true
		}
		if name == "cp" && planningguard.HasLinkFlag(args) {
			return CpLinkDetail, true
		}
		return d.afterDashes(g, args, dir)
	case "rm", "touch", "mkdir":
		return d.afterDashes(g, args, dir)
	case "git":
		return d.git(g, args, dir)
	case "agent-config", "agi":
		return agentConfig(args), true
	case "find":
		for _, a := range args {
			if findForbidden[a] {
				return FindDetail, true
			}
		}
	case "printf", "test", "[":
		// The planning guard's rule: zsh evaluates numeric printf arguments and test operands
		// as arithmetic, where NAME[$(cmd)] runs cmd.
		if detail := planningguard.ArithCallDetail(name, args); detail != "" {
			return detail, true
		}
	}
	return "", false
}

// hasTargetDir reports whether args carry a target-directory option: a word starting with --t
// (any prefix of --target-directory) or a short-option cluster containing t. Words after a --
// end-of-options marker are operands.
func hasTargetDir(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if strings.HasPrefix(a, "--t") || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "t")) {
			return true
		}
	}
	return false
}

// afterDashes checks the words after the first -- of a writer: each is a write target that must
// lie inside a qualified PRD folder. Without a --, the planning writers judge the command.
func (d *dirs) afterDashes(g *planningguard.Guard, args []string, dir string) (string, bool) {
	for i, a := range args {
		if a != "--" {
			continue
		}
		for _, w := range args[i+1:] {
			if dir == "" || !d.allowed(g, w, dir) {
				return ShellWriteDetail, true
			}
		}
		break
	}
	return "", false
}

// findForbidden are the find actions that run a command or write a file.
var findForbidden = map[string]bool{
	"-exec": true, "-execdir": true, "-ok": true, "-okdir": true, "-delete": true,
	"-fprint": true, "-fprint0": true, "-fprintf": true, "-fls": true,
}

// git checks git add, commit and push: they run only in a qualified PRD checkout, and push goes
// only to origin. Read forms pass to the planning git rules; every other subcommand is denied.
func (d *dirs) git(g *planningguard.Guard, args []string, dir string) (string, bool) {
	if anyUnknown(args) {
		return GitDetail, true
	}
	folder, known, unsafe := dir, dir != "", false
	i := 0
	for ; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			break
		}
		switch {
		case arg == "-C":
			if i+1 >= len(args) {
				unsafe = true
				break
			}
			i++
			v := args[i]
			switch {
			case filepath.IsAbs(v):
				folder, known = v, true
			case known:
				folder = filepath.Join(folder, v)
			}
		case strings.HasPrefix(arg, "-C"), gitUnsafe[arg], strings.HasPrefix(arg, "-c"):
			unsafe = true
			if gitValueOptions[arg] {
				i++
			}
		case gitUnsafeEqual(arg):
			unsafe = true
		case gitValueOptions[arg]:
			i++
		}
	}
	if i >= len(args) {
		return "", false
	}
	sub, rest := args[i], args[i+1:]
	switch sub {
	case "add", "commit", "push":
		d.gitWrite = true
		if unsafe || !known || !d.inside(g, folder) {
			return GitDetail, true
		}
		if sub == "push" {
			if !pushAllowed(rest) {
				return GitDetail, true
			}
			if detail := d.pushRemote(g, folder); detail != "" {
				return detail, true
			}
		}
		return "", true
	}
	if gitWritesOrRuns(sub, rest) {
		return GitOutputDetail, true
	}
	switch {
	case unsafe:
		return GitHistoryDetail, true
	case readGit[sub]:
		return "", false
	case sub == "config" && configReads(rest), sub == "remote" && remoteReads(rest):
		return "", true
	}
	return GitHistoryDetail, true
}

// gitWritesOrRuns reports whether a git read form carries an option that writes a file
// (--output, also in the abbreviations git accepts) or, for git grep, runs a pager command
// (-O, also inside a cluster such as -nOless, and --open-files-in-pager).
func gitWritesOrRuns(sub string, rest []string) bool {
	for _, a := range rest {
		if strings.HasPrefix(a, "--out") {
			return true
		}
		if sub == "grep" && (strings.HasPrefix(a, "--op") || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "O"))) {
			return true
		}
	}
	return false
}

// configReads reports whether the words after `git config` only read: every option is a read
// option and one of them queries.
func configReads(rest []string) bool {
	query := false
	for _, a := range rest {
		if !strings.HasPrefix(a, "-") {
			continue
		}
		if !configReadOptions[a] {
			return false
		}
		query = query || configQueryOptions[a]
	}
	return query
}

// remoteReads reports whether the words after `git remote` only read.
func remoteReads(rest []string) bool {
	switch {
	case len(rest) == 0:
		return true
	case len(rest) == 1 && (rest[0] == "-v" || rest[0] == "--verbose" || rest[0] == "show"):
		return true
	case len(rest) == 2 && (rest[0] == "get-url" || rest[0] == "show") && !strings.HasPrefix(rest[1], "-"):
		return true
	}
	return false
}

// gitUnsafeEqual reports whether arg is an unsafe global option in its `--name=value` form.
func gitUnsafeEqual(arg string) bool {
	name, _, ok := strings.Cut(arg, "=")
	return ok && gitUnsafe[name]
}

func anyUnknown(words []string) bool {
	for _, w := range words {
		if planningguard.Unknown(w) {
			return true
		}
	}
	return false
}

// pushAllowed reports whether the words after `git push` push to origin without force, delete
// or a refspec that renames or deletes: only the listed options, origin as the first operand
// (required: a bare `git push` goes where the config says) and plain branch or tag names after it.
func pushAllowed(rest []string) bool {
	operands := 0
	for _, a := range rest {
		if strings.HasPrefix(a, "-") {
			if !pushOptions[a] {
				return false
			}
			continue
		}
		if operands == 0 {
			if a != "origin" {
				return false
			}
		} else if strings.HasPrefix(a, "+") || strings.Contains(a, ":") {
			return false
		}
		operands++
	}
	return operands > 0
}

// agentConfig checks an agent-config call: only the read-only forms pass.
func agentConfig(args []string) string {
	for _, a := range args {
		if a == "--help" || a == "-h" {
			return ""
		}
	}
	switch {
	case len(args) >= 2 && args[0] == "products" && args[1] == "list":
		if rest := args[2:]; len(rest) == 0 || (len(rest) == 1 && rest[0] == "--json") {
			return ""
		}
	case len(args) >= 2 && args[0] == "prd":
		switch args[1] {
		case "id", "find", "check", "scan":
			if !anyUnknown(args[2:]) {
				return ""
			}
		}
	}
	return CLIDetail
}

// ---------------------------------------------------------------- rules

// gitEnvRule denies a Bash command that mentions GIT_*: an assignment such as GIT_DIR=x would
// point git at other state.
func gitEnvRule(_ *planningguard.Guard, input any) string {
	if planningguard.Field(input, "tool_name") != "Bash" {
		return ""
	}
	command, _ := planningguard.Field(planningguard.Field(input, "tool_input"), "command").(string)
	// $'...' quoting writes any character by code: $'\x47IT_DIR' is GIT_DIR.
	if planningguard.HasAnsiQuote(command) {
		return GitEnvDetail
	}
	// Quotes and backslashes split a name the shell joins again: GI"T_DIR" is GIT_DIR.
	command = strings.NewReplacer("'", "", `"`, "", `\`, "").Replace(command)
	if strings.Contains(command, "GIT_") || strings.Contains(command, "HOME=") || strings.Contains(command, "XDG_") {
		return GitEnvDetail
	}
	// PATH= (also MANPATH=, GOPATH=) changes which program a command name runs.
	if strings.Contains(command, "PATH=") || strings.Contains(command, "PATH+=") {
		return EnvAssignDetail
	}
	// A variable before the first = builds an assignment name at run time: ${G}T_DIR=x.
	for _, field := range strings.Fields(command) {
		if eq := strings.IndexByte(field, '='); eq >= 0 && strings.Contains(field[:eq], "$") {
			return GitEnvDetail
		}
	}
	return ""
}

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
	gitEnvRule,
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
	g := planningguard.NewWithPolicy(h, planningguard.Policy{Allowed: d.allowed, Command: d.command, Words: d.words, Pre: planningguard.StrictPre})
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
