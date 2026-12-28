package planningguard

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// Why today's lists and the command table differ. The table marks what a command does; the lists
// also say what each action needs.
const (
	notACommand = "not a command: the CLI answers it as an unknown one"
	reapplies   = "its preflight may re-apply the saved items, which the mark leaves out"
	otherAction = "it only reads, but the action does not use it"
	checksRepo  = "the guard lets it pass by its own rule, which checks the repository first (InRepo)"
)

// TestListsMatchCommandTable compares the hand-written lists of the three guards with the
// read-only marks of the command table. A difference that is not explained here fails, and so
// does an explanation that no longer applies.
func TestListsMatchCommandTable(t *testing.T) {
	core := map[string]string{"status": reapplies, "doctor": reapplies, "config": reapplies, "statusline": otherAction}
	with := func(more map[string]string) map[string]string {
		out := maps.Clone(core)
		maps.Copy(out, more)
		return out
	}
	for _, tt := range []struct {
		guard string
		list  []string
		// listOnly are in the list and not marked; tableOnly are marked and not in the list.
		listOnly, tableOnly map[string]string
	}{
		{"planning", planningReads, map[string]string{"version": notACommand, "help": notACommand}, with(map[string]string{
			"plan progress": checksRepo, "company show": otherAction, "sprint next": otherAction, "sprint tally": otherAction,
		})},
		{"prd", PRDReads, nil, with(map[string]string{
			"plan progress": otherAction, "company show": otherAction, "sprint next": otherAction, "sprint tally": otherAction,
			"catalog": otherAction,
		})},
		{"sprint", SprintReads, nil, with(map[string]string{"plan progress": otherAction, "catalog": otherAction})},
	} {
		compare(t, tt.guard, tt.list, marked(commands.Command.ReadOnly), tt.listOnly, tt.tableOnly)
	}

	// The plan subcommands the planning guard lets write the .plans store.
	var allowed []string
	for sub := range agiPlanAllowed {
		allowed = append(allowed, "plan "+sub)
	}
	compare(t, "planning store", allowed, marked(func(c commands.Command) bool { return c.Access == commands.WritesPlans }),
		map[string]string{"plan progress": "it only reads"},
		map[string]string{"query": "it is not a plan subcommand; storeCall names it"})
}

// TestReadFormsMatchReadFlags: a form that only --json may follow has that one ReadFlag.
func TestReadFormsMatchReadFlags(t *testing.T) {
	for form, onlyJSON := range readForms {
		_, c, _, ok := commands.Find(strings.Fields(form))
		if ok && onlyJSON && !slices.Equal(c.ReadFlags, []string{"json"}) {
			t.Errorf("%s: ReadFlags %q, want only json", form, c.ReadFlags)
		}
	}
}

// TestStoreCommandsAreInRepo: the commands of storeCall are the ones the table marks InRepo.
func TestStoreCommandsAreInRepo(t *testing.T) {
	commands.Walk(func(path string, c commands.Command) {
		words := strings.Fields(strings.TrimPrefix(path, commands.Run+" "))
		if got := storeCall(words); got != c.InRepo {
			t.Errorf("%s: storeCall %v, InRepo %v", path, got, c.InRepo)
		}
	})
}

// marked returns the commands of the table that pass keep, by their words without `run`.
func marked(keep func(commands.Command) bool) []string {
	var out []string
	commands.Walk(func(path string, c commands.Command) {
		if keep(c) {
			out = append(out, strings.TrimPrefix(path, commands.Run+" "))
		}
	})
	return out
}

func compare(t *testing.T, guard string, list, table []string, listOnly, tableOnly map[string]string) {
	t.Helper()
	missing := func(from, in []string) []string {
		var out []string
		for _, c := range from {
			if !slices.Contains(in, c) {
				out = append(out, c)
			}
		}
		slices.Sort(out)
		return out
	}
	if got, want := missing(list, table), slices.Sorted(maps.Keys(listOnly)); !slices.Equal(got, want) {
		t.Errorf("%s guard: allowed but not marked in the table: %q, explained: %q", guard, got, want)
	}
	if got, want := missing(table, list), slices.Sorted(maps.Keys(tableOnly)); !slices.Equal(got, want) {
		t.Errorf("%s guard: marked in the table but not allowed: %q, explained: %q", guard, got, want)
	}
}
