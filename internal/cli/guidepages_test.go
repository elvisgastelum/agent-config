package cli

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/guide"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// pageNames is every name that has a page.
func pageNames() []string {
	var names []string
	for _, c := range commands.All() {
		names = append(names, c.Name)
	}
	for _, it := range catalog.All() {
		if !slices.Contains(names, it.ID) {
			names = append(names, it.ID)
		}
	}
	return names
}

func page(t *testing.T, name string) string {
	t.Helper()
	p, ok := guidePage(name)
	if !ok {
		t.Fatalf("no page %s", name)
	}
	return p
}

// pageSection is the part of the page under the "## " heading that starts with kind.
func pageSection(t *testing.T, name, kind string) string {
	t.Helper()
	_, rest, ok := strings.Cut(page(t, name), "\n## "+kind+" ")
	if !ok {
		t.Fatalf("%s: no %s section", name, kind)
	}
	body, _, _ := strings.Cut(rest, "\n## ")
	return body
}

// lineWith is the first line of text that holds part, "" when none does.
func lineWith(text, part string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, part) {
			return line
		}
	}
	return ""
}

func wants(t *testing.T, name, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("%s: missing %q", name, p)
		}
	}
}

func TestGuidePageCommands(t *testing.T) {
	release := regexp.MustCompile(`agent-config \d+(\.\d+)+`)
	for _, c := range commands.All() {
		s := pageSection(t, c.Name, "Command")
		path, run := c.Name, ""
		if !c.Core() {
			path, run = "run "+c.Name, "run "
		}
		wants(t, c.Name, s, "`agi "+path+"`", c.Summary+".", "When to use it: "+c.When+".")
		for _, l := range registry[c.Name].usage {
			wants(t, c.Name, s, "\nagi "+run+l.form+"\n")
			for _, text := range strings.Split(release.ReplaceAllString(l.text, "agent-config"), "\n") {
				wants(t, c.Name, s, text)
			}
		}
		if len(registry[c.Name].usage) == 0 {
			wants(t, c.Name, s, "\nagi "+run+registry[c.Name].build().Use+"\n")
		}
		if flags := registry[c.Name].flags; flags != "" {
			wants(t, c.Name, s, "### Flags", flags)
		} else if strings.Contains(s, "### Flags") {
			t.Errorf("%s: a Flags section without flags", c.Name)
		}
		if c.Core() {
			wants(t, c.Name, s, "Part of agi itself: no item needed.")
		} else {
			for _, o := range c.Owners {
				wants(t, c.Name, lineWith(s, "Comes with the item"), "`"+o+"`")
			}
			if len(c.Owners) > 1 {
				wants(t, c.Name, s, "one of them is enough")
			}
		}
		if !c.Unavailable && !c.RuntimeRun && c.DryRun {
			wants(t, c.Name, s, "With `--dry-run`")
		}
	}
}

func TestUnwrap(t *testing.T) {
	const text = "update it;\nsame command\n--channel a|b switches\n--branch <name> builds\na branch"
	if got, want := unwrap(text), "update it; same command\n--channel a|b switches\n--branch <name> builds a branch"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestGuidePageSubcommands(t *testing.T) {
	commands.Walk(func(path string, c commands.Command) {
		words := strings.Fields(strings.TrimPrefix(path, "run "))
		if len(words) < 2 {
			return
		}
		top := words[0]
		section := pageSection(t, top, "Command")
		at := strings.Index(section, "\n### Subcommands\n\nEach goes after `agi run "+top+"`.\n")
		if at < 0 {
			t.Errorf("%s: the page does not say what its subcommands go after", top)
			return
		}
		section = section[at:]
		line := lineWith(section, "- `"+strings.Join(words[1:], " ")+"`:")
		if c.Gone {
			if line != "" {
				t.Errorf("%s is gone, but its page lists it: %q", path, line)
			}
			return
		}
		mark := "[writes"
		switch c.Access {
		case commands.Reads:
			mark = "[read-only"
		case commands.WritesPlans:
			mark = "[writes plans"
		}
		if c.DryRun {
			mark += ", --dry-run"
		}
		wants(t, path, line, c.Summary, mark+"]", ", "+c.When+".")
		if c.Unavailable != strings.Contains(line, "(not available yet)") {
			t.Errorf("%s: availability is wrong in %q", path, line)
		}
		_, parent, _, _ := commands.Find([]string{top})
		if len(c.Owners) < len(parent.Owners) {
			// The nearest line above that is not a subcommand names the items of the group.
			above := strings.Split(section[:strings.Index(section, line)], "\n")
			group := ""
			for i := len(above) - 1; i >= 0 && group == ""; i-- {
				if !strings.HasPrefix(above[i], "- ") {
					group = above[i]
				}
			}
			for _, o := range c.Owners {
				wants(t, path, group, "Needs the item", "`"+o+"`")
			}
		}
	})
}

func TestGuidePageAccess(t *testing.T) {
	for name, want := range map[string][]string{
		"catalog":   {"[read-only]: run it freely."},
		"query":     {"[writes plans]: changes only plans, in `.plans` or in the plan repo"},
		"install":   {"or a skill the user started says so."},
		"uninstall": {"not even when a skill says so."},
		"run":       {"Alone it only lists"},
		"plan":      {"Subcommands marked [read-only] run freely.", "Those marked [writes plans]"},
		"guide":     {"--serve", "--epub", "only when the user asks"},
	} {
		wants(t, name, page(t, name), want...)
	}
	wants(t, "self-update", page(t, "self-update"), "not even when a skill says so.")
}

// An agent reads these texts, and the address of the server is for people.
func TestGuidePageHasNoServerAddress(t *testing.T) {
	for name, text := range map[string]string{"overview": guide.Text(), "guide": page(t, commands.Guide)} {
		if strings.Contains(text, "127.0.0.1") {
			t.Errorf("%s: has the address of the server", name)
		}
	}
}

func TestGuidePageItems(t *testing.T) {
	for _, it := range catalog.All() {
		s := pageSection(t, it.ID, "Item")
		wants(t, it.ID, s, it.Title+": "+strings.TrimSuffix(it.Description, ".")+".",
			"When to use it: "+strings.TrimSuffix(it.WhenToUse, ".")+".",
			"`agi install "+it.ID+"`", "`agi uninstall "+it.ID+"`", "`--dry-run`", "`--yes`")
		if m := it.EffectiveMaturity(); m != catalog.MaturityStable {
			wants(t, it.ID, s, string(m)+" channel")
		}
		owns := false
		for _, c := range commands.All() {
			if slices.Contains(c.Owners, it.ID) {
				owns = true
				line := lineWith(s, "- `agi run "+c.Name+"`:")
				wants(t, it.ID, line, c.Summary)
				if c.Unavailable {
					wants(t, it.ID, line, "(not available yet)")
				}
				if c.RuntimeRun {
					wants(t, it.ID, line, "(a runtime runs it, an agent does not)")
				}
			}
		}
		if !owns {
			wants(t, it.ID, s, "### Commands\n\nNone.")
		}
		if it.UserOnly {
			wants(t, it.ID, s, "user scope only", "`--project` is refused")
		} else {
			wants(t, it.ID, s, "`--project <dir>`")
		}
		runtimes := it.Runtimes
		if runtimes == nil {
			runtimes = tiers.Runtimes
		}
		var names []string
		for _, r := range runtimes {
			names = append(names, string(r))
		}
		wants(t, it.ID, s, "Runtimes: "+strings.Join(names, ", ")+".")
		if (len(runtimes) > 1) != strings.Contains(s, "limits either to some runtimes") {
			t.Errorf("%s: --runtime is wrong for %d runtimes", it.ID, len(runtimes))
		}
		for _, set := range it.Settings {
			line := lineWith(s, "- `--"+set.Flag+" <value>`")
			wants(t, it.ID, line, set.Message, catalog.SettingExample(set))
			if set.Default != "" {
				wants(t, it.ID, line, "default "+set.Default)
			}
			if set.OnlyWith != nil {
				wants(t, it.ID, line, "only with `--"+set.OnlyWith.Key+" "+set.OnlyWith.Value+"`")
			}
		}
		switch {
		case it.ID == "model-ladder":
			wants(t, it.ID, s, ladderFlagSection)
		case len(it.Settings) == 0:
			wants(t, it.ID, s, "### Settings\n\nNone.")
		}
	}
}

func TestGuidePageShared(t *testing.T) {
	fences := regexp.MustCompile("(?s)```.*?```")
	var both []string
	for _, name := range pageNames() {
		p := fences.ReplaceAllString(page(t, name), "")
		if n := strings.Count("\n"+p, "\n# "); n != 1 {
			t.Errorf("%s: %d top headings", name, n)
		}
		command, item := strings.Index(p, "\n## Command "), strings.Index(p, "\n## Item ")
		if command >= 0 && item >= 0 {
			both = append(both, name)
			if command > item {
				t.Errorf("%s: the item comes before the command", name)
			}
			wants(t, name, p, "is both a command and a catalog item")
		}
	}
	slices.Sort(both)
	if want := []string{"guide", "prd", "sprint", "statusline"}; !slices.Equal(both, want) {
		t.Errorf("both = %v, want %v", both, want)
	}
}

func TestGuidePageWhoRuns(t *testing.T) {
	const runtimeRuns, notYet = "A runtime runs it", "Not available yet: this agi only answers that."
	var run []string
	for _, c := range commands.All() {
		s := pageSection(t, c.Name, "Command")
		if strings.Contains(s, runtimeRuns) {
			run = append(run, c.Name)
		}
		if c.Unavailable != strings.Contains(s, notYet) {
			t.Errorf("%s: availability is wrong", c.Name)
		}
	}
	slices.Sort(run)
	if want := []string{"hook", "mcp", "statusline"}; !slices.Equal(run, want) {
		t.Errorf("run by a runtime = %v, want %v", run, want)
	}
}

func TestGuidePageStatic(t *testing.T) {
	number := regexp.MustCompile(`\d+\.\d+`)
	contentEnv(t)
	empty := map[string]string{}
	for _, name := range pageNames() {
		p := page(t, name)
		empty[name] = p
		if len(p) > 4096 {
			t.Errorf("%s: %d bytes", name, len(p))
		}
		if v := number.FindString(p); v != "" || strings.Contains(p, version.Version) {
			t.Errorf("%s: has a version %q", name, v)
		}
	}
	home := contentEnv(t)
	t.Setenv("XDG_CONFIG_HOME", home)
	saveInstalls(t, "", "track", "prd", "statusline")
	for _, name := range pageNames() {
		if page(t, name) != empty[name] {
			t.Errorf("%s: the page depends on the saved configuration", name)
		}
	}
}

func TestGuidePageUnknown(t *testing.T) {
	for _, name := range []string{"", "nope", "run prd", "plan new", "Install"} {
		if p, ok := guidePage(name); ok || p != "" {
			t.Errorf("guidePage(%q) = %q, %v", name, p, ok)
		}
	}
}
