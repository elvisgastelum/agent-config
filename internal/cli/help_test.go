package cli

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// The root help and the root command have the core commands only.
func TestRootHelpListsTheCoreCommands(t *testing.T) {
	contentEnv(t)
	want := []string{"catalog", "config", "doctor", "finish-upgrade", "install", "run", "self-update", "status", "uninstall"}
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
		if c.Name() != "no-help" {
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
