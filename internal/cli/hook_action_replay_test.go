package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/items/prd"
	"github.com/elvisgastelum/agent-config/internal/items/sprint"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/products"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// actionExemption excuses one command span of an action text from the replay. It is keyed by the
// line the span sits on (context), never by the command alone, so the same command used as an
// instruction elsewhere in the text is still replayed.
type actionExemption struct {
	action  string
	command string
	context string
	why     string
}

// actionExemptions lists the only spans allowed to be denied: commands the user runs, not the
// agent, and negative mentions of a command the guard refuses on purpose.
var actionExemptions = []actionExemption{
	{
		action:  "sprint",
		command: "agi run company set --path <dir>",
		context: "tell the user to run `agi run company set --path <dir>`",
		why:     "the user runs it, the agent only tells them to",
	},
	{
		action:  "sprint",
		command: "agi run company set --remote <url>",
		context: "tell the user to run `agi run company set --remote <url>`",
		why:     "the user runs it, the agent only tells them to",
	},
	{
		action:  "sprint",
		command: "git push",
		context: "(a bare `git push` is refused)",
		why:     "negative mention: the text says the bare push is refused",
	},
}

var (
	inlineSpan  = regexp.MustCompile("`([^`\n]+)`")
	placeholder = regexp.MustCompile(`<[^<>\n]+>`)
)

// actionSpan is one inline command span of an action text.
type actionSpan struct {
	raw  string // the span as written, placeholders included
	line string // the line it sits on
}

// commandSpans returns every inline backtick span that starts with `git `, `agent-config ` or
// `agi `, outside fenced code blocks. Fenced blocks hold the PRD, sprint page and roadmap templates, not
// commands the agent runs. Slash commands ({{.Cmd}} renders to /prd, /sprint) never start with
// any of these words, so the prefix filter skips them.
func commandSpans(text string) []actionSpan {
	var spans []actionSpan
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		for _, m := range inlineSpan.FindAllStringSubmatch(line, -1) {
			if strings.HasPrefix(m[1], "git ") || strings.HasPrefix(m[1], "agent-config ") || strings.HasPrefix(m[1], "agi ") {
				spans = append(spans, actionSpan{raw: m[1], line: line})
			}
		}
	}
	return spans
}

// exemptionFor returns the exemption that covers span, if any. Every occurrence of the span on
// its line must sit inside the exemption's context, so a second, real use of the same command on
// that line is still replayed.
func exemptionFor(action string, s actionSpan) *actionExemption {
	quoted := "`" + s.raw + "`"
	for i, e := range actionExemptions {
		inContext := strings.Count(s.line, e.context) * strings.Count(e.context, quoted)
		if e.action == action && e.command == s.raw && inContext > 0 && strings.Count(s.line, quoted) == inContext {
			return &actionExemptions[i]
		}
	}
	return nil
}

// planningWithPRD renders the planning action's text, followed by its planner agents' texts (the
// same guard holds them), as installed for a runtime with prd at the
// same scope, so prd's PRD input section is composed into it (catalog.Compose).
func planningWithPRD(t *testing.T, rt tiers.Runtime) string {
	t.Helper()
	home := t.TempDir()
	cfg := config.Default()
	cfg.Catalog = append(cfg.Catalog, config.Entry{Item: prd.PRD, Runtimes: []tiers.Runtime{rt}})
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	ctx := catalog.Context{Config: cfg, Paths: p}
	action, agents := "", ""
	for _, op := range planning.Item().Ops(ctx, config.Entry{Item: planning.Planning}, rt) {
		if op.Kind != manifest.KindFile {
			continue
		}
		base := filepath.Base(op.Path)
		if base == "planning.md" || (base == "SKILL.md" && filepath.Base(filepath.Dir(op.Path)) == planning.Planning) {
			if !strings.Contains(op.Content, "## PRD input") {
				t.Fatalf("%s: planning text lacks the composed PRD input section", rt)
			}
			action = op.Content
		} else if strings.Contains(op.Path, "planner-") {
			agents += "\n" + op.Content
		}
	}
	if action == "" || agents == "" {
		t.Fatalf("%s: planning action op %t, planner agent ops %t", rt, action != "", agents != "")
	}
	return action + agents
}

// replayCommand runs one Bash command through `agi run hook <guard>` and reports whether it was denied.
func replayCommand(t *testing.T, guard, transcript, cwd, command string) bool {
	t.Helper()
	stdin, err := json.Marshal(map[string]any{
		"session_id": "s", "transcript_path": transcript, "cwd": cwd,
		"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": map[string]any{"command": command},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	withStdin(t, string(stdin))
	code, out, errs := run("run", "hook", guard)
	if code != 0 || errs != "" {
		t.Fatalf("hook %s on %q: code %d stderr %q", guard, command, code, errs)
	}
	return strings.Contains(out, `"permissionDecision":"deny"`)
}

// sprintSetup makes, under sandbox, the checkouts and the products.json that the sprint action works on, and
// returns a PRD file and the company folder.
func sprintSetup(t *testing.T, sandbox string) (file, company string) {
	t.Helper()
	t.Setenv("HOME", filepath.Join(sandbox, "home"))
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	prds := filepath.Join(sandbox, "prds")
	company = filepath.Join(sandbox, "company")
	for _, dir := range []string{prds, company} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		gitSetup(t, dir, "init", "-q")
		gitSetup(t, dir, "remote", "add", "origin", "https://example.invalid/"+filepath.Base(dir)+".git")
	}
	file = filepath.Join(prds, "a.md")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	pf := &products.File{
		Products: []products.Product{{ID: "alpha", Name: "Alpha", PRDPath: prds, PRDRemote: "https://example.invalid/prds.git"}},
		Company:  &products.Company{Path: company, Remote: "https://example.invalid/company.git"},
	}
	path, err := products.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := products.Save(path, pf); err != nil {
		t.Fatal(err)
	}
	return file, company
}

// TestActionTemplateCommandsPassGuards renders the real prd, sprint and planning (with prd
// composed in) action texts for every runtime and replays each inline git, agent-config
// and agi command through the action's guard, so a text that tells the agent to run a command its own
// guard denies fails here.
func TestActionTemplateCommandsPassGuards(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the guards replay POSIX paths and commands")
	}
	actions := []struct {
		name, guard, slash string
		text               func(*testing.T, tiers.Runtime) string
		cwd                string // sandbox folder the action pushes from, "" for a repository connected to a plan repo
	}{
		{"prd", "prd-guard", "/prd", func(_ *testing.T, rt tiers.Runtime) string { return prd.PRDMarkdown(rt) }, ""},
		{"sprint", "sprint-guard", "/sprint", func(_ *testing.T, rt tiers.Runtime) string { return sprint.SprintMarkdown(rt) }, "company"},
		{"planning", "planning-guard", "/planning", planningWithPRD, ""},
	}
	for _, a := range actions {
		for _, rt := range tiers.Runtimes {
			t.Run(a.name+"/"+string(rt), func(t *testing.T) {
				text := a.text(t, rt)
				var sandbox, cwd, file, company, product string
				if a.cwd == "" {
					r := planrepotest.New(t)
					code := r.A.Connect(r)
					sandbox, cwd, product = filepath.Dir(code.Dir), code.Dir, "app"
					company = filepath.Join(sandbox, "company")
					file = filepath.Join(code.Clone.Root, planrepo.PRDsDir, product, "a.md")
					planrepotest.WriteText(t, file, "", 0o644)
				} else {
					var err error
					if sandbox, err = filepath.EvalSymlinks(t.TempDir()); err != nil {
						t.Fatal(err)
					}
					product = "alpha"
					file, company = sprintSetup(t, sandbox)
					cwd = filepath.Join(sandbox, a.cwd)
				}
				line, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": "<command-name>" + a.slash + "</command-name>"}})
				transcript := filepath.Join(sandbox, "transcript.jsonl")
				if err := os.WriteFile(transcript, append(line, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}

				// Concrete values for the placeholders the texts use; any other placeholder is a
				// plain word.
				fill := strings.NewReplacer("<branch>", "main", "<file>", file, "<product>", product, "<dir>", company)
				spans := commandSpans(text)
				if len(spans) == 0 {
					t.Fatalf("%s %s: no command spans found", a.name, rt)
				}
				if a.name == "planning" {
					for _, want := range []string{"agi run query ", "agi run plan new ", "agi catalog "} {
						if !slices.ContainsFunc(spans, func(s actionSpan) bool { return strings.HasPrefix(s.raw, want) }) {
							t.Errorf("planning %s: no %q span found", rt, want)
						}
					}
				}
				used := map[int]bool{}
				for _, s := range spans {
					command := placeholder.ReplaceAllString(fill.Replace(s.raw), "x")
					denied := replayCommand(t, a.guard, transcript, cwd, command)
					if e := exemptionFor(a.name, s); e != nil {
						for i := range actionExemptions {
							if &actionExemptions[i] == e {
								used[i] = true
							}
						}
						if !denied {
							t.Errorf("%s %s: stale exemption, %q (%s) is no longer denied by %s", a.name, rt, s.raw, e.why, a.guard)
						}
						continue
					}
					if denied {
						t.Errorf("%s %s: command %q (replayed as %q) is DENIED by %s\n  in: %s", a.name, rt, s.raw, command, a.guard, strings.TrimSpace(s.line))
					}
				}
				for i, e := range actionExemptions {
					if e.action == a.name && !used[i] {
						t.Errorf("%s %s: stale exemption, %q with context %q no longer appears in the text", a.name, rt, e.command, e.context)
					}
				}
			})
		}
	}
}
