package loop

import (
	"github.com/elvisgastelum/agent-config/internal/content"
)

// StoreGlob returns the path of every plan store, one folder per month and per plan (store.ts
// storeGlob).
func StoreGlob() string { return content.PlansDir + "/*/*/" + content.PlanDB }

// StoreQuery is the command that reads and writes a plan: agi resolves the plan in the main
// checkout, sets its own pragmas and upgrades older plans (RIG-155).
const StoreQuery = "agi run query --project <main checkout root> --plan <plan id>"

// ListPlans is the command that names every plan of the repository: no plan can have the name, so agi refuses it with
// the ids of all there are, in the plan repo and in .plans.
const ListPlans = `agi run query --project <main checkout root> --plan "?" "SELECT 1"`

// Find is the command that finds the plan of the ticket or epic `<ID>`, in the plan repo and in .plans.
const Find = "agi run find <ID> --project <main checkout root>"

// RepoPlaceholder stands for the code repo of the session in a query, as tickets.repo has it.
const RepoPlaceholder = "<repo>"

// ofRepo is the condition that a ticket t is of the repo of the session. It is the rule of the inbox and next: one
// without a repo belongs to every repo.
const ofRepo = "(t.repo = '" + RepoPlaceholder + "' OR t.repo IS NULL)"

// The queries that pick tickets of the session's repo. The wave counts open blockers of every repo.
const (
	WaveQuery       = "SELECT w.wave, t.id, t.title, t.epic_id FROM waves w JOIN tickets t ON t.id = w.ticket_id WHERE t.status = 'todo' AND " + ofRepo + " ORDER BY w.wave, t.created_at, t.id"
	InProgressQuery = "SELECT t.id, t.title, s.session_id, s.last_seen_at FROM tickets t LEFT JOIN ticket_sessions s ON s.ticket_id = t.id AND s.ended_at IS NULL WHERE t.status = 'in_progress' AND " + ofRepo + " ORDER BY t.created_at, t.id"
	MergedQuery     = "SELECT t.id, t.pr_url FROM tickets t WHERE t.status = 'in_progress' AND t.pr_url IS NOT NULL AND " + ofRepo
)

// WrittenStatus is the plan status the planning action sets once a plan is written; only such
// plans are worked (store.ts WRITTEN_STATUS).
const WrittenStatus = "written"

// MonthOrderExample shows month folders sorted newest first: by year, then by month (store.ts
// MONTH_ORDER_EXAMPLE).
const MonthOrderExample = "01-2027, 10-2026, 02-2026"

// The tables and columns that track who works a ticket and the ticket and epic PRs (store.ts
// SESSIONS_TABLE, PR_URL_COLUMN, EPIC_PR_URL_COLUMN, EPIC_MERGED_AT_COLUMN).
const (
	SessionsTable      = "ticket_sessions"
	PRURLColumn        = "tickets.pr_url"
	EpicPRURLColumn    = "epics.pr_url"
	EpicMergedAtColumn = "epics.merged_at"
)

// SetStatus returns the status write for the ticket `<ID>`, run through StoreQuery (RIG-155;
// store.ts setStatus).
func SetStatus(status string) string {
	return "UPDATE tickets SET status = '" + status + "' WHERE id = '<ID>';"
}

// SetEpicMerged returns the write that marks the epic `<epic id>` as reported merged, so later
// runs skip it, run through StoreQuery (RIG-155; store.ts setEpicMerged).
func SetEpicMerged() string {
	return "UPDATE epics SET merged_at = datetime('now') WHERE id = '<epic id>';"
}

// StartSession is the session row a session or orchestrator adds when it takes the ticket
// `<ID>` (store.ts START_SESSION).
const StartSession = "INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('<ID>', '<session id>', datetime('now'), datetime('now'));"

// StoreHeading is the heading shared by every action's store section (store.ts STORE_HEADING).
const StoreHeading = "Plan store fallback"

// sessionsSchema is the sessions table; a deleted ticket takes its sessions with it
// (planning.ts SESSIONS_SCHEMA).
const sessionsSchema = `CREATE TABLE IF NOT EXISTS ticket_sessions (
  ticket_id TEXT NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  session_id TEXT NOT NULL,
  started_at TEXT NOT NULL,
  last_seen_at TEXT NOT NULL,
  ended_at TEXT,
  PRIMARY KEY (ticket_id, session_id)
);`

// Migration brings a store written before tickets.pr_url, epics.pr_url, epics.merged_at and
// ticket_sessions up to date. SQLite cannot add a column only when it is missing, so the agent
// runs each check first and its add statement when the check returns no row; Sessions is
// idempotent.
type Migration struct {
	Check, AddPRURL, EpicsCheck, AddEpicPRURL, EpicsMergedCheck, AddEpicMergedAt, Sessions string
}

// StoreMigration is the store migration (planning.ts STORE_MIGRATION).
var StoreMigration = Migration{
	Check:            "SELECT 1 FROM pragma_table_info('tickets') WHERE name = 'pr_url';",
	AddPRURL:         "ALTER TABLE tickets ADD COLUMN pr_url TEXT;",
	EpicsCheck:       "SELECT 1 FROM pragma_table_info('epics') WHERE name = 'pr_url';",
	AddEpicPRURL:     "ALTER TABLE epics ADD COLUMN pr_url TEXT;",
	EpicsMergedCheck: "SELECT 1 FROM pragma_table_info('epics') WHERE name = 'merged_at';",
	AddEpicMergedAt:  "ALTER TABLE epics ADD COLUMN merged_at TEXT;",
	Sessions:         sessionsSchema,
}

type storeAccessData struct {
	Scribe, PlansDir, PlanDB, WrittenStatus, MonthOrderExample string
	ListPlans, Find, WaveQuery, Repo                           string
	StoreQuery                                                 string
	EpicPRURLColumn, EpicMergedAtColumn, SessionsTable         string
	PRURLColumn                                                string
}

// StoreAccess returns the store rules every action renders under its own heading: lookup
// order, discovery, writes and sessions (store.ts storeAccess).
func StoreAccess(scribe string) string {
	return content.MustRender("loop/store-access.md.tmpl", storeAccessData{
		Scribe: scribe, PlansDir: content.PlansDir, PlanDB: content.PlanDB,
		ListPlans: ListPlans, Find: Find, WaveQuery: WaveQuery, Repo: RepoPlaceholder,
		WrittenStatus: WrittenStatus, MonthOrderExample: MonthOrderExample,
		StoreQuery: StoreQuery, EpicPRURLColumn: EpicPRURLColumn,
		EpicMergedAtColumn: EpicMergedAtColumn, SessionsTable: SessionsTable, PRURLColumn: PRURLColumn,
	})
}
