package planrepo_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

func TestInsteadOf(t *testing.T) {
	const query = `agi run query --plan 12-2026/shop "`
	for name, want := range map[string]string{
		plan + "plan.json":               query + `UPDATE plan SET state = 'archived'", or set it to cancelled`,
		plan + "plan.md":                 query + `UPDATE plan SET body = NULL"`,
		plan + "tickets/T1.json":         query + `DELETE FROM tickets WHERE id = 'T1'"`,
		plan + "Tickets/T1.md":           query + `UPDATE tickets SET body = NULL WHERE id = 'T1'"`,
		plan + "epics/E%27%24.md":        query + `UPDATE epics SET body = NULL WHERE id = '<id>'"`,
		plan + "blocks/x.json":           "run a DELETE FROM blocks with " + query + `..."`,
		plan + "progress/events/E1.json": "Events are the history of the plan and stay",
		"sprints/roadmap.md":             "agi has no command that removes a page",
		"plan-repo.json":                 "Do not delete files in the clone by hand.",
		"plans/12-2026/a b/plan.md":      `agi run query --plan <plan> "UPDATE plan SET body = NULL"`,
	} {
		if got := planrepo.InsteadOf([]string{name}); !strings.HasPrefix(got, "Do not delete files in the clone by hand.") || !strings.Contains(got, want) {
			t.Errorf("%s: %s", name, got)
		}
	}
	contains(t, planrepo.InsteadOf([]string{plan + "facts/1.json", plan + "plan.json"}), "'archived'")
}

// TestSyncNamesFilesDeletedByHand: with what agi did, how to see the text, and the command to use instead. A file
// that the command itself removed is no news.
func TestSyncNamesFilesDeletedByHand(t *testing.T) {
	_, a, b := machines(t)
	gone := func(names ...string) {
		for _, name := range names {
			if err := os.RemoveAll(a.path(name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	gone(plan + "tickets")
	contains(t, a.command(false, nil), "plan repo git.example.com/team/plans: "+plan+"tickets/T1.json and 1 more had been deleted on this machine, and agi brought it back. "+
		`Do not delete files in the clone by hand. To remove a record for everyone, run agi run query --plan 12-2026/shop "DELETE FROM tickets WHERE id = 'T1'"`)
	b.quiet(nil)

	head := a.git("rev-parse", "--short=12", "HEAD")
	gone(body, "sprints/roadmap.md")
	said := a.command(true, nil)
	for name, instead := range map[string]string{
		body:                 `To clear a body, run agi run query --plan 12-2026/shop "UPDATE tickets SET body = NULL WHERE id = 'T1'"`,
		"sprints/roadmap.md": "agi has no command that removes a page, so agree with your team first",
	} {
		contains(t, said, fmt.Sprintf("%s was deleted on this machine, and agi deletes it for everyone. git -C %s show %s:%s still shows it. Do not delete files in the clone by hand. %s",
			name, a.c.Root, head, name, instead))
	}
	a.quiet(nil)

	a.quiet(func() { a.write(body, lines); a.write(plan+"plan.md", lines) })
	a.quiet(func() { gone(body) })
	b.quiet(nil)
	if _, err := os.Stat(b.path(body)); err == nil {
		t.Error("the body is still there")
	}
	for i := range 12 {
		a.write(fmt.Sprintf("%stickets/N%d.json", plan, i), "{}\n")
		a.write(fmt.Sprintf("%stickets/N%d.md", plan, i), lines)
	}
	a.quiet(nil)
	for i := range 12 {
		gone(fmt.Sprintf("%stickets/N%d.md", plan, i))
	}
	if said := a.command(false, nil); strings.Count(said, "\n") != 10 || !strings.Contains(said, "2 more files were deleted on this machine") {
		t.Errorf("the messages are %s", said)
	}
}
