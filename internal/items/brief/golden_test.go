package brief

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	goldens "github.com/elvisgastelum/agent-config/internal/golden"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

type goldenOp struct {
	Kind, Path, Label       string
	Content, Matcher, Event *string
	Command                 *string
	Executable              bool
}

type golden struct {
	Constants map[string]string `json:"constants"`
	Home      string            `json:"home"`
	Project   string            `json:"project"`
	Markdown  []struct {
		Runtime  tiers.Runtime
		Models   struct{ Fast, Balanced, Deep string }
		BriefDir string
		Text     string
	} `json:"markdown"`
	Ops []struct {
		Scope   string
		Runtime tiers.Runtime
		Ops     []goldenOp
	} `json:"ops"`
}

// firstDiff reports the first differing byte offset with context from both texts.
func firstDiff(got, want string) string {
	i := 0
	for i < len(got) && i < len(want) && got[i] == want[i] {
		i++
	}
	ctx := func(s string) string {
		lo, hi := max(i-30, 0), min(i+30, len(s))
		if lo > len(s) {
			lo = len(s)
		}
		return s[lo:hi]
	}
	return fmt.Sprintf("first difference at byte %d (got %d bytes, want %d):\n  golden: %q\n  go:     %q", i, len(got), len(want), ctx(want), ctx(got))
}

func loadGolden(t *testing.T) golden {
	t.Helper()
	raw, err := os.ReadFile("testdata/brief.json")
	if err != nil {
		t.Fatal(err)
	}
	var g golden
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func eq(t *testing.T, name, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: %s", name, firstDiff(got, want))
	}
}

// eqListed is eq for a unit-golden key: a mismatch is tolerated when testdata/differences lists key.
func eqListed(t *testing.T, listed goldens.Listed, key, name, got, want string) {
	t.Helper()
	if got != want && listed.MatchKey(key) == nil {
		t.Errorf("%s: %s (key %s)", name, firstDiff(got, want), key)
	}
}

func loadListed(t *testing.T) goldens.Listed {
	t.Helper()
	listed, err := goldens.LoadListed()
	if err != nil {
		t.Fatal(err)
	}
	return listed
}

func TestGoldenConstants(t *testing.T) {
	listed := loadListed(t)
	g := loadGolden(t)
	want := map[string]string{
		"BRIEF_HINT":           Hint,
		"FAST_REVIEW_APPROVAL": FastReviewApproval,
		"BRIEF_GUARD_MATCHER":  GuardMatcher,
	}
	if len(g.Constants) != len(want) {
		t.Errorf("fixture has %d constants, test maps %d", len(g.Constants), len(want))
	}
	for key, w := range g.Constants {
		got, ok := want[key]
		if !ok {
			t.Errorf("constant %s has no Go counterpart", key)
			continue
		}
		eqListed(t, listed, goldens.UnitScenario+"/brief/constants/"+key, key, got, w)
	}
	eqListed(t, listed, goldens.UnitScenario+"/brief/constants/BRIEF_GUARD_MATCHER", "GuardMatcher", GuardMatcher, "^(?:Agent|Task|Bash|Write|mcp__t3-code__delegate_task|mcp__t3-code__t3_thread_launch|mcp__t3-code__create_threads)$")
}

func TestGoldenMarkdown(t *testing.T) {
	listed := loadListed(t)
	g := loadGolden(t)
	if len(g.Markdown) != 16 {
		t.Fatalf("fixture has %d markdown entries, want 16", len(g.Markdown))
	}
	perRuntime := map[tiers.Runtime]int{}
	for _, c := range g.Markdown {
		perRuntime[c.Runtime]++
		ms := content.Models{Fast: c.Models.Fast, Balanced: c.Models.Balanced, Deep: c.Models.Deep}
		eqListed(t, listed, goldens.UnitScenario+"/brief/texts/Markdown/"+string(c.Runtime)+"/"+c.Models.Fast, fmt.Sprintf("Markdown(%s, %s, %s)", c.Runtime, c.Models.Fast, c.BriefDir), tsText(t, Markdown(c.Runtime, ms, c.BriefDir)), c.Text)
	}
	for _, r := range tiers.Runtimes {
		if perRuntime[r] != 4 {
			t.Errorf("fixture has %d entries for runtime %s, want 4", perRuntime[r], r)
		}
	}
}

// tsText turns the Windows-only Git for Windows paragraph back into the TypeScript text, so
// the rest of the produced text is still compared with the golden on Windows.
func tsText(t *testing.T, s string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		if strings.Contains(s, content.PythonFallback) && !strings.Contains(s, content.PythonFallbackWindows) {
			t.Errorf("text has the store fallback paragraph without the Windows one (content.PythonFallbackWindows)")
		}
		return strings.ReplaceAll(s, content.PythonFallbackWindows, content.PythonFallback)
	}
	return s
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func TestGoldenOps(t *testing.T) {
	listed := loadListed(t)
	g := loadGolden(t)
	if len(g.Ops) != 8 {
		t.Fatalf("fixture has %d op groups, want 8", len(g.Ops))
	}
	p := paths.New(map[string]string{"HOME": g.Home}, paths.Posix(), func() string { return g.Home })
	ctx := catalog.Context{Config: config.Default(), Paths: p}
	for _, c := range g.Ops {
		name := c.Scope + "/" + string(c.Runtime)
		unit := goldens.UnitScenario + "/brief/ops/" + name + "/"
		project, base := "", g.Home
		if c.Scope == "project" {
			project, base = g.Project, g.Project
		}
		got := Ops(ctx, config.Entry{Item: content.Brief, Project: project, Runtimes: []tiers.Runtime{c.Runtime}}, c.Runtime)
		var want []goldenOp
		for _, w := range c.Ops {
			// A listed op is one Go does not produce (the guard script: here it is `agi hook brief-guard`).
			if listed.MatchKey(unit+"missing/"+strings.TrimPrefix(w.Path, "/")) != nil {
				continue
			}
			want = append(want, w)
		}
		if len(got) != len(want) {
			if listed.MatchKey(unit+"count") == nil {
				t.Errorf("%s: got %d ops, want %d", name, len(got), len(want))
			}
			continue
		}
		for i, w := range want {
			op := got[i]
			label := fmt.Sprintf("%s op %d (%s)", name, i, w.Path)
			field := func(f, got, want string) {
				t.Helper()
				eqListed(t, listed, fmt.Sprintf("%s%d/%s", unit, i, f), label+" "+f, got, want)
			}
			field("path", op.Path, filepath.Join(base, w.Path))
			field("kind", string(op.Kind), w.Kind)
			field("label", op.Label, w.Label)
			field("runtime", string(op.Runtime), string(c.Runtime))
			field("component", op.Component, "catalog")
			field("item", op.Item, "")
			if w.Kind == "file" {
				field("content", op.Content, str(w.Content))
				if op.Executable != w.Executable {
					t.Errorf("%s: executable = %v, want %v", label, op.Executable, w.Executable)
				}
				continue
			}
			field("matcher", op.Matcher, str(w.Matcher))
			field("event", op.Event, str(w.Event))
			if op.Kind != manifest.KindJSONHook && listed.MatchKey(fmt.Sprintf("%s%d/kind", unit, i)) == nil {
				t.Errorf("%s: kind = %s", label, op.Kind)
			}
			wantCmd := hookcmd.ShimPath(p)
			if project != "" {
				wantCmd = "agi"
			}
			field("command", op.Command, wantCmd)
			if (strings.Join(op.Args, " ") != "hook brief-guard" || len(op.Args) != 2) && listed.MatchKey(fmt.Sprintf("%s%d/args", unit, i)) == nil {
				t.Errorf("%s: args = %q", label, op.Args)
			}
			field("onFailure", op.OnFailure, "block")
		}
	}
}
