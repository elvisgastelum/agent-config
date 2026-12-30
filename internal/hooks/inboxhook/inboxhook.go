// Package inboxhook shows a session of Claude Code its inbox (internal/inbox): what its team changed in the plan
// repo. Its hooks run as `agi run hook inbox-...`, one name for each event, since the manifest tells the entries of
// a settings file apart by their command. The mode in the global config says which events show something:
//
//	deltas         the start of a session and every prompt (the default)
//	session-start  the start of a session
//	checkpoints    after a claim, a commit or a new pull request, and when the agent stops
//	off            nothing
//
// The hooks are no guards. They always exit 0, never wait for the network, and stop after a short time. Whatever
// goes wrong, the prompt goes through without a text, and the next hook shows what this one did not.
package inboxhook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/hookrun"
	"github.com/elvisgastelum/agent-config/internal/inbox"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// The events of Claude Code that the hooks run on.
const (
	sessionStart = "SessionStart"
	userPrompt   = "UserPromptSubmit"
	postToolUse  = "PostToolUse"
	stop         = "Stop"
)

// How long a hook may take: a prompt waits for it. A session start may take longer, since nobody
// waits for an answer yet. grace is for the work to let go of its locks after that.
var (
	limit      = 3 * time.Second
	startLimit = 10 * time.Second
	grace      = 500 * time.Millisecond
)

// toolMatcher matches the tools that can reach a checkpoint: the shells, the claim tool of agi's MCP server, and the
// tools of MCP servers that open a pull request.
const toolMatcher = `^(Bash|PowerShell|mcp__` + content.MCPServer + `__claim|mcp__.*__(pull_request_create|create_pull_request))$`

func init() {
	for _, name := range hookrun.Inbox {
		hookrun.Register(name, func(r hookrun.Request) int { return Run(r, paths.FromOS()) })
	}
}

// Ops is the hook entries that mode needs in the user's settings of Claude Code, none for off. There is no form for
// a project: its settings are committed, and nobody switches the hooks on for a teammate.
func Ops(p paths.Paths, mode config.InboxMode, component, item string) []manifest.Op {
	add := func(ops []manifest.Op, event, matcher, name string) []manifest.Op {
		return append(ops, hookcmd.Hook{
			Runtime: tiers.Claude, Component: component, Item: item, Settings: filepath.Join(p.ClaudeDir(), "settings.json"),
			Event: event, Matcher: matcher, Name: name, Scope: hookcmd.ScopeUser,
		}.Op(p))
	}
	var ops []manifest.Op
	switch mode.OrDefault() {
	case config.InboxSessionStart:
		ops = add(ops, sessionStart, "", hookrun.InboxStart)
	case config.InboxDeltas:
		ops = add(ops, sessionStart, "", hookrun.InboxStart)
		ops = add(ops, userPrompt, "", hookrun.InboxPrompt)
	case config.InboxCheckpoints:
		ops = add(ops, sessionStart, "", hookrun.InboxStart) // shows nothing, see forgot
		ops = add(ops, postToolUse, toolMatcher, hookrun.InboxCheckpoint)
		ops = add(ops, stop, "", hookrun.InboxStop)
	}
	return ops
}

// input is what Claude Code writes on stdin, as far as the hooks read it.
type input struct {
	Event     string `json:"hook_event_name"`
	Session   string `json:"session_id"`
	Cwd       string `json:"cwd"`
	Agent     string `json:"agent_id"` // only in a sub-agent
	Source    string `json:"source"`
	Tool      string `json:"tool_name"`
	Active    bool   `json:"stop_hook_active"`
	ToolInput struct {
		Command string `json:"command"`
	} `json:"tool_input"`
}

// shows reports whether the hook shows the inbox.
func shows(mode config.InboxMode, in input) bool {
	switch in.Event {
	case sessionStart:
		return mode == config.InboxDeltas || mode == config.InboxSessionStart
	case userPrompt:
		return mode == config.InboxDeltas
	case postToolUse:
		return mode == config.InboxCheckpoints && isCheckpoint(in)
	case stop:
		// The text makes the agent go on, so one that goes on because of a stop hook may stop now.
		return mode == config.InboxCheckpoints && !in.Active
	}
	return false
}

// forgot reports whether the agent starts with nothing, or with a summary. After resume and fork it has the whole
// conversation.
func forgot(in input) bool {
	return in.Event == sessionStart && slices.Contains([]string{"startup", "clear", "compact"}, in.Source)
}

// checkpoint finds a claim, a commit or a new pull request in a command line. It is wide on purpose: a wrong match
// only shows the updates sooner.
var checkpoint = regexp.MustCompile(`(^|[^\w-])(git(\.exe)?\s([^\n;|&]*\s)?commit|(agi|agent-config|model-ladder)(\.exe)?["']?\s+run\s+claim|(gh|glab|tea)(\.exe)?\s([^\n;|&]*\s)?(pr|prs|pulls|mr)\s+(create|new|c))($|[\s;|&)"'])`)

func isCheckpoint(in input) bool {
	return strings.HasPrefix(in.Tool, "mcp__") || checkpoint.MatchString(in.ToolInput.Command)
}

// result is what a hook shows. done runs once it was written.
type result struct {
	event, text string
	warning     string // for the person
	done        func() error
	err         error
}

// Run is one hook. It always returns 0: Claude Code reads another code from some events as a block.
func Run(r hookrun.Request, host paths.Paths) int {
	stdin, err := io.ReadAll(r.Stdin)
	if err != nil {
		return 0
	}
	var in input
	if json.Unmarshal(bytes.TrimPrefix(stdin, []byte("\ufeff")), &in) != nil || in.Agent != "" || delegated(host) {
		return 0 // a sub-agent must not take the updates of the session that started it
	}
	if in.Cwd == "" {
		if in.Cwd, err = r.Getwd(); err != nil {
			return 0
		}
	}
	within := limit
	if in.Event == sessionStart {
		within = startLimit
	}
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	found := make(chan result, 1)
	go func() { found <- read(ctx, host, in) }()
	var res result
	select {
	case res = <-found:
	case <-ctx.Done():
		select {
		case res = <-found:
		case <-time.After(grace):
			res.err = ctx.Err()
		}
	}
	if res.err != nil {
		_, _ = fmt.Fprintf(r.Stderr, "agi shows no updates of the plan repo: %s\n", planrepo.Redact(res.err.Error()))
	}
	out, err := encode(res)
	if err != nil || out == nil {
		return 0
	}
	if _, err := r.Stdout.Write(out); err != nil {
		return 0 // the session did not see it
	}
	if res.done != nil {
		if err := res.done(); err != nil {
			_, _ = fmt.Fprintf(r.Stderr, "%s\n", err)
		}
	}
	return 0
}

// delegated reports whether agi run delegate started the session.
func delegated(host paths.Paths) bool {
	return host.Setting("DELEGATED") != "" || slices.Contains(host.LegacySettings(), "MODEL_LADDER_DELEGATED")
}

func read(ctx context.Context, host paths.Paths, in input) result {
	if forgot(in) { // whatever fails after it, and in whatever folder: the session can go on in another one
		if err := inbox.Repeat(host.DataDir(), planstore.SessionOr(in.Session)); err != nil {
			return result{err: err}
		}
	}
	if planrepo.Connected(host.DataDir(), in.Cwd) == nil {
		return result{}
	}
	cfg, err := config.Load(host.ConfigPath())
	if err != nil {
		return result{err: err}
	}
	if cfg.InboxModeErr != nil {
		res := result{err: cfg.InboxModeErr}
		if in.Event == sessionStart {
			res.warning = fmt.Sprintf("agi shows this session no updates of your team, because it cannot read %s: %v", host.ConfigPath(), cfg.InboxModeErr)
		}
		return res
	}
	if !shows(cfg.InboxMode.OrDefault(), in) {
		return result{}
	}
	store, err := planstore.OpenStore(ctx, host.DataDir(), in.Cwd)
	if err != nil {
		return result{err: err}
	}
	store = store.WithFallbackSession(in.Session)
	if store.Me().Session == "" {
		return result{} // without a cursor every hook would show the same
	}
	box, err := inbox.Read(ctx, host.DataDir(), store)
	if err != nil {
		return result{err: err}
	}
	return result{event: in.Event, text: box.Text, warning: box.Warning, done: box.Done}
}

// output is the answer of a hook as Claude Code reads it.
type output struct {
	SystemMessage string    `json:"systemMessage,omitempty"` // shown to the person
	Specific      *specific `json:"hookSpecificOutput,omitempty"`
}

type specific struct {
	Event   string `json:"hookEventName"`
	Context string `json:"additionalContext"`
}

// encode is the output for res, empty and not nil when there is only something to save, and nil when a hook failed.
func encode(res result) ([]byte, error) {
	o := output{SystemMessage: res.warning}
	if res.text != "" {
		o.Specific = &specific{Event: res.event, Context: res.text}
	}
	if o == (output{}) {
		if res.done == nil {
			return nil, nil
		}
		return []byte{}, nil
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(o)
	return b.Bytes(), err
}
