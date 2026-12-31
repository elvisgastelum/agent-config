package cli

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// oldNameCall is a command typed with its old name, and the command it is now.
type oldNameCall struct {
	args   []string
	path   string
	owners []string
}

// oldNameCalls is every item command and subcommand with its old name, for those that had one.
func oldNameCalls() []oldNameCall {
	var calls []oldNameCall
	commands.Walk(func(path string, c commands.Command) {
		if old, ok := strings.CutPrefix(path, commands.Run+" "); ok {
			_, found, _, _ := commands.Find(strings.Fields(old))
			if found.NoOldName {
				return
			}
			calls = append(calls, oldNameCall{args: strings.Fields(old), path: path, owners: found.Owners})
		}
	})
	return calls
}

// oldNamePage is the guide page of the command path `run <name> ...`, "" for one only a runtime
// runs.
func oldNamePage(path string) string {
	switch name := strings.Fields(path)[1]; name {
	case "hook", "statusline", "mcp":
		return ""
	default:
		return name
	}
}

// wantOldName checks that args get the message of an old name for the command path, and returns it.
func wantOldName(t *testing.T, path, owner string, args ...string) string {
	t.Helper()
	code, out, errs := run(args...)
	if code != ExitUsage || out != "" || !strings.Contains(errs, "is now `agi "+path+"`.") ||
		!strings.Contains(errs, "`agi install "+owner+"`") || !strings.HasSuffix(errs, "\n"+usageTailFor(oldNamePage(path))) {
		t.Errorf("%q: code %d stdout %q stderr %q", args, code, out, errs)
	}
	return errs
}

func TestOldNameOfEveryItemCommand(t *testing.T) {
	contentEnv(t)
	calls := oldNameCalls()
	if len(calls) == 0 {
		t.Fatal("no item command")
	}
	first := make([]string, len(calls))
	for i, c := range calls {
		first[i] = wantOldName(t, c.path, c.owners[0], c.args...)
		settings := c.args[0] == "hook" || c.args[0] == "statusline"
		if strings.Contains(first[i], "run `agi install` to rewrite them") != settings {
			t.Errorf("%q: stderr %q", c.args, first[i])
		}
	}
	same := func(state string) {
		t.Helper()
		for i, c := range calls {
			wantRun(t, ExitUsage, "", first[i], c.args...)
		}
		if t.Failed() {
			t.Fatalf("the text changes %s", state)
		}
	}
	for i, c := range calls {
		saveInstalls(t, "", c.owners...)
		wantRun(t, ExitUsage, "", first[i], c.args...)
	}
	breakConfig(t)
	same("with a broken config")
}

func TestOldNameText(t *testing.T) {
	contentEnv(t)
	settings := " If your agent's settings still call the old name, run `agi install` to rewrite them; `agi doctor` names the command for any it leaves."
	comes := func(name string) string {
		_, c, _, _ := commands.Find([]string{name})
		if len(c.Owners) == 1 {
			return " It comes with the item " + c.Owners[0] + "; if it is not installed, run `agi install " + c.Owners[0] + "`."
		}
		return " It comes with the item " + orList(c.Owners) + "; if none is installed, run for example `agi install " + c.Owners[0] + "`."
	}
	for _, tc := range []struct {
		args []string
		want string
		page string
	}{
		{[]string{"plan", "new"}, "`agi plan new` is now `agi run plan new`. It comes with the item planning, continue, brief, track or mcp-server; if none is installed, run for example `agi install planning`.", "plan"},
		{[]string{"sprint", "next"}, "`agi sprint next` is now `agi run sprint next`. It comes with the item sprint; if it is not installed, run `agi install sprint`.", "sprint"},
		{[]string{"hook"}, "`agi hook` is now `agi run hook`." + settings + comes("hook"), ""},
		{[]string{"statusline"}, "`agi statusline` is now `agi run statusline`." + settings + comes("statusline"), ""},
	} {
		wantRun(t, ExitUsage, "", "error: "+tc.want+"\n"+usageTailFor(tc.page), tc.args...)
	}
}

func TestOldNameBeatsFlags(t *testing.T) {
	contentEnv(t)
	dir := t.TempDir()
	for _, tc := range []struct {
		path, owner string
		args        []string
	}{
		{"run products list", "prd", []string{"--json", "products", "list"}},
		{"run query", "planning", []string{"--project", dir, "query", "SELECT 1"}},
		{"run plan new", "planning", []string{"--", "plan", "new"}},
		{"run products add", "prd", []string{"products", "add", "x", "--prd-path", dir}},
		{"run company set", "sprint", []string{"company", "set", "--path", dir}},
		{"run query", "planning", []string{"query", "--plan", "p", "SELECT 1"}},
		{"run plan", "planning", []string{"plan", "--help"}},
		{"run delegate", "model-ladder", []string{"delegate", "--version"}},
		{"run hook", "", []string{"hook", "read-guard", "--bogus"}},
		{"run plan", "planning", []string{"--design-frontend", "required", "plan"}},
	} {
		owner := tc.owner
		if owner == "" {
			_, c, _, _ := commands.Find(strings.Fields(tc.path))
			owner = c.Owners[0]
		}
		wantOldName(t, tc.path, owner, tc.args...)
	}
	for _, args := range [][]string{
		{"--project", "plan", "status"},
		{"install", "plan"},
		{"status", "plan"},
		{"run", "plan"},
		{"frobnicate"},
		{"claim", "IPT-1"},
		{"find", "RAG-7K2MX"},
		{"inbox"},
		{"mcp"},
		{"--bogus", "plan"},
	} {
		if _, _, errs := run(args...); strings.Contains(errs, "is now `agi run") {
			t.Errorf("%q: stderr %q", args, errs)
		}
	}
}

// unread is a stdin that fails the test when a command reads it.
type unread struct{ t *testing.T }

func (u unread) Read([]byte) (int, error) {
	u.t.Error("stdin was read")
	return 0, errors.New("stdin was read")
}

func TestOldNameRunsAndWritesNothing(t *testing.T) {
	for name, seed := range map[string]func(t *testing.T) string{
		"go install": func(t *testing.T) string {
			home, _ := seedGoInstall(t)
			return home
		},
		"ts install": func(t *testing.T) string {
			home := contentEnv(t)
			seedTSManifest(t, home)
			return home
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := seed(t)
			t.Chdir(t.TempDir())
			opened := planSeams(t, true)
			before := treeState(t, home)
			calls := oldNameCalls()
			calls = append(calls, oldNameCall{args: []string{"plan", "new", "feat", "demo", "build it"}})
			for _, c := range calls {
				var out, errb strings.Builder
				code := executeWith(c.args, unread{t}, &out, &errb)
				errs := errb.String()
				if code != ExitUsage || out.Len() != 0 || !strings.Contains(errs, "is now `agi run") ||
					strings.Contains(errs, "notice:") || strings.Contains(errs, "re-appl") {
					t.Errorf("%q: code %d stdout %q stderr %q", c.args, code, out.String(), errs)
				}
			}
			if after := treeState(t, home); !reflect.DeepEqual(before, after) {
				t.Error("an old name changed the home folder")
			}
			if _, err := os.Stat(".plans"); len(*opened) != 0 || !os.IsNotExist(err) {
				t.Errorf("an old name ran: opened %v, .plans: %v", *opened, err)
			}
		})
	}
}
