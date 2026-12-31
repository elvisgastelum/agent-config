package planningguard

import (
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// The read-only commands each guard lets pass. The guards take them from the command table, so a
// new mark, owner or command shows up here: extend a list only when the action may run it.
var (
	prdReads    = []string{"run prd check", "run prd find", "run prd id", "run prd scan", "run products list", "run find", "guide"}
	sprintReads = append([]string{"run company show", "run sprint backlog", "run sprint next", "run sprint tally"}, prdReads...)
	// status, doctor and config also only read, but their start-up may re-apply the saved items.
	// company show and the sprint reads belong to /sprint.
	planningRuns = append([]string{"catalog", "run plan export", "run plan import", "run plan new", "run plan progress", "run query", "run inbox"}, prdReads...)
)

// TestGuardsFollowCommandTable: each guard lets exactly these commands of the whole table pass,
// with and without `run`, and none of them with an option that is not its own.
func TestGuardsFollowCommandTable(t *testing.T) {
	root := gitRepo(t)
	planning := func(args []string) bool {
		return New(testHost(root, nil)).planningAgentConfig(args, root) == ""
	}
	for _, tt := range []struct {
		guard  string
		passes func(args []string) bool
		want   []string
	}{
		{"planning", planning, planningRuns},
		{"prd", func(args []string) bool { return CLIReads(args, "prd") }, prdReads},
		{"sprint", func(args []string) bool { return CLIReads(args, "sprint") }, sprintReads},
	} {
		var got []string
		commands.Walk(func(path string, c commands.Command) {
			words := strings.Fields(path)
			passes := tt.passes(words)
			if passes {
				got = append(got, path)
			}
			if words[0] == commands.Run && len(words) > 1 && tt.passes(words[1:]) != passes {
				t.Errorf("%s guard: %q is judged otherwise without run", tt.guard, path)
			}
			for _, option := range []string{"--bogus", "--yes", "--project=/", "--out=/x"} {
				// A query takes any words: the guard does not read its options but --project.
				if !strings.HasSuffix(path, "query") && c.Access == commands.Reads && tt.passes(append(words, option)) {
					t.Errorf("%s guard: %s passes with %s", tt.guard, path, option)
				}
			}
			if core := append([]string{commands.Run}, words...); tt.passes(core) {
				t.Errorf("%s guard: %q passes", tt.guard, core)
			}
		})
		slices.Sort(got)
		if want := slices.Sorted(slices.Values(tt.want)); !slices.Equal(got, want) {
			t.Errorf("%s guard lets pass %q, want %q", tt.guard, got, want)
		}
	}
}

// TestCLIDetailNamesCommands: the sentence a refused call gets names every command that passes.
func TestCLIDetailNamesCommands(t *testing.T) {
	for _, path := range planningRuns {
		words := strings.Fields(path)
		if !strings.Contains(CLIDetail, words[len(words)-1]) {
			t.Errorf("CLIDetail does not name %s", path)
		}
	}
}

// TestCLIReads: the read-only commands of an item pass only as they are, with their own options
// and words.
func TestCLIReads(t *testing.T) {
	for _, line := range []string{
		"run products list", "run products list --json", "run products list --", "run prd check a.md",
		"run prd check -- -a.md", "run prd scan a.md b.md", "run company show --json", "run sprint next --json",
		"run find RAG-7K2MX", "run find RAG-7K2MX --json", "find rag-7k2mx",
		"run --help", "run sprint --help", "run products add x --help", "install -h",
		"guide", "guide run query", "guide plan new", "guide list", "guide hook", "guide --help", "guide -- install", "install guide --help",
		"guide planning", "guide --serve --help", "guide -h --epub",
	} {
		if !CLIReads(strings.Fields(line), "sprint") {
			t.Errorf("%q: refused", line)
		}
	}
	for _, line := range []string{
		"", "run", "run run products list", "run -- products list", "-- run products list", "run --json products list",
		"--project x run products list", "run products", "run products --json list", "run products -- list",
		"run products add x", "run products list x", "run products list -- x", "run products list --json=false",
		"run products list -json", "run prd check --json a.md", "run prd check -x", "run prd", "run prd bogus",
		"run sprint next --year 2026", "run catalog", "catalog", "status", "doctor --json", "config", "run Products list",
		"run find RAG-7K2MX --project x", "run plan progress", "run plan progress --help", "run query x", "run query x --help", "run hook x --help",
		"run statusline --help", "run delegate --help", "run delegate edit x -- --help", "run bogus",
		"guide --json", "guide query --json", "run query guide --help", "run guide", "run guide run query", "--json guide", "guide --project /x",
		"guide --serve", "guide --epub", "guide --epub=x.epub", "guide --serve --port=80", "guide --serve --lang=es-MX", "guide --lang=es-MX", "guide planning --serve",
	} {
		if CLIReads(strings.Fields(line), "sprint") {
			t.Errorf("%q: passes", line)
		}
	}
}

// TestStoreCommandsAreInRepo: storeCommand finds the commands the table marks InRepo, whatever
// options and `run` stand before them.
func TestStoreCommandsAreInRepo(t *testing.T) {
	commands.Walk(func(path string, c commands.Command) {
		for _, before := range []string{"", "--json ", "--project run ", "--project=x "} {
			words := strings.Fields(before + path)
			if _, _, got := storeCommand(words); got != c.InRepo {
				t.Errorf("%q: store command %v, InRepo %v", words, got, c.InRepo)
			}
		}
	})
}
