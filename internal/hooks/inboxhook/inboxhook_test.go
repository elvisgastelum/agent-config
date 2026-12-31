package inboxhook

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/hookrun"
	"github.com/elvisgastelum/agent-config/internal/inbox"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// The moments of a session, as Claude Code writes them on stdin.
const (
	startup   = `"hook_event_name":"SessionStart","source":"startup"`
	compact   = `"hook_event_name":"SessionStart","source":"compact"`
	cleared   = `"hook_event_name":"SessionStart","source":"clear"`
	resume    = `"hook_event_name":"SessionStart","source":"resume"`
	fork      = `"hook_event_name":"SessionStart","source":"fork"`
	prompt    = `"hook_event_name":"UserPromptSubmit","prompt":"go on"`
	list      = `"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"ls"}`
	claim     = `"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"agi run claim A1"}`
	claimTool = `"hook_event_name":"PostToolUse","tool_name":"mcp__agi__claim","tool_input":{"ticket":"A1"}`
	commit    = `"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"git add . && git commit -m x"}`
	openPR    = `"hook_event_name":"PostToolUse","tool_name":"mcp__t3-code__pull_request_create","tool_input":{"title":"x"}`
	stops     = `"hook_event_name":"Stop","stop_hook_active":false`
	stopsYet  = `"hook_event_name":"Stop","stop_hook_active":true`
)

// TestMoments: which moments show the inbox in which mode, and after which the agent has lost what it was shown.
func TestMoments(t *testing.T) {
	starts := []string{startup, compact, cleared}
	goesOn := []string{resume, fork}
	rest := []string{prompt, list, claim, claimTool, commit, openPR, stops, stopsYet, `"hook_event_name":"Other"`}
	for mode, want := range map[config.InboxMode][]string{
		config.InboxOff:          nil,
		config.InboxSessionStart: slices.Concat(starts, goesOn),
		config.InboxDeltas:       slices.Concat(starts, goesOn, []string{prompt}),
		config.InboxCheckpoints:  {claim, claimTool, commit, openPR, stops},
	} {
		for _, moment := range slices.Concat(starts, goesOn, rest) {
			var in input
			if err := json.Unmarshal([]byte("{"+moment+"}"), &in); err != nil {
				t.Fatal(err)
			}
			if got := shows(mode, in); got != slices.Contains(want, moment) {
				t.Errorf("%s, %s: shows %v", mode, moment, got)
			}
			if got := forgot(in); got != slices.Contains(starts, moment) {
				t.Errorf("%s: forgot %v", moment, got)
			}
		}
	}
}

func TestCheckpointCommands(t *testing.T) {
	for command, want := range map[string]bool{
		"git commit -m x":                         true,
		"git -C /a/b commit --amend":              true,
		"cd x && git add . && git commit -am 'x'": true,
		"gh pr create --title x":                  true,
		"gh -R a/b pr new":                        true,
		"glab mr create":                          true,
		"tea pulls create":                        true,
		"agi run claim IPT-1":                     true,
		"/usr/bin/agi run claim":                  true,
		`"C:/a b/agi.exe" run claim X`:            true,
		"git status":                              false,
		"git add commit.go":                       false,
		"git status; echo commit":                 false,
		"legit commit":                            false,
		"gh pr view 3":                            false,
		"agi run inbox":                           false,
		"agi run plan progress":                   false,
		"":                                        false,
	} {
		in := input{Tool: "Bash"}
		in.ToolInput.Command = command
		if got := isCheckpoint(in); got != want {
			t.Errorf("%q: %v", command, got)
		}
	}
}

// TestOps: the entries of each mode call agi run hook through the shim, in the user's settings, and none can block.
func TestOps(t *testing.T) {
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	for mode, want := range map[config.InboxMode][]string{
		config.InboxOff:          nil,
		config.InboxSessionStart: {"SessionStart  inbox-start"},
		"":                       {"SessionStart  inbox-start", "UserPromptSubmit  inbox-prompt"},
		config.InboxDeltas:       {"SessionStart  inbox-start", "UserPromptSubmit  inbox-prompt"},
		config.InboxCheckpoints:  {"SessionStart  inbox-start", "PostToolUse " + toolMatcher + " inbox-checkpoint", "Stop  inbox-stop"},
	} {
		var got []string
		keys := map[string]bool{}
		for _, op := range Ops(p, mode, "catalog", "track") {
			got = append(got, op.Event+" "+op.Matcher+" "+op.Args[2])
			keys[manifest.OpKey(op)] = true
			if op.Kind != manifest.KindJSONHook || op.Command != hookcmd.ShimPath(p) || !slices.Equal(op.Args[:2], []string{"run", "hook"}) ||
				op.Path != filepath.Join(p.ClaudeDir(), "settings.json") || op.OnFailure != "" || op.Item != "track" || !hookcmd.Implemented(op.Args[2]) {
				t.Errorf("%s: %+v", mode, op)
			}
		}
		if !slices.Equal(got, want) || len(keys) != len(want) {
			t.Errorf("%s: %q, want %q", mode, got, want)
		}
	}
}

// session is a session of ana in a repository whose ticket A1 is blocked by one of another repository.
type session struct {
	*testing.T
	r    *Repo
	code *Code
	id   string // session_id on stdin
}

func start(t *testing.T) *session {
	r := Prepared(t, "a blocked ticket", func(r *Repo) {
		code := r.A.Connect(r)
		r.A.Git("-C", code.Dir, "remote", "add", "origin", "https://git.example.com/team/app.git")
	})
	s := &session{T: t, r: r, code: r.A.Connect(r), id: "s1"}
	for _, name := range []string{"T3CODE_THREAD_ID", "CLAUDE_CODE_SESSION_ID", "CODEX_THREAD_ID"} {
		t.Setenv(name, "")
	}
	was, wasStart := limit, startLimit
	limit, startLimit = time.Minute, time.Minute // a slow machine is no failure
	t.Cleanup(func() { limit, startLimit = was, wasStart })
	rep, err := s.store().New(t.Context(), planstore.NewOptions{Kind: "feat", Name: "shop", Request: "a shop", Tracker: "store", Now: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	OldIDs(t, rep.Plan)
	s.sql("INSERT INTO tickets (id, title, outcome, done_when, size, touches, repo) VALUES ('A1', 'Pay', 'o', 'd', 'P1', 'x', 'git.example.com/team/app')",
		"INSERT INTO tickets (id, title, outcome, done_when, size, touches, repo) VALUES ('B1', 'Pay API', 'o', 'd', 'P1', 'x', 'git.example.com/team/api')",
		"INSERT INTO blocks (blocker, blocked) VALUES ('B1', 'A1')")
	return s
}

func (s *session) store() planstore.Store {
	s.Helper()
	store, err := planstore.OpenStore(s.Context(), s.code.DataDir, s.code.Dir)
	if err != nil {
		s.Fatal(err)
	}
	return store
}

func (s *session) sql(statements ...string) {
	s.Helper()
	p, _, err := s.store().Find(s.Context(), "shop")
	if err != nil {
		s.Fatal(err)
	}
	for _, sql := range statements {
		if _, err := planstore.Query(s.Context(), p, sql, planstore.Options{}); err != nil {
			s.Fatal(err)
		}
	}
}

func (s *session) mode(m string) {
	s.Helper()
	WriteText(s.T, paths.FromOS().ConfigPath(), `{"inboxMode":"`+m+`"}`, 0o600)
}

// request is one hook. The working directory comes from stdin alone.
func (s *session) request(moment string, stdout *bytes.Buffer) (hookrun.Request, *bytes.Buffer) {
	stdin, _ := json.Marshal(map[string]string{"session_id": s.id, "cwd": s.code.Dir})
	var stderr bytes.Buffer
	return hookrun.Request{
		Stdin: strings.NewReader(strings.TrimSuffix(string(stdin), "}") + "," + moment + "}"), Stdout: stdout, Stderr: &stderr,
		Env: func(string) string { return "" }, Getwd: func() (string, error) { return "", errors.New("not asked") },
	}, &stderr
}

// answer runs one hook and returns the text for the agent.
func (s *session) answer(moment string) (text, stderr string) {
	s.Helper()
	var stdout bytes.Buffer
	req, errs := s.request(moment, &stdout)
	if code := hookrun.Run(hookrun.InboxPrompt, req); code != 0 {
		s.Errorf("%s: exit code %d", moment, code)
	}
	if stdout.Len() == 0 {
		return "", errs.String()
	}
	var in input
	_ = json.Unmarshal([]byte("{"+moment+"}"), &in)
	var out struct {
		Specific map[string]string `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		s.Fatalf("%s: %v in %s", moment, err, stdout.String())
	}
	if len(out.Specific) != 2 || out.Specific["hookEventName"] != in.Event || out.Specific["additionalContext"] == "" {
		s.Errorf("%s: %s", moment, stdout.String())
	}
	return out.Specific["additionalContext"], errs.String()
}

func (s *session) hook(moment string) string {
	s.Helper()
	text, stderr := s.answer(moment)
	if stderr != "" {
		s.Errorf("%s: stderr %q", moment, stderr)
	}
	return text
}

func (s *session) shows(moment string) {
	s.Helper()
	Contains(s.T, s.hook(moment), "Team inbox: 1 blocker", "ticket A1 in plan 12-2026/shop is blocked by ticket B1")
}

func (s *session) silent(moments ...string) {
	s.Helper()
	for _, moment := range moments {
		if text := s.hook(moment); text != "" {
			s.Errorf("%s: want nothing, got\n%s", moment, text)
		}
	}
}

// TestModes: when the text is shown in each mode, and that a session is shown it once until its context is gone.
func TestModes(t *testing.T) {
	s := start(t)
	in := func(mode string) { s.id = mode; s.mode(mode) }

	in("off")
	s.silent(startup, prompt, claim, commit, openPR, stops)

	in("session-start")
	s.silent(prompt, claim, stops)
	s.shows(startup)
	s.silent(prompt, resume)
	s.shows(compact)

	in("deltas")
	s.silent(claim, commit, stops)
	s.shows(prompt) // the hooks were switched on in a running session
	s.silent(prompt, resume, prompt)
	s.shows(compact)
	s.silent(prompt)
	s.shows(cleared)

	in("checkpoints")
	s.silent(startup, prompt, list, stopsYet)
	s.shows(claim)
	s.silent(commit, stops, compact) // the next checkpoint shows it again
	s.shows(commit)
	s.silent(compact)
	s.shows(stops)
	s.silent(stops, cleared)
	s.shows(openPR)

	if err := os.Remove(paths.FromOS().ConfigPath()); err != nil {
		t.Fatal(err)
	}
	s.id = "no-config"
	s.shows(prompt)
	s.sql("UPDATE tickets SET status = 'done' WHERE id = 'B1'")
	Contains(t, s.hook(prompt), "is not blocked by ticket B1 any more: it is done")
	s.silent(prompt, compact)
}

// TestSameSession: the hooks and agi run inbox, which knows only the environment, have one cursor.
func TestSameSession(t *testing.T) {
	s := start(t)
	read := func() string {
		box, err := inbox.Read(t.Context(), s.code.DataDir, s.store())
		if err != nil {
			t.Fatal(err)
		}
		if err := box.Done(); err != nil {
			t.Fatal(err)
		}
		return box.Text
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", s.id)
	s.shows(prompt)
	if text := read(); text != "" {
		t.Errorf("the command shows it again:\n%s", text)
	}
	t.Setenv("T3CODE_THREAD_ID", "thread:1") // T3 Code comes first
	Contains(t, read(), "1 blocker")
	s.silent(prompt)
	t.Setenv("T3CODE_THREAD_ID", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	s.silent(prompt) // only stdin has the id

	s.id = "" // no session at all
	s.silent(prompt)

	// The agents that a session starts do not take its updates.
	s.id = "s2"
	s.silent(prompt+`,"agent_id":"a1"`, startup+`,"agent_id":"a1"`)
	t.Setenv("AGENT_CONFIG_DELEGATED", "1")
	s.silent(startup, prompt)
	t.Setenv("AGENT_CONFIG_DELEGATED", "")
	s.shows(prompt)
}

// TestNeverBlocks: whatever fails, the hook exits 0 in time without a text, and a later one shows it.
func TestNeverBlocks(t *testing.T) {
	s := start(t)
	fails := func(moment, why string) {
		t.Helper()
		if text, stderr := s.answer(moment); text != "" || !strings.Contains(stderr, why) {
			t.Errorf("%s: %q, stderr %q; want %q", moment, text, stderr, why)
		}
	}
	const failed = "agi shows no updates of the plan repo: "
	old := *s
	old.id = "s0"
	old.shows(prompt)

	// Another agi has the clone.
	_, unlock, err := s.code.Clone.Lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	limit, startLimit = 200*time.Millisecond, 200*time.Millisecond
	began := time.Now()
	fails(prompt, failed)
	fails(startup, failed)
	s.id = "s0"
	fails(compact, failed)
	s.id = "s1"
	if took := time.Since(began); took > 20*time.Second { // the lock alone would take 30 seconds each
		t.Errorf("the hooks took %s", took)
	}
	unlock()
	limit, startLimit = time.Minute, time.Minute
	old.shows(prompt) // the compaction whose hook failed is not forgotten
	old.silent(prompt)

	// Offline: the last sync failed, and the hooks never ask the remote.
	if err := os.Rename(s.r.Remote, s.r.Remote+".away"); err != nil {
		t.Fatal(err)
	}
	if err := s.code.Clone.NewSync(false, TestLimit).Before(t.Context()); err == nil {
		t.Error("the sync reached the remote")
	}

	// Nobody reads what the hook writes.
	req, _ := s.request(prompt, nil)
	req.Stdout = closed{}
	if code := hookrun.Run(hookrun.InboxPrompt, req); code != 0 {
		t.Errorf("exit code %d", code)
	}

	// The mode cannot be read: nothing is shown, and the person is told at the start of the session.
	s.mode("hourly")
	fails(prompt, `unknown mode "hourly"`)
	var stdout bytes.Buffer
	req, _ = s.request(startup, &stdout)
	hookrun.Run(hookrun.InboxStart, req)
	var out output
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || out.Specific != nil || !strings.Contains(out.SystemMessage, "config.json") {
		t.Errorf("the person is told %q, %v", stdout.String(), err)
	}
	fails(prompt, `unknown mode "hourly"`)
	req, _ = old.request(compact, new(bytes.Buffer))
	hookrun.Run(hookrun.InboxStart, req)
	s.mode("deltas")
	old.shows(prompt)

	// A compaction while the session is in a folder without a plan repo.
	away := old
	away.code = &Code{Dir: t.TempDir()}
	away.silent(compact, prompt)
	old.shows(prompt)
	old.silent(prompt)

	for _, stdin := range []string{"", "{", "[]", "null", `{"cwd":3}`} {
		stdout.Reset()
		req, _ = s.request(prompt, &stdout)
		req.Stdin = strings.NewReader(stdin)
		if code := hookrun.Run(hookrun.InboxPrompt, req); code != 0 || stdout.Len() > 0 {
			t.Errorf("%q: code %d, %s", stdin, code, stdout.String())
		}
	}
	s.shows(prompt)
	s.silent(prompt)

	// A clone that agi may not use.
	WriteText(t, filepath.Join(s.code.Clone.Root, ".git", "config"), "[alias]\n\tx = y\n", 0o600)
	fails(prompt, failed)
}

type closed struct{}

func (closed) Write([]byte) (int, error) { return 0, errors.New("closed") }

// TestNotConnected: a repository without a plan repo, and a folder that is gone, start no git and write nothing.
func TestNotConnected(t *testing.T) {
	r := New(t)
	code := r.A.Connect(r)
	t.Setenv("PATH", t.TempDir())
	for _, dir := range []string{r.A.Dir, filepath.Join(t.TempDir(), "gone")} {
		s := &session{T: t, r: r, code: &Code{Dir: dir}, id: "s1"}
		s.silent(startup, prompt, claim, stops)
	}
	if _, err := os.Stat(filepath.Join(code.DataDir, "inbox")); err == nil {
		t.Error("a cursor was written")
	}
}
