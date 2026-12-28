package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/hookfixtures"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

const (
	runUsageTail = "\nRun agent-config --help for usage.\n"
	nothingToRun = "No installed item has commands. `agi catalog` lists the items; add one with `agi install <item>`.\n"
)

// saveInstalls saves a configuration with the items installed in project, "" at user scope.
func saveInstalls(t *testing.T, project string, items ...string) {
	t.Helper()
	cfg := config.Default()
	for _, item := range items {
		cfg.Catalog = append(cfg.Catalog, config.Entry{Item: item, Project: project, Runtimes: []tiers.Runtime{tiers.Claude}})
	}
	if err := app.New(paths.FromOS()).SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
}

// breakConfig leaves a config.json that cannot be read.
func breakConfig(t *testing.T) {
	t.Helper()
	path := paths.FromOS().ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func itemCommands() []commands.Command {
	return slices.DeleteFunc(commands.All(), func(c commands.Command) bool { return c.Core() })
}

// commandForms is the ways to call a registered command: a core command by its name, an item
// command under run and, while it has it, by its old name.
func commandForms(name string) [][]string {
	_, c, _, _ := commands.Find([]string{name})
	var forms [][]string
	if !c.Core() {
		forms = append(forms, []string{commands.Run, name})
	}
	if c.Core() || registry[name].oldName {
		forms = append(forms, []string{name})
	}
	return forms
}

// formsWith is the forms of every command whose registration passes keep.
func formsWith(t *testing.T, keep func(registration) bool) [][]string {
	t.Helper()
	var forms [][]string
	for _, name := range slices.Sorted(maps.Keys(registry)) {
		if keep(registry[name]) {
			forms = append(forms, commandForms(name)...)
		}
	}
	if len(forms) == 0 {
		t.Fatal("no command matches")
	}
	return forms
}

// setOldName gives the command its top-level name, or takes it away, for this test, so that a
// test of both names does not depend on which commands moved under run only.
func setOldName(t *testing.T, name string, on bool) registration {
	t.Helper()
	saved, ok := registry[name]
	if !ok {
		t.Fatalf("%s is not registered", name)
	}
	t.Cleanup(func() { registry[name] = saved })
	r := saved
	r.oldName = on
	registry[name] = r
	return r
}

// withOldNames gives the commands their top-level names for this test.
func withOldNames(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		setOldName(t, name, true)
	}
}

// listing is what bare `agi run` prints when the item is the only one installed.
func listing(item string) (string, []string) {
	var names []string
	width := 8
	for _, c := range itemCommands() {
		if slices.Contains(c.Owners, item) {
			names = append(names, c.Name)
			width = max(width, len(c.Name))
		}
	}
	out := "Commands of your installed items (`agi run <command> --help` shows the options of one):\n"
	for _, name := range names {
		out += fmt.Sprintf("  %-*s  %s\n", width, name, registry[name].build().Short)
	}
	return out, names
}

// wantRun runs args and checks the exit code and both streams exactly.
func wantRun(t *testing.T, code int, out, errs string, args ...string) {
	t.Helper()
	if c, o, e := run(args...); c != code || o != out || e != errs {
		t.Errorf("%q: code %d stdout %q stderr %q\nwant code %d stdout %q stderr %q", args, c, o, e, code, out, errs)
	}
}

func TestRunListsInstalledCommands(t *testing.T) {
	contentEnv(t)
	wantRun(t, ExitOK, nothingToRun, "", "run")
	for _, item := range []string{"sprint", "planning", "statusline"} {
		saveInstalls(t, "", item)
		want, names := listing(item)
		if item == "sprint" && !slices.Equal(names, []string{"products", "company", "prd", "sprint", "hook"}) {
			t.Errorf("sprint gives %q", names)
		}
		wantRun(t, ExitOK, want, "", "run")
	}

	project := t.TempDir()
	sub := filepath.Join(project, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	saveInstalls(t, project, "sprint")
	wantRun(t, ExitOK, nothingToRun, "", "run")
	t.Chdir(sub)
	want, _ := listing("sprint")
	wantRun(t, ExitOK, want, "", "run")
}

func TestRunRefusesWhatIsNotInstalled(t *testing.T) {
	contentEnv(t)
	for _, c := range itemCommands() {
		if c.Name == "hook" || c.Name == "statusline" {
			continue
		}
		args := []string{"run", c.Name}
		if c.Name == "query" {
			args = append(args, "SELECT 1")
		}
		code, out, errs := run(args...)
		if code != ExitUsage || out != "" || !strings.Contains(errs, "`agi run "+c.Name+"`") ||
			!strings.Contains(errs, "`agi install "+c.Owners[0]+"`") {
			t.Errorf("%q: code %d stdout %q stderr %q", args, code, out, errs)
		}
	}
	wantRun(t, ExitUsage, "", "error: `agi run sprint` needs the item sprint, which is not installed: run `agi install sprint`"+runUsageTail,
		"run", "sprint")
	wantRun(t, ExitUsage, "", "error: `agi run products list` needs the item prd or sprint, and none is installed: run for example `agi install prd`"+runUsageTail,
		"run", "products", "list")
	wantRun(t, ExitUsage, "", "error: `agi run plan new` needs the item planning, continue or brief, and none is installed: run for example `agi install planning`"+runUsageTail,
		"run", "plan", "new", "ticket", "x", "y")
	if _, err := os.Stat(".plans"); !os.IsNotExist(err) {
		t.Errorf(".plans exists: %v", err)
	}
}

func TestRunAcceptsAnyOwner(t *testing.T) {
	ready := filepath.Join(checkFixtureDir, "ready.md")
	list, check := []string{"run", "products", "list"}, []string{"run", "prd", "check", ready}
	show, next := []string{"run", "company", "show"}, []string{"run", "sprint", "next"}
	for _, tc := range []struct {
		item              string
		accepted, refused [][]string
		why               string
	}{
		{"prd", [][]string{list, check}, [][]string{show, next}, "needs the item sprint"},
		{"sprint", [][]string{list, check}, nil, ""},
		{"planning", nil, [][]string{list, check, show, next}, "needs the item "},
	} {
		t.Run(tc.item, func(t *testing.T) {
			contentEnv(t)
			saveInstalls(t, "", tc.item)
			for _, args := range tc.accepted {
				if code, _, errs := run(args...); code != ExitOK || errs != "" {
					t.Errorf("%q: code %d stderr %q", args, code, errs)
				}
			}
			for _, args := range tc.refused {
				if code, out, errs := run(args...); code != ExitUsage || out != "" || !strings.Contains(errs, tc.why) {
					t.Errorf("%q: code %d stdout %q stderr %q", args, code, out, errs)
				}
			}
		})
	}
}

// The commands that moved under `agi run` are unknown at the top level and write nothing.
func TestOldTopLevelNamesAreUnknown(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "sprint")
	file := filepath.Join(filepath.Dir(paths.FromOS().ConfigPath()), "products.json")
	dir := t.TempDir()
	// A flag of products or company is refused before the unknown command is.
	unknown := func(name string) string { return fmt.Sprintf("unknown command %q", name) }
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"products", "add", "x", "--prd-path", dir}, "--prd-path only applies to run products"},
		{[]string{"company", "set", "--path", dir}, "--path only applies to run company"},
		{[]string{"products", "add", "x"}, unknown("products")},
		{[]string{"company", "set"}, unknown("company")},
		{[]string{"prd", "id", "x"}, unknown("prd")},
		{[]string{"sprint", "next"}, unknown("sprint")},
	} {
		args := tc.args
		wantRun(t, ExitUsage, "", "error: "+tc.want+runUsageTail, args...)
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("%q: products.json exists: %v", args, err)
		}
	}
}

func TestRunChecksTheProjectFlag(t *testing.T) {
	contentEnv(t)
	project := t.TempDir()
	saveInstalls(t, project, "planning")
	if code, _, errs := run("run", "query", "SELECT 1"); code != ExitUsage || !strings.Contains(errs, "none is installed") {
		t.Fatalf("without --project: code %d stderr %q", code, errs)
	}
	// What the command then says is its own: the same as under the old name.
	setOldName(t, "query", true)
	code, out, errs := run("query", "--project", project, "SELECT 1")
	wantRun(t, code, out, errs, "run", "query", "--project", project, "SELECT 1")
}

func TestRunWarnsWhenItCannotTell(t *testing.T) {
	contentEnv(t)
	breakConfig(t)
	for _, args := range [][]string{{"run", "products", "list"}, {"run", "plan", "progress"}} {
		_, _, errs := run(args...)
		if !strings.Contains(errs, "running the command anyway") || strings.Contains(errs, "is installed: run") {
			t.Errorf("%q: stderr %q", args, errs)
		}
	}
	code, out, errs := run("run")
	if code != ExitOK || out != nothingToRun || !strings.HasPrefix(errs, "agent-config: warning: this list may be incomplete: ") {
		t.Errorf("run: code %d stdout %q stderr %q", code, out, errs)
	}
}

// The commands that a runtime's settings run are never refused.
func TestRunNeverRefusesSettingsCommands(t *testing.T) {
	dir, cases := readGuardFixtures(t)
	c := cases[0]
	contentEnv(t)
	sandbox := hookfixtures.Sandbox(t, dir, c.Tree)
	h := c.Hook
	for _, k := range guardEnvVars {
		t.Setenv(k, hookfixtures.Expand(h.Env[k], sandbox))
	}
	home := filepath.Join(sandbox, "home")
	if v, ok := h.Env["HOME"]; ok {
		home = hookfixtures.Expand(v, sandbox)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(hookfixtures.Expand(h.Cwd, sandbox))

	setOldName(t, "hook", true)
	setOldName(t, "statusline", true)
	check := func() {
		t.Helper()
		for stdin, args := range map[string][]string{
			hookfixtures.Expand(h.Stdin, sandbox):      {"hook", "read-guard"},
			`{"model":{"display_name":"Opus"}}` + "\n": {"statusline"},
		} {
			withStdin(t, stdin)
			code, out, errs := run(args...)
			if code != ExitOK || out == "" || (args[0] == "hook" && !strings.Contains(out, `"permissionDecision":"deny"`)) {
				t.Errorf("%q: code %d stdout %q stderr %q", args, code, out, errs)
			}
			withStdin(t, stdin)
			wantRun(t, code, out, errs, append([]string{"run"}, args...)...)
		}
	}
	check()
	breakConfig(t)
	check()
}

func TestRunMatchesTheOldName(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "prd", "continue")
	for _, tc := range []struct {
		code int
		args []string
	}{
		{ExitOK, []string{"products", "list", "--json"}},
		{ExitUsage, []string{"prd", "id"}},
		{ExitUsage, []string{"query", "--bogus", "SELECT 1"}},
		{ExitUsage, []string{"delegate", "bogus", "task"}},
		{ExitOK, []string{"products", "--version"}},
	} {
		setOldName(t, tc.args[0], true)
		code, out, errs := run(tc.args...)
		// delegate refuses to nest before it reads the role.
		if code != tc.code && code != ExitNested {
			t.Errorf("%q: code %d stderr %q, want %d", tc.args, code, errs, tc.code)
		}
		wantRun(t, code, out, errs, append([]string{"run"}, tc.args...)...)
	}
}

func TestRunUsageErrors(t *testing.T) {
	contentEnv(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"run", "bogus"}, `unknown command "run bogus"`},
		{[]string{"run", "catalog"}, "`agi run` runs the commands of installed items; use `agi catalog`"},
		{[]string{"run", "--json"}, "--json does not apply to run"},
		{[]string{"run", "--", "products"}, "write the command before --: `agi run products`"},
	} {
		wantRun(t, ExitUsage, "", "error: "+tc.want+runUsageTail, tc.args...)
	}
}

func TestRunHelp(t *testing.T) {
	contentEnv(t)
	wantRun(t, ExitOK, runHelpText("")+"\n", "", "run", "--help")
	wantRun(t, ExitOK, runHelpText("plan")+"\n", "", "run", "plan", "new", "--help")
	for _, c := range itemCommands() {
		text := runHelpText(c.Name)
		wantRun(t, ExitOK, text+"\n", "", "run", c.Name, "--help")
		if !strings.Contains(text, "\nComes with the item "+orList(c.Owners)+".\n") {
			t.Errorf("%s does not name its owners:\n%s", c.Name, text)
		}
		usage := 0
		for line := range strings.SplitSeq(text, "\n") {
			if !strings.HasPrefix(line, "  agent-config") {
				continue
			}
			usage++
			if !strings.HasPrefix(line, "  agent-config run "+c.Name) {
				t.Errorf("%s: usage line %q", c.Name, line)
			}
		}
		if usage == 0 {
			t.Errorf("%s has no usage line:\n%s", c.Name, text)
		}
		if r := registry[c.Name]; r.oldName {
			for _, l := range r.usage {
				if !strings.Contains(helpText(), "  agent-config "+l.form) {
					t.Errorf("the root help lacks %q", l.form)
				}
			}
		}
	}
}

func TestRunHelpWithoutTheOldName(t *testing.T) {
	contentEnv(t)
	setOldName(t, "company", true)
	delegate := setOldName(t, "delegate", false)
	products := setOldName(t, "products", false)
	help := helpText()
	for _, r := range []registration{delegate, products} {
		for _, l := range r.usage {
			if strings.Contains(help, "  agent-config "+l.form) {
				t.Errorf("the root help still has %q", l.form)
			}
		}
	}
	if strings.Contains(help, delegate.flags) {
		t.Error("the root help still has the delegate flags")
	}
	if !strings.Contains(help, products.flags) {
		t.Error("the root help lost the flags that company still registers")
	}
	wantRun(t, ExitUsage, "", `error: unknown command "delegate"`+runUsageTail, "delegate")
	wantRun(t, ExitOK, runHelpText("delegate")+"\n", "", "run", "delegate", "--help")
}

// The refusal of a misplaced flag names a command the way a person types it.
func TestMisplacedFlagsNameTheTypedCommand(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "prd")
	check := func(prefix string) {
		t.Helper()
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"status", "--tier", "fast"}, "--tier only applies to " + prefix + "delegate"},
			{[]string{"status", "--binary", "x"}, "--binary only applies to " + prefix + "fix-claude-code"},
			{[]string{"status", "--url-template", "x"}, "--url-template only applies to " + prefix + "products and " + prefix + "company"},
			{[]string{"run", "delegate", "--yes"}, "--yes does not apply to " + prefix + "delegate"},
			{[]string{"run", "products", "--yes"}, "--yes does not apply to " + prefix + "products"},
			{[]string{"run", "company", "--name", "x"}, "--name does not apply to " + prefix + "company"},
			{[]string{"run", "fix-claude-code", "--pre"}, "--pre only applies to self-update"},
		} {
			wantRun(t, ExitUsage, "", "error: "+tc.want+runUsageTail, tc.args...)
		}
	}
	for prefix, old := range map[string]bool{"": true, "run ": false} {
		for _, name := range []string{"delegate", "fix-claude-code", "products", "company"} {
			setOldName(t, name, old)
		}
		check(prefix)
	}
}

// A subcommand has the registration and the path of its command, not those of a command that
// happens to have its name.
func TestRegistrationOfSubcommands(t *testing.T) {
	setOldName(t, "plan", true)
	root := NewRootCommand()
	for _, tc := range []struct {
		args    []string
		path    string
		ownArgs bool
	}{
		{nil, "", false},
		{[]string{"status"}, "status", false},
		{[]string{"run"}, "run", false},
		{[]string{"plan", "new"}, "plan", true},
		{[]string{"run", "plan", "new"}, "run plan", true},
		{[]string{"--json", "run", "--project", "x", "query"}, "run query", true},
	} {
		c, _, err := root.Find(tc.args)
		if err != nil {
			t.Fatal(err)
		}
		if path, r := registrationOf(c); path != tc.path || r.ownArgs != tc.ownArgs {
			t.Errorf("%q: path %q ownArgs %v, want %q %v", tc.args, path, r.ownArgs, tc.path, tc.ownArgs)
		}
	}
}

func TestDelegateAndFixClaudeCodeRunOnlyUnderRun(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "model-ladder", "fix-claude-code-permissions")
	for _, name := range []string{"delegate", "fix-claude-code"} {
		wantRun(t, ExitUsage, "", `error: unknown command "`+name+`"`+runUsageTail, name)
		if strings.Contains(helpText(), "\n  agent-config "+name) {
			t.Errorf("the root help still lists %s", name)
		}
	}
}

func TestRunRegisterTwicePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("registering a name twice did not panic")
		}
	}()
	register("delegate", registration{})
}
