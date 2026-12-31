package all_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/items/loop"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

const planRepoHeading = "## In a plan repo"

// actionTexts installs the actions with the given items for one runtime and returns the texts: the actions by name, the
// planner agents together as "planner", the rest as "rest".
func actionTexts(t *testing.T, rt tiers.Runtime, tracking string, items ...string) map[string]string {
	t.Helper()
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home, "USERPROFILE": home}, paths.Current(), func() string { return home })
	cfg := config.Default()
	cfg.Plans.Tracking = tracking
	for _, item := range append([]string{"continue", "brief", "planning", "prd", "sprint"}, items...) {
		cfg.Catalog = append(cfg.Catalog, config.Entry{Item: item, Runtimes: []tiers.Runtime{rt}})
	}
	plan, err := app.New(p).BuildPlan(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, planned := range plan.Ops {
		op := planned.Op
		path := filepath.ToSlash(op.Path)
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if name == "SKILL" {
			name = filepath.Base(filepath.Dir(path))
		}
		switch {
		case strings.HasPrefix(name, "planner-"):
			name = "planner"
		case name != "continue" && name != "brief" && name != "planning" && name != "prd" && name != "sprint":
			name = "rest"
		}
		text := op.Content
		if strings.HasSuffix(path, ".toml") {
			text = strings.NewReplacer(`\n`, "\n", `\"`, `"`).Replace(text)
		}
		// On Windows the texts name the folder of the briefs in full (RIG-110), and each install has a home of its own.
		out[name] += strings.NewReplacer(strings.ReplaceAll(home, `\`, `\\`), "~", home, "~").Replace(text)
	}
	for _, name := range []string{"continue", "brief", "planning", "planner", "prd", "sprint"} {
		if out[name] == "" {
			t.Fatalf("%s: no text of %s", rt, name)
		}
	}
	return out
}

func wantAll(t *testing.T, what, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s lacks %q", what, want)
		}
	}
}

// TestPlanRepoSections: only an install for a plan repo has the rules for one, once, in every runtime.
func TestPlanRepoSections(t *testing.T) {
	targets := []string{"continue", "brief", "planning"}
	for _, rt := range tiers.Runtimes {
		plain := actionTexts(t, rt, "")
		for _, mode := range []string{"local", "git", "kaneo"} {
			got := actionTexts(t, rt, mode, "track")
			for _, name := range append(targets, "planner", "prd", "sprint") {
				if got[name] != plain[name] {
					t.Errorf("%s: %s changes with the tracking %s", rt, name, mode)
				}
			}
		}
		for _, name := range targets {
			if strings.Contains(plain[name], planRepoHeading) || strings.Contains(plain[name], "planRepo") {
				t.Errorf("%s: %s has the plan repo rules without a plan repo", rt, name)
			}
		}
		if strings.Contains(plain["planner"], "planRepo") {
			t.Errorf("%s: the planners have the plan repo rules without a plan repo", rt)
		}
		team := actionTexts(t, rt, "plan-repo", "track")
		for what, got := range map[string]map[string]string{
			"track": team, "mcp-server": actionTexts(t, rt, "", "mcp-server"), "both": actionTexts(t, rt, "plan-repo", "track", "mcp-server"),
		} {
			for _, name := range append(targets, "planner") {
				if got[name] != team[name] {
					t.Errorf("%s: %s with %s is not as with track", rt, name, what)
				}
			}
		}
		for _, name := range targets {
			before, section, _ := strings.Cut(team[name], planRepoHeading)
			if strings.TrimSpace(before) != strings.TrimSpace(plain[name]) || strings.Contains(section, planRepoHeading) {
				t.Errorf("%s: %s is not the plain text and one section", rt, name)
			}
			t.Logf("%s %s: %d bytes, %d with a plan repo", rt, name, len(plain[name]), len(team[name]))
			wantAll(t, string(rt)+" "+name, section,
				"names a `planRepo` do these rules count; otherwise skip this section",
				"When it warns that a push was rejected or did not reach the server, go on",
				"Stop only when it names a conflict in the same lines of a text or in the same page.",
				"Never run git in agi's clone of the plan repo, and never delete or move a file there.",
				"UPDATE plan SET state = 'archived'")
			if rt != tiers.Claude {
				wantAll(t, string(rt)+" "+name, section, "Call the `inbox` tool of the `agi` MCP server")
			}
		}
		_, cont, _ := strings.Cut(team["continue"], planRepoHeading)
		wantAll(t, string(rt)+" continue", cont,
			"and always again before you close a ticket",
			"the parent sets it back to `todo` and releases its claim",
			"tell the user that `agi run plan move` copies those plans there",
			"Only when `tracking` is `kaneo` in that file or in `.plans/settings.local.json` of the main checkout, which wins, or, when neither sets it, as `plans.tracking`",
			"claim it with the `claim` tool or `agi run claim <ID>`, and start only when the answer says `claimed`",
			"so write no `ticket_sessions` row at all",
			"The parent claims every picked ticket in its own session",
			"`pending` means that agi could not push the claim",
			"commit none with the work",
			"when it names another repository, do not claim it",
			"set `repo` of a ticket you create")
		if has := strings.Contains(cont, "agi may not be able to tell your sessions apart"); has != (rt == tiers.OpenCode || rt == tiers.Pi) {
			t.Errorf("%s: continue doubts the session: %v", rt, has)
		}
		_, brief, _ := strings.Cut(team["brief"], planRepoHeading)
		wantAll(t, string(rt)+" brief", brief, "set `repo` of each ticket you create", "and those in progress in this repository that `agi run claim` lists under no teammate", "at the start and before closing a ticket", "claim each ticket before starting it", "wins over this brief")
		_, planning, _ := strings.Cut(team["planning"], planRepoHeading)
		forbidden := "Never call `claim`, `progress`, `decide` or `block` of the `agi` MCP server, and never run `agi run claim`."
		wantAll(t, string(rt)+" planning", planning, forbidden)
		if has := strings.Contains(planning, "Nothing stops such a call here"); has == (rt == tiers.Claude) {
			t.Errorf("%s: planning says that nothing stops a write: %v", rt, has)
		}
		wantAll(t, string(rt)+" planners", team["planner"], "Never call the tools `claim`, `progress`, `decide` and `block`", "never run `agi run claim`", "set `repo` of each ticket")
		wantAll(t, string(rt)+" planning", planning, "set `repo` of each ticket", "tell the user to settle it there")
		wantAll(t, string(rt)+" rest", team["rest"], "never delete or move a file there", "always before you close a ticket")
	}
}

// The waves that /continue and /brief pick from are those of the repository.
func TestWaveQueryInTexts(t *testing.T) {
	for _, rt := range tiers.Runtimes {
		texts := actionTexts(t, rt, "")
		for _, name := range []string{"continue", "brief"} {
			wantAll(t, string(rt)+" "+name, texts[name], loop.WaveQuery, loop.ListPlans)
		}
	}
}

// pullOrRebase are the only places where a text may name a pull or a rebase: those that forbid it, and the pull of the
// code repository after a merge.
var pullOrRebase = []string{
	"Never run git to add, commit, push, pull or rebase",
	"(no rebase, no force-push)",
	"git checkout <default-branch> && git pull",
	"git checkout <epic-branch> && git pull",
}

var (
	pullWord = regexp.MustCompile(`(?i)\brebas|\bpull\b`)
	pullNoun = regexp.MustCompile(`(?i)\bpull requests?\b`)
	stopPush = regexp.MustCompile(`(?i)[^.:]*\bstop\b[^.]*\b(push|pushed|rejected)\b[^.]*`)
)

// TestNoTextPullsThePlanRepo: agi fetches, merges and retries, so no text tells a model to, and none stops because a
// push was rejected.
func TestNoTextPullsThePlanRepo(t *testing.T) {
	for _, rt := range tiers.Runtimes {
		for name, text := range actionTexts(t, rt, "plan-repo", "track", "mcp-server", "commit", "t3-code-integration") {
			left := pullNoun.ReplaceAllString(text, "")
			for _, ok := range pullOrRebase {
				left = strings.ReplaceAll(left, ok, "")
			}
			for _, line := range strings.Split(left, "\n") {
				if pullWord.MatchString(line) {
					t.Errorf("%s %s tells to pull or rebase: %s", rt, name, line)
				}
			}
			if at := stopPush.FindString(text); at != "" {
				t.Errorf("%s %s stops on a push: %s", rt, name, at)
			}
		}
	}
}

// TestPagesLeaveAPushToAgi: /prd and /sprint go on after a rejected push, and stop for a page that both sides changed.
func TestPagesLeaveAPushToAgi(t *testing.T) {
	for _, rt := range tiers.Runtimes {
		texts := actionTexts(t, rt, "plan-repo", "track")
		for name, both := range map[string]string{
			"prd":    "A warning says that the PRD was changed on this machine and in the plan repo:** the file now holds both versions",
			"sprint": "A warning says that a page was changed on this machine and in the plan repo:** the file now holds both versions",
		} {
			wantAll(t, string(rt)+" "+name, texts[name], both,
				"when somebody else pushed meanwhile it takes their changes in and pushes again",
				"Any other warning that something was not pushed:** tell the user. The change is kept on this machine, and a later agi command shares it.",
				"Never run git to add, commit, push, pull or rebase",
				"Never call the tools `claim`, `progress`, `decide` and `block`")
		}
	}
}

// TestPlanRepoSectionFollowsTheItems: the installed actions gain and lose the section with the mode of the track item and
// with the mcp-server item, for the user and in a project.
func TestPlanRepoSectionFollowsTheItems(t *testing.T) {
	for _, scope := range []string{"user", "project"} {
		t.Run(scope, func(t *testing.T) {
			home := t.TempDir()
			a := app.New(paths.New(map[string]string{"HOME": home, "USERPROFILE": home}, paths.Current(), func() string { return home }))
			root, project := home, ""
			if scope == "project" {
				project = t.TempDir()
				root = project
			}
			file := filepath.Join(root, ".claude", "skills", "continue", "SKILL.md")
			entry := func(item string) config.Entry {
				return config.Entry{Item: item, Project: project, Runtimes: []tiers.Runtime{tiers.Claude}}
			}
			setMode := func(cfg *config.Config, mode string) {
				cfg.Plans.Tracking = mode
				if project == "" {
					return
				}
				settings := filepath.Join(project, ".plans", "settings.json")
				if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(settings, []byte(`{"tracking": "`+mode+`"}`), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want := func(when string, section bool) {
				t.Helper()
				got := readSprint(t, file)
				if n := strings.Count(got, planRepoHeading); n > 1 || (n == 1) != section {
					t.Errorf("%s: %d sections, want one: %v", when, n, section)
				}
			}
			uninstall := func(item string) {
				t.Helper()
				if _, err := a.UninstallSelection(app.Selection{Key: catalog.EntryKey(item, project)}, false); err != nil {
					t.Fatal(err)
				}
			}
			cfg := config.Default()
			cfg.Catalog = []config.Entry{entry("continue")}
			composeInstall(t, a, cfg, catalog.EntryKey("continue", project))
			plain := readSprint(t, file)
			cfg.Catalog = append(cfg.Catalog, entry("track"))
			for _, mode := range []string{"plan-repo", "local", "plan-repo"} {
				setMode(&cfg, mode)
				composeInstall(t, a, cfg, catalog.EntryKey("track", project))
				want(mode, mode == "plan-repo")
			}
			if project != "" {
				setMode(&cfg, "later")
				composeInstall(t, a, cfg, catalog.EntryKey("continue", project))
				want("settings of a later agi", true)
				setMode(&cfg, "plan-repo")
			}
			cfg.Catalog = append(cfg.Catalog, entry("mcp-server"))
			composeInstall(t, a, cfg, catalog.EntryKey("mcp-server", project))
			want("both items", true)
			uninstall("mcp-server")
			want("without mcp-server", true)
			uninstall("track")
			if got := readSprint(t, file); got != plain {
				t.Error("uninstalling track left its section")
			}
		})
	}
}
