package cli

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// The root help and the root command have the core commands only.
func TestRootHelpListsTheCoreCommands(t *testing.T) {
	contentEnv(t)
	want := []string{"catalog", "config", "doctor", "finish-upgrade", "guide", "install", "run", "self-update", "status", "uninstall"}
	code, out, errs := run("--help")
	if code != ExitOK || errs != "" {
		t.Fatalf("code %d stderr %q", code, errs)
	}
	_, usage, found := strings.Cut(out, "\nUsage:\n")
	usage, _, _ = strings.Cut(usage, "\n\n")
	if !found {
		t.Fatalf("no usage section:\n%s", out)
	}
	listed := map[string]bool{}
	for line := range strings.SplitSeq(usage, "\n") {
		rest, ok := strings.CutPrefix(line, "  agent-config ")
		// The bare line, which opens the TUI, has spaces where the others have a command.
		if ok && !strings.HasPrefix(rest, " ") {
			listed[strings.Fields(rest)[0]] = true
		}
	}
	if got := slices.Sorted(maps.Keys(listed)); !slices.Equal(got, want) {
		t.Errorf("the root help lists %q, want %q", got, want)
	}
	var names []string
	for _, c := range NewRootCommand().Commands() {
		if !c.Hidden {
			names = append(names, c.Name())
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("the root has %q, want %q", names, want)
	}
	for _, c := range itemCommands() {
		if flags := registry[c.Name].flags; flags != "" && strings.Contains(out, flags) {
			t.Errorf("the root help has the flags of %s", c.Name)
		}
	}
}

// TestRootHelpGuideLines: the five usage lines of guide, with their continuation lines, are all it adds to
// the root help.
func TestRootHelpGuideLines(t *testing.T) {
	var guideLines, continued, rest []string
	inGuide := false
	for line := range strings.SplitSeq(helpText(), "\n") {
		switch {
		case strings.HasPrefix(line, "  agent-config "+commands.Guide):
			guideLines, inGuide = append(guideLines, line), true
		case inGuide && strings.HasPrefix(line, strings.Repeat(" ", descriptionColumn)):
			continued = append(continued, guideLines[len(guideLines)-1])
		default:
			rest, inGuide = append(rest, line), false
		}
	}
	if len(guideLines) != 5 {
		t.Errorf("guide lines = %q, want 5", guideLines)
	}
	if got := slices.Compact(continued); len(guideLines) == 5 && !slices.Equal(got, guideLines[3:]) {
		t.Errorf("lines with continuation lines = %q, want the last two", got)
	}
	old := helpOrder
	t.Cleanup(func() { helpOrder = old })
	helpOrder = slices.DeleteFunc(slices.Clone(old), func(name string) bool { return name == commands.Guide })
	if got := strings.Join(rest, "\n"); got != helpText() {
		t.Errorf("guide adds more than its usage lines:\n%s", got)
	}
}

// TestCoreCommandsHaveUsageAndFlags: what a core command registers, the root help shows,
// but for the --force of self-update.
func TestCoreCommandsHaveUsageAndFlags(t *testing.T) {
	help := helpText()
	for _, c := range commands.All() {
		r := registry[c.Name]
		if !c.Core() || r.build().Hidden {
			continue
		}
		if len(r.usage) == 0 {
			t.Errorf("%s has no usage line", c.Name)
		}
		for _, l := range r.usage {
			if !strings.HasPrefix(l.form, c.Name) {
				t.Errorf("%s: the usage form %q does not start with its name", c.Name, l.form)
			}
		}
		if r.flags == "" {
			t.Errorf("%s has no flags", c.Name)
		}
		if !slices.Contains(helpOrder, c.Name) {
			t.Errorf("%s is not in helpOrder", c.Name)
		}
		for line := range strings.SplitSeq(r.flags, "\n") {
			// The headings are the lines without an indent.
			// guide takes only --help, which the root help prints on its global line.
			if strings.HasPrefix(line, " ") && line != flagForceUpdate && line != flagsHelp && !strings.Contains(help, line+"\n") {
				t.Errorf("%s: the root help lacks the flag line %q", c.Name, line)
			}
		}
	}
}

// TestRootHelpKeepsItsIndent: two lines of self-update stay one column left of the others.
func TestRootHelpKeepsItsIndent(t *testing.T) {
	for _, start := range []string{"--branch <name> ", "and Go;"} {
		if !strings.Contains(helpText(), "\n"+strings.Repeat(" ", 34)+start) {
			t.Errorf("the root help has no line %q after 34 spaces", start)
		}
	}
}
