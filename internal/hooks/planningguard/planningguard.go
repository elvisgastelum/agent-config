// Package planningguard is the planning guard, a Claude Code PreToolUse hook (Write, Edit,
// MultiEdit, NotebookEdit, Bash, Agent, Task, the T3 Code launch tools and the tools of agi's MCP server) run as
// `agi run hook planning-guard`. It is a port of assets/planning-guard.mjs from agent-config v0.26.0 and must
// keep its behaviour: the recorded fixtures under testdata/hooks are the parity test.
//
// It holds a /planning session to planning: once the transcript shows /planning was started
// (a /planning command or a planning Skill call, scanned from the first line, so a compact, a
// later /continue or a resume keeps it on) and no /prd or /sprint the user typed came after it
// (their guards take over then), tool calls run through Rules and the first rule that objects denies the call:
//
//   - FileWriteRule: file edits are denied unless they land under .plans/ at the repository root;
//   - WriterAgentRule: sub-agents on the writer denylist, or started without subagent_type;
//   - T3LaunchRule: T3 Code tools that start a child agent, a thread, a worktree or a scheduled run;
//   - MCPWriteRule: the tools of agi's own MCP server that are not known to only read;
//   - ShellWriteRule: Bash commands that are not on the planning allow-list (policy.go), that
//     are not in one of its forms (grammar.go), that write outside .plans/ (redirects, known
//     writing commands) or that change git history, branches or the checked-out tree.
//
// Unexpected hook input or an error outside a rule lets the call through: the guard never
// breaks a session, so it always exits 0. Inside a rule, a malformed call it guards (no file
// path, no subagent_type, no command) or any error fails closed and is denied.
//
// The guard prints no notice, writes no file and reaches no network. It runs only git, with GIT_*
// variables removed: `git rev-parse --show-toplevel` to find the repository root, as the TypeScript
// guard does, and in a repository connected to a plan repo `git cat-file` to read the committed
// settings (planrepo.go).
package planningguard

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitsafe"
)

// Name is the hook name: `agi run hook planning-guard`.
const Name = "planning-guard"

// Host is what a run reads from its process.
type Host struct {
	// Environ returns the whole environment as KEY=value pairs; git runs with it, GIT_* removed.
	Environ func() []string
	// Getwd returns the process working directory (process.cwd()).
	Getwd func() (string, error)
	// DataDir returns agi's data folder (paths.DataDir), which holds the managed clones of plan
	// repos. Nil turns the exception for them off.
	DataDir func() string
}

// Guard is one hook run: the host plus what the run has already worked out.
type Guard struct {
	host Host
	// roots caches topLevel by folder: one git run per folder per hook run.
	roots map[string]string
	// policy is the boundary the write checks apply; New gives planning's allow-list policy.
	policy Policy
	// cdSeen and agiSeen are set once the planning policy sees a cd, and an agi run query or agi run plan:
	// the two may not share a command.
	cdSeen, agiSeen bool
	// start is the folder a Bash call starts in: its repository's .plans/ is the one that may be
	// written, wherever a cd goes.
	start string
	// moved is set once a Bash call ran a mv: links and folders may then stand where the guard saw
	// none, so only reads may follow.
	moved bool
}

// Policy is what a guard lets a session do: planning, /prd and /sprint each have one, over the
// same command grammar and write checks.
type Policy struct {
	// Allowed reports whether a write to path, resolved from cwd, may pass. Nil means
	// UnderPlans.
	Allowed func(g *Guard, path, cwd string) bool
	// Command judges every simple command of a Bash call, in order: "" passes, anything else is
	// the detail it is denied with. It must refuse the commands it does not know. Redirects and
	// the form of a cd are judged by the guard.
	Command func(g *Guard, c Call) (detail string)
	// File judges a file tool's write that Allowed refused: "" passes, anything else is the detail
	// it is denied with. Shell writes never reach it. Nil denies.
	File func(g *Guard, path, cwd string) (detail string)
}

// New returns a guard for one hook run with planning's policy: Bash runs only the commands on
// the planning allow-list, and writes land only under .plans/.
func New(h Host) *Guard {
	return NewWithPolicy(h, planningPolicy())
}

// NewWithPolicy returns a guard for one hook run that checks writes against p.
func NewWithPolicy(h Host, p Policy) *Guard {
	return &Guard{host: h, roots: map[string]string{}, policy: p}
}

// allowed reports whether a write to path, resolved from cwd, passes the guard's policy.
func (g *Guard) allowed(path, cwd string) bool {
	if g.policy.Allowed != nil {
		return g.policy.Allowed(g, path, cwd)
	}
	return g.UnderPlans(path, cwd)
}

// Field is the JavaScript `v?.[key]` for decoded hook JSON: only objects have fields.
func Field(v any, key string) any { return get(v, key) }

// InputCwd is the hook input's cwd, or the process working directory when it has none. It
// panics when that is gone; rules run it inside their fail-closed recovery.
func (g *Guard) InputCwd(input any) string { return g.inputCwd(input) }

// Rule returns a detail sentence to deny the call, or "" to let it pass.
type Rule func(g *Guard, input any) string

// Rules are the guard's rules in order (RULES). Git history and branch changes are part of the
// shell rule.
var Rules = []Rule{FileWriteRule, WriterAgentRule, T3LaunchRule, MCPWriteRule, ShellWriteRule}

// thrown carries a JavaScript throw (process.cwd() failing) to the rule that catches it.
type thrown struct{ err error }

// guarded runs a rule body the way the TypeScript `try { ... } catch { return detail; }` does:
// any panic, a thrown error or a Go runtime error, denies with detail.
func guarded(detail string, body func() string) (out string) {
	defer func() {
		if recover() != nil {
			out = detail
		}
	}()
	return body()
}

// processCwd is process.cwd(); it throws when the working directory is gone.
func (g *Guard) processCwd() string {
	wd, err := g.host.Getwd()
	if err != nil {
		panic(thrown{err})
	}
	return wd
}

// get is the JavaScript `v?.[key]` for decoded JSON: only objects have the guard's fields.
func get(v any, key string) any {
	m, _ := v.(map[string]any)
	return m[key]
}

// ---------------------------------------------------------------- activation

// PlanningSkill is the skill and slash command that start a planning session.
const PlanningSkill = "planning"

// PlanningCommandTag is the tag Claude Code writes into the transcript when the user types
// /planning.
const PlanningCommandTag = "<command-name>/planning</command-name>"

// MaxTranscriptLine bounds the memory a transcript scan holds: a longer line is skipped, as an
// unparsable one is. A /planning command or Skill call line is far shorter.
const MaxTranscriptLine = 32 << 20

// planningEnders are the actions that end a planning session: their own guards (prd-guard,
// sprint-guard) take over from the latest of them. Any other command, /continue included,
// keeps planning on.
var planningEnders = []string{"prd", "sprint"}

// planningEvents returns, in transcript order, the planning starts (true) and ends (false) one
// entry records: the slash command a user line types and the planning Skill calls an assistant
// line makes. A prd or sprint Skill call never ends planning: the model makes it, and the
// model must not switch itself out of planning. Anything else records none.
func planningEvents(entry any) []bool {
	var events []bool
	note := func(name string) {
		switch {
		case name == PlanningSkill:
			events = append(events, true)
		case slices.Contains(planningEnders, name):
			events = append(events, false)
		}
	}
	content := get(get(entry, "message"), "content")
	switch get(entry, "type") {
	case "user":
		s, ok := content.(string)
		if !ok {
			break
		}
		// A planning tag anywhere starts planning, as before. Only the command the user typed
		// ends it: the first tag of a line that opens with the command envelope. Tags inside
		// other text (task notifications, command output, command arguments) are text the
		// model may control, so they can never end planning.
		typed := strings.HasPrefix(s, "<command-message>") || strings.HasPrefix(s, "<command-name>")
		for i, m := range commandTag.FindAllStringSubmatch(s, -1) {
			if m[1] == PlanningSkill || (i == 0 && typed) {
				note(m[1])
			}
		}
	case "assistant":
		items, _ := content.([]any)
		for _, item := range items {
			if get(item, "type") != "tool_use" || get(item, "name") != "Skill" {
				continue
			}
			if get(get(item, "input"), "skill") == PlanningSkill {
				note(PlanningSkill)
			}
		}
	}
	return events
}

// planningTracker follows the transcript for whether planning is on: the latest planning start
// or end decides. A line that retells earlier turns (a compact summary or a meta line) never
// ends planning, and starts it only while no real start or end has been seen, as when a
// resumed transcript begins with its summary: retelling is not a new action, so it cannot bring
// planning back after a /prd or /sprint.
type planningTracker struct {
	active, seen bool
}

// visit reads one transcript line; it never stops the scan.
func (t *planningTracker) visit(line []byte) bool {
	if !bytes.Contains(line, []byte(PlanningSkill)) && !bytes.Contains(line, []byte("prd")) &&
		!bytes.Contains(line, []byte("sprint")) {
		return false
	}
	entry, ok := parseJSON(line)
	if !ok {
		return false
	}
	retold := get(entry, "isMeta") == true || get(entry, "isCompactSummary") == true
	for _, start := range planningEvents(entry) {
		if retold {
			if start && !t.seen {
				t.active = true
			}
			continue
		}
		t.active, t.seen = start, true
	}
	return false
}

// PlanningActive reports whether planning is on in the JSONL transcript: a /planning command or
// a planning Skill call appears, and no /prd or /sprint command the user typed comes after the
// latest of them; a prd or sprint Skill call does not end it. /planning then /prd is off, /prd then /planning is on, /planning then
// /continue is on. Lines longer than MaxTranscriptLine and lines that are not JSON are skipped.
// A read error ends the scan.
func PlanningActive(r io.Reader) bool {
	t := planningTracker{}
	ScanTranscript(r, t.visit)
	return t.active
}

// ScanTranscript streams the JSONL transcript lines to visit, without the newline, until visit
// returns true; it reports whether one did. Lines longer than MaxTranscriptLine are skipped. A
// read error ends the scan.
func ScanTranscript(r io.Reader, visit func(line []byte) bool) bool {
	br := bufio.NewReaderSize(r, 64<<10)
	var line []byte
	skip := false
	for {
		chunk, err := br.ReadSlice('\n')
		if !skip {
			if len(line)+len(chunk) > MaxTranscriptLine {
				skip, line = true, line[:0]
			} else {
				line = append(line, chunk...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if !skip && visit(bytes.TrimSuffix(line, []byte("\n"))) {
			return true
		}
		line, skip = line[:0], false
		if err != nil {
			return false
		}
	}
}

// transcriptActive runs PlanningActive over the transcript at path; a missing, unreadable or
// non-regular file reads as no transcript, so planning is off.
func transcriptActive(path any) bool {
	t := planningTracker{}
	ReadTranscript(path, t.visit)
	return t.active
}

// ParseLine decodes one transcript line as the guard decodes JSON; false when it is not JSON.
func ParseLine(line []byte) (any, bool) { return parseJSON(line) }

// ReadTranscript runs ScanTranscript over the regular file at path and reports whether visit
// stopped it; a missing, unreadable or non-regular file reads as an empty transcript.
func ReadTranscript(path any, visit func(line []byte) bool) bool {
	p, ok := path.(string)
	if !ok || p == "" {
		return false
	}
	// Stat first: opening a FIFO would block until a writer comes.
	if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return false
	}
	return ScanTranscript(f, visit)
}

// ---------------------------------------------------------------- deny message

const (
	blockPrefix = "This session is in planning mode:"
	blockSuffix = "Planning only writes the plan in .plans/. To do this work, start a fresh session (/clear or a new session) and run /brief or /continue there."
)

// BlockMessage is the deny message every rule shares; detail is one sentence saying what was
// refused.
func BlockMessage(detail string) string {
	return blockPrefix + " " + detail + " " + blockSuffix
}

// ---------------------------------------------------------------- file writes

// FileWriteTools are the tools that write files.
var FileWriteTools = []string{"Edit", "MultiEdit", "Write", "NotebookEdit"}

// PlansDir is the only folder, relative to the repository root, planning may write in.
const PlansDir = ".plans"

// FileWriteDetail is the detail the file-write rule denies with.
const FileWriteDetail = "file writes are allowed only under .plans/ at the repository root."

// inputCwd is the hook input's cwd, or process.cwd() when it has none.
func (g *Guard) inputCwd(input any) string {
	if cwd, ok := get(input, "cwd").(string); ok && cwd != "" {
		return cwd
	}
	return g.processCwd()
}

// existingDir is path itself, or its nearest ancestor that is an existing folder.
func existingDir(path string) string {
	candidate := path
	for {
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate
		}
		parent := dirOf(candidate)
		if parent == candidate {
			return candidate
		}
		candidate = parent
	}
}

// gitEnv is the environment without GIT_* variables, so GIT_DIR or GIT_WORK_TREE cannot move
// the root.
func (g *Guard) gitEnv() []string {
	// Never nil: a nil Env would hand git this process's whole environment, GIT_* included.
	env := []string{}
	for _, kv := range g.host.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	return env
}

// RepoRoot is the repository root containing cwd, or cwd itself when git cannot tell. Git runs
// from the nearest existing folder, so a `cd` into a folder a command creates first keeps the
// root.
func (g *Guard) RepoRoot(cwd string) string {
	if root := g.topLevel(cwd); root != "" {
		return root
	}
	return cwd
}

// topLevel is the root git names for cwd, "" when it names none.
func (g *Guard) topLevel(cwd string) string {
	if root, ok := g.roots[cwd]; ok {
		return root
	}
	if processPath(cwd) {
		return ""
	}
	// The guard starts no process but git, with stdin and stderr closed, as the TS guard runs it.
	// A repository written under .plans/ must not name the root in its config: see gitsafe.
	root, err := g.Git(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		root = ""
	}
	g.roots[cwd] = root
	return root
}

// realpath is fs.realpathSync: the absolute, symlink-free path of an existing entry.
func (g *Guard) realpath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		wd, err := g.host.Getwd()
		if err != nil {
			return "", err
		}
		path = filepath.Join(wd, path)
	}
	return filepath.EvalSymlinks(filepath.Clean(path))
}

// processPath reports whether path leads through the process that opens it, as /proc/self/cwd and
// /dev/fd/3 do: the shell would reach another file than the guard. /.vol/<device>/<inode> on macOS
// counts too: it names any file by number, so its real place cannot be read from the path.
func processPath(path string) bool {
	path = filepath.ToSlash(filepath.Clean(path)) + "/"
	return hasFoldedPrefix(path, "/proc/") || hasFoldedPrefix(path, "/dev/fd/") || hasFoldedPrefix(path, "/.vol/")
}

// realOf is the real location of path: the deepest existing ancestor is resolved through
// symlinks and the missing tail is re-joined onto it. It is false when an entry exists but
// cannot be resolved, and for a processPath.
func (g *Guard) realOf(path string) (string, bool) {
	if processPath(path) {
		return "", false
	}
	candidate := path
	var tail []string
	for {
		if real, err := g.realpath(candidate); err == nil {
			return filepath.Join(append([]string{real}, tail...)...), true
		}
		if _, err := os.Lstat(candidate); err == nil {
			return "", false
		}
		parent := dirOf(candidate)
		if parent == candidate {
			return "", false
		}
		tail = append([]string{baseOf(candidate)}, tail...)
		candidate = parent
	}
}

// resolve is path.resolve(cwd, path); a relative result is resolved against process.cwd().
func (g *Guard) resolve(cwd, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	p := filepath.Join(cwd, path)
	if !filepath.IsAbs(p) {
		p = filepath.Join(g.processCwd(), p)
	}
	return p
}

// target is the real location of path as named from cwd. The guard and a shell's cd drop a .. as
// text, the kernel after it followed the links before it: where the two differ, false.
func (g *Guard) target(cwd, path string) (string, bool) {
	text, ok := g.realOf(g.resolve(cwd, path))
	if !ok || windowsFS {
		return text, ok
	}
	real := "/"
	if !filepath.IsAbs(path) {
		if real, ok = g.realOf(g.resolve(cwd, "")); !ok {
			return "", false
		}
	}
	for _, part := range strings.Split(path, "/") {
		if part == ".." {
			real = dirOf(real)
		} else if real, ok = g.realOf(filepath.Join(real, part)); !ok {
			return "", false
		}
	}
	return text, real == text
}

// UnderPlans reports whether path really lands strictly inside .plans/ at the repository root
// of cwd.
func (g *Guard) UnderPlans(path, cwd string) bool {
	// Claude Code file tools may expand a leading ~ to the home folder, so fail closed.
	if strings.HasPrefix(path, "~") {
		return false
	}
	path, okPath := windowsPath(path)
	cwd, okCwd := windowsPath(cwd)
	if !okPath || !okCwd {
		return false
	}
	target, okTarget := g.target(cwd, path)
	root, okRoot := g.realOf(g.RepoRoot(cwd))
	if !okTarget || !okRoot {
		return false
	}
	rel, err := filepath.Rel(filepath.Join(root, PlansDir), target)
	if err != nil {
		return false
	}
	if !reparseFree(filepath.Join(root, PlansDir), rel) {
		return false
	}
	if rel == "." {
		rel = ""
	}
	return rel != "" && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// Rel is the path from dir to path (resolved from cwd), both through symlinks, and true when
// path really is dir or lies inside it. A leading ~, a Windows device or drive-relative form, a
// relative dir, an entry that exists but cannot be resolved, a reparse point under dir on
// Windows or a missing working directory give false.
func (g *Guard) Rel(dir, path, cwd string) (rel string, ok bool) {
	defer func() {
		if recover() != nil {
			rel, ok = "", false
		}
	}()
	if strings.HasPrefix(path, "~") || strings.HasPrefix(dir, "~") {
		return "", false
	}
	path, okPath := windowsPath(path)
	cwd, okCwd := windowsPath(cwd)
	dir, okDir := windowsPath(dir)
	if !okPath || !okCwd || !okDir || !filepath.IsAbs(dir) {
		return "", false
	}
	target, okTarget := g.target(cwd, path)
	base, okBase := g.realOf(filepath.Clean(dir))
	if !okTarget || !okBase {
		return "", false
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	if rel != "." && !reparseFree(base, rel) {
		return "", false
	}
	return rel, true
}

// Git runs git with args for dir (gitsafe.Command), the way the guard runs it (stdin closed, GIT_*
// removed from the environment), and returns its trimmed standard output.
func (g *Guard) Git(dir string, args ...string) (string, error) {
	cmd, err := gitsafe.Command(context.Background(), "git", existingDir(dir), args...)
	if err != nil {
		return "", err
	}
	cmd.Env = g.gitEnv()
	out, err := cmd.Output()
	return jsTrim(string(out)), err
}

// FileWriteRule denies a file write unless it lands under .plans/; it fails closed on any error.
func FileWriteRule(g *Guard, input any) string {
	name, _ := get(input, "tool_name").(string)
	if !slices.Contains(FileWriteTools, name) {
		return ""
	}
	return guarded(FileWriteDetail, func() string {
		cwd := g.inputCwd(input)
		field := "file_path"
		if name == "NotebookEdit" {
			field = "notebook_path"
		}
		path, ok := get(get(input, "tool_input"), field).(string)
		switch {
		case !ok || path == "":
			return FileWriteDetail
		case g.allowed(path, cwd):
			return ""
		case g.policy.File != nil:
			return g.policy.File(g, path, cwd)
		}
		return FileWriteDetail
	})
}

// ---------------------------------------------------------------- writer sub-agents

// AgentTools are the tools that start a sub-agent.
var AgentTools = []string{"Agent", "Task"}

// agentWildcard marks a WriterAgents entry as a prefix: "ladder-edit-*" matches every rung.
const agentWildcard = "*"

// WriterAgents is the denylist of sub-agents that can write. Every other agent passes. A call
// without subagent_type starts general-purpose, so it is denied too.
var WriterAgents = []string{"ladder-edit-*", "ladder-orchestrator", "general-purpose"}

// MissingAgentType is how the denial names a call that has no subagent_type.
const MissingAgentType = "general-purpose (no subagent_type)"

// WriterAgentDetail is the detail the writer-agent rule denies with; typ is the agent named in
// the call.
func WriterAgentDetail(typ string) string {
	return "the sub-agent " + typ + " can write files, so it cannot start; read-only agents such as planners, readers, explorers, researchers and reviewers still run."
}

// agentName is the bare, lower-case agent name: a plugin namespace ("plugin:agent") is dropped.
func agentName(typ string) string {
	name := jsLower(jsTrim(typ))
	return name[strings.LastIndex(name, ":")+1:]
}

func isWriterAgent(name string) bool {
	for _, entry := range WriterAgents {
		if prefix, ok := strings.CutSuffix(entry, agentWildcard); ok {
			if strings.HasPrefix(name, prefix) {
				return true
			}
		} else if name == entry {
			return true
		}
	}
	return false
}

// WriterAgentRule denies starting a sub-agent on the WriterAgents denylist or without
// subagent_type.
func WriterAgentRule(g *Guard, input any) string {
	name, _ := get(input, "tool_name").(string)
	if !slices.Contains(AgentTools, name) {
		return ""
	}
	return guarded(WriterAgentDetail(MissingAgentType), func() string {
		typ, ok := get(get(input, "tool_input"), "subagent_type").(string)
		if !ok || jsTrim(typ) == "" {
			return WriterAgentDetail(MissingAgentType)
		}
		if isWriterAgent(agentName(typ)) {
			return WriterAgentDetail(typ)
		}
		return ""
	})
}

// ---------------------------------------------------------------- T3 Code tools

// t3ToolPrefix is how Claude names a T3 Code MCP tool: `mcp__t3-code__<tool>`.
const t3ToolPrefix = "mcp__t3-code__"

// T3LaunchTools are the T3 Code tools that start work somewhere the guard cannot see: a child
// agent, another thread, a worktree or a scheduled run (T3_LAUNCH_TOOLS).
var T3LaunchTools = []string{
	"delegate_task",
	"t3_thread_launch",
	"create_threads",
	"t3_thread_send",
	"t3_worktree_handoff",
	"schedule_task",
	"run_scheduled_task_now",
}

// T3LaunchDetail is the detail the T3 rule denies with; tool is the bare T3 tool name.
func T3LaunchDetail(tool string) string {
	return "the T3 Code tool " + tool + " starts work in another thread, worktree or schedule, so it cannot run; read-only agents and T3 read tools such as t3_thread_read still run."
}

// T3LaunchRule denies the T3 Code tools that start work elsewhere: their writes would escape
// this guard.
func T3LaunchRule(_ *Guard, input any) string {
	name, _ := get(input, "tool_name").(string)
	tool, ok := strings.CutPrefix(name, t3ToolPrefix)
	if ok && slices.Contains(T3LaunchTools, tool) {
		return T3LaunchDetail(tool)
	}
	return ""
}

// ---------------------------------------------------------------- agi's MCP server

// MCPWriteDetail is the detail MCPWriteRule denies with; tool is the bare name of the tool.
func MCPWriteDetail(tool string) string {
	return "the " + content.MCPServer + " tool " + tool + " changes the plan repo of the team, so it cannot run; its tools that read, " +
		strings.Join(content.MCPReadTools(), " and ") + ", still run."
}

// MCPWriteRule denies every tool of agi's MCP server that is not known to only read. Its writes reach the whole team
// at once.
func MCPWriteRule(_ *Guard, input any) string {
	name, _ := get(input, "tool_name").(string)
	tool, ok := strings.CutPrefix(name, "mcp__"+content.MCPServer+"__")
	if !ok || slices.Contains(content.MCPReadTools(), tool) {
		return ""
	}
	return MCPWriteDetail(tool)
}

// ---------------------------------------------------------------- shell writes

// ShellWriteDetail is the detail the shell-write rule denies with.
const ShellWriteDetail = "shell commands may write only under .plans/ at the repository root."

// GitWriteDetail is the detail the shell rule denies a git history, branch or checked-out tree
// change with.
const GitWriteDetail = "git may not change history, branches or the checked-out tree; read forms such as git status, git diff, git log and git branch --list pass."

// ShellWriteRule denies a Bash command that writes outside .plans/; it fails closed on any
// error.
func ShellWriteRule(g *Guard, input any) string {
	if onWindows() && get(input, "tool_name") == PowerShellTool {
		return PowerShellToolDetail
	}
	if get(input, "tool_name") != "Bash" {
		return ""
	}
	return guarded(ShellWriteDetail, func() string {
		cwd := g.inputCwd(input)
		command, ok := get(get(input, "tool_input"), "command").(string)
		if !ok || command == "" {
			return ShellWriteDetail
		}
		g.start = cwd
		return g.checkCommand(command, cwd)
	})
}

// ---------------------------------------------------------------- decide and the hook

// Decide returns the reason to deny a tool call, and false to let it through. With no rules it
// passes without reading the transcript.
func (g *Guard) Decide(input any, rules []Rule) (string, bool) {
	if len(rules) == 0 || !transcriptActive(get(input, "transcript_path")) {
		return "", false
	}
	for _, rule := range rules {
		if detail := rule(g, input); detail != "" {
			return BlockMessage(detail), true
		}
	}
	return "", false
}

// Run is the hook: it reads the hook JSON from stdin and writes the PreToolUse deny decision to
// stdout, or nothing to let the call through. Input that is not JSON, and any error outside a
// rule, lets the call through. It always returns exit code 0.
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
	input, ok := parseJSON(data)
	if !ok {
		return 0
	}
	reason, deny := New(h).Decide(input, Rules)
	if !deny {
		return 0
	}
	WriteDeny(stdout, reason)
	return 0
}

// WriteDeny writes the PreToolUse deny decision with reason to stdout.
func WriteDeny(stdout io.Writer, reason string) {
	_, _ = io.WriteString(stdout, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":`+quote(reason)+`}}`)
}

// ParseInput decodes the hook JSON as the guard does; false when it is not JSON.
func ParseInput(data []byte) (any, bool) { return parseJSON(data) }

// ---------------------------------------------------------------- JavaScript helpers

// isJSSpace is JavaScript's whitespace and line terminators (String.prototype.trim, \s).
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// jsTrim is String.prototype.trim.
func jsTrim(s string) string { return strings.TrimFunc(s, isJSSpace) }

// jsLower is String.prototype.toLowerCase for the guard's purposes: the simple Unicode mapping,
// plus U+0130 (İ), which JavaScript lowers to "i̇" (two characters), not to a plain "i".
func jsLower(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == 0x130 {
			b.WriteString("i̇")
		} else {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// nodeDirname is Node's path.posix.dirname.
func nodeDirname(path string) string {
	if path == "" {
		return "."
	}
	hasRoot := path[0] == '/'
	end := -1
	matchedSlash := true
	for i := len(path) - 1; i >= 1; i-- {
		if path[i] == '/' {
			if !matchedSlash {
				end = i
				break
			}
		} else {
			matchedSlash = false
		}
	}
	if end == -1 {
		if hasRoot {
			return "/"
		}
		return "."
	}
	if hasRoot && end == 1 {
		return "//"
	}
	return path[:end]
}

// nodeBasename is Node's path.posix.basename (no extension argument).
func nodeBasename(path string) string {
	start, end := 0, -1
	matchedSlash := true
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			if !matchedSlash {
				start = i + 1
				break
			}
		} else if end == -1 {
			matchedSlash = false
			end = i + 1
		}
	}
	if end == -1 {
		return ""
	}
	return path[start:end]
}

// quote is JSON.stringify for a string: like encoding/json without HTML escaping, and with
// U+2028 and U+2029 left as they are.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
