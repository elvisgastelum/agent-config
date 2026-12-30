package commands

import (
	"go/build"
	"slices"
	"strings"
	"testing"
)

// TestImportsNothingOfAgi: the guards, the items and the plan store can all import the table.
func TestImportsNothingOfAgi(t *testing.T) {
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range pkg.Imports {
		if first, _, _ := strings.Cut(path, "/"); strings.Contains(first, ".") {
			t.Errorf("imports %s; the command table imports only the standard library", path)
		}
	}
}

// problems returns what is wrong with a table, so the test can also show each rule failing.
func problems(list []Command) []string {
	var out []string
	var check func(prefix string, parent *Command, list []Command)
	check = func(prefix string, parent *Command, list []Command) {
		seen := map[string]bool{}
		for _, c := range list {
			path := prefix + c.Name
			bad := func(what string) { out = append(out, path+": "+what) }
			// Only the run command itself is named run.
			isRun := c.Name == Run && (parent != nil || len(c.Owners) > 0 || len(c.Subs) > 0)
			if c.Name == "" || isRun || strings.HasPrefix(c.Name, "-") || strings.ContainsAny(c.Name, " \t") {
				bad("bad name")
			}
			if seen[c.Name] {
				bad("listed twice")
			}
			seen[c.Name] = true
			if c.Access <= Unmarked || c.Access > Writes {
				bad("no read-only mark")
			}
			if len(c.Subs) > 0 && c.Access != Writes {
				bad("a command with subcommands is not Writes")
			}
			if len(c.ReadFlags) > 0 && !c.ReadOnly() {
				bad("ReadFlags on a command that writes")
			}
			if c.NoOldName && (parent != nil || len(c.Owners) == 0) {
				bad("NoOldName on what is no top-level item command")
			}
			if c.Access == WritesPlans && !c.InRepo {
				bad("writes the .plans store without InRepo")
			}
			for _, o := range c.Owners {
				if parent != nil && !slices.Contains(parent.Owners, o) {
					bad("owner " + o + " does not own its parent")
				}
			}
			check(path+" ", &c, inherit(c))
		}
	}
	check("", nil, list)
	return out
}

func TestTableIsMarked(t *testing.T) {
	for _, p := range problems(All()) {
		t.Error(p)
	}
}

func TestProblemsAreFound(t *testing.T) {
	for want, list := range map[string][]Command{
		"x: no read-only mark":                              {{Name: "x"}},
		"x y: no read-only mark":                            {{Name: "x", Access: Writes, Subs: []Command{{Name: "y"}}}},
		"x: listed twice":                                   {{Name: "x", Access: Reads}, {Name: "x", Access: Reads}},
		"x: a command with subcommands is not Writes":       {{Name: "x", Access: Reads, Subs: []Command{{Name: "y", Access: Reads}}}},
		"x: ReadFlags on a command that writes":             {{Name: "x", Access: Writes, ReadFlags: []string{"json"}}},
		"x: NoOldName on what is no top-level item command": {{Name: "x", Access: Writes, NoOldName: true}},
		"x: writes the .plans store without InRepo":         {{Name: "x", Access: WritesPlans}},
		"x y: owner b does not own its parent":              {{Name: "x", Owners: []string{"a"}, Access: Writes, Subs: []Command{{Name: "y", Owners: []string{"b"}, Access: Reads}}}},
		"run: bad name":                                     {{Name: Run, Owners: []string{"a"}, Access: Writes}},
		"x run: bad name":                                   {{Name: "x", Access: Writes, Subs: []Command{{Name: Run, Access: Reads}}}},
	} {
		if got := problems(list); !slices.Equal(got, []string{want}) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestWalkGivesFullPathsAndOwners(t *testing.T) {
	owners := map[string]string{}
	Walk(func(path string, c Command) { owners[path] = strings.Join(c.Owners, " ") })
	for path, want := range map[string]string{
		"catalog":           "",
		"run":               "",
		"run products":      "prd sprint",
		"run products list": "prd sprint",
		"run plan progress": "planning continue brief track mcp-server",
		"run query":         "planning continue brief design-source-of-truth track mcp-server",
	} {
		if got, ok := owners[path]; !ok || got != want {
			t.Errorf("%s: owners %q (listed: %v), want %q", path, got, ok, want)
		}
	}
	for _, path := range []string{"plan progress", "run catalog"} {
		if _, ok := owners[path]; ok {
			t.Errorf("%s is listed", path)
		}
	}
}

func TestFind(t *testing.T) {
	for _, tt := range []struct {
		args, path, rest string
		readOnly         bool
	}{
		{"catalog --json", "catalog", "--json", true},
		{"plan progress --plan x", "run plan progress", "--plan x", true},
		{"run plan progress --plan x", "run plan progress", "--plan x", true},
		{"run plan import", "run plan import", "", false},
		{"prd check a.md", "run prd check", "a.md", true},
		{"prd bogus", "run prd", "bogus", false},
		{"prd --json check", "run prd", "--json check", false},
		{"query SELECT", "run query", "SELECT", false},
		{"install catalog", "install", "catalog", false},
		{"run", "run", "", false},
		{"run bogus", "run", "bogus", false},
		{"run catalog", "run", "catalog", false},
		{"run run plan", "run", "run plan", false},
	} {
		path, c, rest, ok := Find(strings.Fields(tt.args))
		if !ok || path != tt.path || strings.Join(rest, " ") != tt.rest || c.ReadOnly() != tt.readOnly {
			t.Errorf("%q: %q, rest %q, read-only %v, found %v", tt.args, path, rest, c.ReadOnly(), ok)
		}
	}
	if _, c, _, _ := Find([]string{"plan", "progress"}); len(c.Owners) == 0 {
		t.Error("plan progress has no owners")
	}
	for _, args := range []string{"", "bogus", "--json catalog", "i"} {
		if path, _, _, ok := Find(strings.Fields(args)); ok {
			t.Errorf("%q: found %q", args, path)
		}
	}
}

// TestTrackingCommandsAreMarked: the marks and the owner the guards read for the team tracking.
func TestTrackingCommandsAreMarked(t *testing.T) {
	for path, want := range map[string]Access{
		"claim":                  Writes,
		"inbox":                  Reads,
		"mcp":                    Writes,
		"plan compact":           Writes,
		"plan move":              Writes,
		"plan repo":              Writes,
		"plan repo create":       Writes,
		"plan repo connect":      Writes,
		"plan repo allow-secret": Writes,
	} {
		got, c, rest, ok := Find(strings.Fields(path))
		owners := []string{track, planning, mcpServer}
		if path == "mcp" {
			owners = []string{track, mcpServer}
		}
		if !ok || got != "run "+path || len(rest) > 0 || c.Access != want || !c.InRepo || !slices.Equal(c.Owners, owners) {
			t.Errorf("%s: found %q (rest %q): %+v", path, got, rest, c)
		}
	}
}

// TestAllIsACopy: a caller cannot change a mark for the next one.
func TestAllIsACopy(t *testing.T) {
	list := All()
	for i := range list {
		list[i].Access = Reads
		for j := range list[i].Subs {
			list[i].Subs[j].Access = Reads
		}
	}
	if _, c, _, _ := Find([]string{"plan", "import"}); c.ReadOnly() {
		t.Error("a change to All() reached the table")
	}
}
