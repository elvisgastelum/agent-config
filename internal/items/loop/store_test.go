package loop

import (
	"testing"

	"strings"
)

func TestStoreAccess(t *testing.T) {
	text := StoreAccess("the scribe")
	has := func(want string) {
		t.Helper()
		contains(t, text, want)
	}

	// discovers written plans at the main checkout's absolute root, through agi run query
	if got := StoreGlob(); got != ".plans/*/*/plan.sqlite" {
		t.Errorf("StoreGlob = %q", got)
	}
	has("`" + ListPlans + "` finds no such plan and names the id of every plan there is")
	has("`" + WaveQuery + "` lists the tickets of this repository that nobody started. Only those of wave 1 can start now")
	has("`<repo>` stands for this repository as the `host/path` of its remote `origin`")
	has("Resolve the main checkout's root to an absolute path")
	has("`" + StoreQuery + " \"SELECT status, state FROM plan\"` gives `status = 'written'` and `state = 'active'`")

	// orders month folders by year then month, newest first, never as plain text
	if MonthOrderExample != "01-2027, 10-2026, 02-2026" {
		t.Errorf("MonthOrderExample = %q", MonthOrderExample)
	}
	has("order the `MM-yyyy` folders by year, then by month, newest first, never as plain text (01-2027, 10-2026, 02-2026)")

	// takes one match silently and asks among several
	has("One match is taken silently. Several matches ask the user which plan")

	// reads and writes only through agi run query, with no sqlite3, PRAGMA or migration text
	has("Read and write a plan only with `" + StoreQuery + " \"<SQL>\"`")
	has("so never create, alter or drop a table")
	for _, bad := range []string{"sqlite3", "PRAGMA", "python3 -m sqlite3", "ALTER TABLE", "Migration", ".timeout"} {
		if strings.Contains(text, bad) {
			t.Errorf("text has %q", bad)
		}
	}

	// falls back from Kaneo only on an explicit no-such-identifier after whoami
	has("Kaneo answers explicitly that no such identifier exists after `whoami` succeeded")
	has("Any other Kaneo error")
	has("stops the run: report it, never fall back")
	has("When the ID resolves in Kaneo, Kaneo wins")
	has("`plan.tracker` is `kaneo`")
	has("through their `tracker_id`")
	has("the scribe")

	// names the session id rule and the writer that owns its session row
	has("the runtime's session id when the runtime exposes one, otherwise a UUID generated at the start of the run and kept for the whole run")
	has("The session or orchestrator working a ticket writes the plan itself with `" + StoreQuery + "`, using the root and plan id it was given, and owns its `ticket_sessions` row")
	has("Ended sessions never count as active")
}
