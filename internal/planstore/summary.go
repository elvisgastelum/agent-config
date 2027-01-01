package planstore

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
)

// ImportState says whether a plan has something to import into its JSON plan.
type ImportState int

const (
	// ImportInSync: the JSON plan holds everything (a JSON plan whose engine matches it, or that
	// has no engine yet).
	ImportInSync ImportState = iota
	// ImportNeeded: the plan is stored only as SQLite; it was never imported.
	ImportNeeded
	// ImportNewer: the engine was changed outside agi run query (for example by an agent with
	// sqlite3); importing again brings those changes into the JSON plan.
	ImportNewer
	// ImportConflict: the engine was changed outside agi run query and the JSON records changed
	// since it was synced; import refuses until one side is dropped.
	ImportConflict
)

// ExportState says whether a JSON plan's export file is current.
type ExportState int

const (
	// ExportNone: the plan has no export file.
	ExportNone ExportState = iota
	// ExportCurrent: the export was made from the JSON plan as it is now.
	ExportCurrent
	// ExportOutdated: the JSON plan changed since the export was made.
	ExportOutdated
)

// Summary is what the hub and the pickers show about one plan.
type Summary struct {
	Plan
	HasJSON   bool // plan.json in this checkout
	HasEngine bool // a plan.sqlite in the main checkout (the engine, or a SQLite-only plan)

	Title, Kind, Status, State, Created string
	Updated                             time.Time // the newest file of the plan

	EpicCount, TicketCount          int
	Done, InProgress, Todo, Blocked int // Blocked counts the to-do tickets with an open blocker

	Records, Events int // record files besides plan.json, and event files (JSON plans)

	Import     ImportState
	Export     ExportState
	ExportedAt time.Time

	Err error // the plan could not be read; the counts are then zero
}

// Badge is the storage badge: [JSON], [SQLite] or [JSON + SQLite].
func (s Summary) Badge() string {
	switch {
	case s.HasJSON && s.HasEngine:
		return "[JSON + SQLite]"
	case s.HasJSON:
		return "[JSON]"
	}
	return "[SQLite]"
}

// Percent is the share of done tickets, 0-100, rounded down.
func (s Summary) Percent() int {
	if s.TicketCount == 0 {
		return 0
	}
	return s.Done * 100 / s.TicketCount
}

// EpicProgress is one epic on the plan page.
type EpicProgress struct {
	ID, Title, PRURL, MergedAt string
	Done, Total                int
}

// TicketProgress is one ticket on the plan page.
type TicketProgress struct {
	ID, EpicID, Title, Status, PRURL string
	Wave                             int      // 1 for no blockers; 0 when in a dependency cycle
	Blockers                         []string // every blocker
	OpenBlockers                     []string // blockers not done yet (only for a ticket not done)
	Made                             string   // when; "" in a plan with old ids, whose order says it
}

// Compare orders tickets by when they were made.
func (t TicketProgress) Compare(u TicketProgress) int {
	return cmp.Or(strings.Compare(t.Made, u.Made), strings.Compare(t.ID, u.ID))
}

// Ready reports whether a ticket can be worked: not done and with no open blocker.
func (t TicketProgress) Ready() bool { return t.Status != "done" && len(t.OpenBlockers) == 0 }

// View is a plan's progress page: its summary, request and outcome, epics, tickets and waves.
type View struct {
	Summary
	Request, Outcome string
	Epics            []EpicProgress
	Tickets          []TicketProgress // by epic position, then as they were made
	Waves            [][]string       // ticket ids of each wave (1 first), by dependency depth
	Cycle            []string         // tickets in a dependency cycle, which no wave holds
	SetAside         []SetAside       // the dangling references the plan was read without
}

// Ticket returns the ticket with id, if the view has it.
func (v View) Ticket(id string) (TicketProgress, bool) {
	for _, t := range v.Tickets {
		if t.ID == id {
			return t, true
		}
	}
	return TicketProgress{}, false
}

// Summaries summarizes every plan ListPlans lists, in its order. A plan that cannot be read gets
// a Summary with Err set; it never fails the list.
func Summaries(ctx context.Context, info gitroot.Info) ([]Summary, error) {
	plans, err := ListPlans(info)
	if err != nil {
		return nil, err
	}
	return summarize(ctx, info, plans), nil
}

func summarize(ctx context.Context, info gitroot.Info, plans []Plan) []Summary {
	out := make([]Summary, 0, len(plans))
	for _, p := range plans {
		v, err := LoadView(ctx, info, p)
		if err != nil {
			v.Err = err
		}
		out = append(out, v.Summary)
	}
	return out
}

// LoadView reads a plan as agi run query would see it, without writing anything: a JSON plan's
// records with the progress its events fold to (this checkout's event files and the engine's), or
// a SQLite plan's store. The view's Summary is filled even when an error is returned, as far as
// the plan could be read.
func LoadView(ctx context.Context, info gitroot.Info, p Plan) (View, error) {
	v := View{Summary: Summary{Plan: p}}
	ctx, leave, err := p.enter(ctx)
	if err != nil {
		return v, err
	}
	defer leave()
	jsonDir, exported := p.jsonDir(info.Root), p.ExportPath()
	if p.Repo == nil {
		exported = filepath.Join(jsonDir, ExportFile)
	}
	if v.HasJSON, err = isRegular(filepath.Join(jsonDir, PlanJSON)); err != nil {
		return v, err
	}
	if v.HasEngine, err = isRegular(p.DB); err != nil {
		return v, err
	}
	v.Updated = newestFile(jsonDir, p.DB)

	mem, err := openMemory()
	if err != nil {
		return v, err
	}
	defer func() { _ = mem.Close() }()
	if v.HasJSON {
		files, err := recordFiles(jsonDir)
		if err != nil {
			return v, err
		}
		fileEvents, err := eventFiles(jsonDir)
		if err != nil {
			return v, err
		}
		engine, err := readEngineEvents(ctx, p.DB)
		if err != nil {
			return v, err
		}
		v.Records, v.Events = len(files)-len(bodyPaths(files))-1, len(fileEvents)
		if v.SetAside, err = loadJSON(ctx, mem, files, engine, fileEvents); err != nil {
			return v, err
		}
		if v.Import, err = importState(ctx, p, v.HasEngine, files); err != nil {
			return v, err
		}
		mark, ok, err := readExportMark(ctx, exported)
		if err != nil {
			return v, err
		}
		if ok {
			v.ExportedAt = mark.ExportedAt
			v.Export = ExportOutdated
			if mark.Source == planSource(files, unionBodies(engine, fileEvents)) {
				v.Export = ExportCurrent
			}
		}
	} else {
		v.Import = ImportNeeded
		if v.SetAside, err = loadSQLite(ctx, mem, p.DB); err != nil {
			return v, err
		}
	}
	if err := v.read(ctx, mem); err != nil {
		return v, err
	}
	return v, nil
}

// openMemory opens a private in-memory store with the plan schema.
func openMemory() (*sql.DB, error) {
	db, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys(1)")
	if err != nil {
		return nil, fmt.Errorf("planstore: memory store: %w", err)
	}
	db.SetMaxOpenConns(1) // every connection would be another empty database
	if err := Apply(context.Background(), db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func loadJSON(ctx context.Context, mem *sql.DB, files, engine, fileEvents map[string][]byte) ([]SetAside, error) {
	recs, err := parseRecords(files)
	if err != nil {
		return nil, err
	}
	evs, err := mergedEvents(engine, fileEvents)
	if err != nil {
		return nil, err
	}
	tx, err := mem.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := loadRecords(ctx, tx, recs, evs)
	if err != nil {
		return nil, err
	}
	return res.SetAside, tx.Commit()
}

// loadSQLite copies a SQLite plan's rows and progress into mem, reading the store only.
func loadSQLite(ctx context.Context, mem *sql.DB, path string) ([]SetAside, error) {
	src, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = src.Close() }()
	rtx, err := src.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = rtx.Rollback() }()
	files, _, err := renderRecords(ctx, rtx)
	if err != nil {
		return nil, err
	}
	recs, err := parseRecords(files)
	if err != nil {
		return nil, err
	}
	columns := map[string][]string{}
	for _, k := range Kinds() {
		if columns[k.Table], err = tableColumns(ctx, rtx, k.Table); err != nil {
			return nil, err
		}
	}
	snap, err := snapshotProgress(ctx, rtx, columns)
	if err != nil {
		return nil, err
	}
	tx, err := mem.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := importRecords(ctx, tx, recs, fold(nil))
	if err != nil {
		return nil, err
	}
	if err := restoreProgress(ctx, tx, snap); err != nil {
		return nil, err
	}
	return res.SetAside, tx.Commit()
}

// importState compares the engine with the JSON plan without writing: see ImportState.
func importState(ctx context.Context, p Plan, hasEngine bool, files map[string][]byte) (ImportState, error) {
	if !hasEngine {
		return ImportInSync, nil
	}
	db, err := Open(p.DB)
	if err != nil {
		return ImportInSync, err
	}
	defer func() { _ = db.Close() }()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ImportInSync, err
	}
	defer func() { _ = tx.Rollback() }()
	h, ok, err := readCacheHashes(ctx, tx)
	if err != nil {
		return ImportInSync, err
	}
	// The same decisions as ImportPlan.
	if !ok {
		empty, err := cacheIsEmpty(ctx, tx)
		if err != nil || empty {
			return ImportInSync, err
		}
		// An engine agi never synced with this JSON plan: import takes it only when it renders
		// the same records.
		render, _, err := renderRecords(ctx, tx)
		if err != nil {
			return ImportInSync, err
		}
		legacy, err := legacyRecords(render)
		if err != nil {
			return ImportInSync, err
		}
		if !sameFiles(render, files) && !sameFiles(legacy, files) {
			return ImportConflict, nil
		}
		// agi run query refuses an engine without hashes until import stores them.
		return ImportNewer, nil
	}
	kerr := checkKnowledge(ctx, tx, p, h)
	var state *CacheStateError
	switch {
	case kerr == nil:
		return ImportInSync, nil
	case !errors.As(kerr, &state):
		return ImportInSync, kerr
	case !recordsSame(files, h.Records) && state.Reason != CacheLegacyProgress:
		return ImportConflict, nil
	}
	return ImportNewer, nil
}

// newestFile is the newest modification time of the files under dir (export files left out) and
// of engine.
func newestFile(dir, engine string) time.Time {
	var newest time.Time
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.Contains(d.Name(), ".sqlite") {
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	if info, err := os.Stat(engine); err == nil && info.ModTime().After(newest) {
		newest = info.ModTime()
	}
	return newest
}

// read fills the view from the in-memory store.
func (v *View) read(ctx context.Context, q querier) error {
	var outcome sql.NullString
	if err := q.QueryRowContext(ctx, "SELECT title, kind, status, state, created_at, request, outcome FROM plan WHERE id = 1").
		Scan(&v.Title, &v.Kind, &v.Status, &v.State, &v.Created, &v.Request, &outcome); err != nil {
		return fmt.Errorf("planstore: read plan: %w", err)
	}
	v.Outcome = outcome.String

	readable, err := isReadable(ctx, q)
	if err != nil {
		return err
	}
	made := "''"
	if readable {
		made = "coalesce(t." + createdColumn + ", '')"
	}
	rows, err := q.QueryContext(ctx, "SELECT id, title, coalesce(pr_url, ''), coalesce(merged_at, '') FROM epics ORDER BY position, "+madeOrder(readable, "epics"))
	if err != nil {
		return fmt.Errorf("planstore: read epics: %w", err)
	}
	epicAt := map[string]int{}
	for rows.Next() {
		var e EpicProgress
		if err := rows.Scan(&e.ID, &e.Title, &e.PRURL, &e.MergedAt); err != nil {
			rows.Close()
			return fmt.Errorf("planstore: read epics: %w", err)
		}
		epicAt[e.ID] = len(v.Epics)
		v.Epics = append(v.Epics, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("planstore: read epics: %w", err)
	}

	rows, err = q.QueryContext(ctx, `SELECT t.id, coalesce(t.epic_id, ''), t.title, t.status, coalesce(t.pr_url, ''), `+made+`
		FROM tickets t LEFT JOIN epics e ON e.id = t.epic_id
		ORDER BY e.id IS NULL, e.position, `+madeOrder(readable, "e")+", "+madeOrder(readable, "t"))
	if err != nil {
		return fmt.Errorf("planstore: read tickets: %w", err)
	}
	ticketAt := map[string]int{}
	for rows.Next() {
		var t TicketProgress
		if err := rows.Scan(&t.ID, &t.EpicID, &t.Title, &t.Status, &t.PRURL, &t.Made); err != nil {
			rows.Close()
			return fmt.Errorf("planstore: read tickets: %w", err)
		}
		ticketAt[t.ID] = len(v.Tickets)
		v.Tickets = append(v.Tickets, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("planstore: read tickets: %w", err)
	}

	rows, err = q.QueryContext(ctx, "SELECT blocker, blocked FROM blocks JOIN tickets t ON t.id = blocker ORDER BY blocked, "+madeOrder(readable, "t"))
	if err != nil {
		return fmt.Errorf("planstore: read blocks: %w", err)
	}
	for rows.Next() {
		var blocker, blocked string
		if err := rows.Scan(&blocker, &blocked); err != nil {
			rows.Close()
			return fmt.Errorf("planstore: read blocks: %w", err)
		}
		i, ok := ticketAt[blocked]
		j, okj := ticketAt[blocker]
		if !ok || !okj {
			continue
		}
		v.Tickets[i].Blockers = append(v.Tickets[i].Blockers, blocker)
		if v.Tickets[i].Status != "done" && v.Tickets[j].Status != "done" {
			v.Tickets[i].OpenBlockers = append(v.Tickets[i].OpenBlockers, blocker)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("planstore: read blocks: %w", err)
	}

	v.EpicCount, v.TicketCount = len(v.Epics), len(v.Tickets)
	for _, t := range v.Tickets {
		switch t.Status {
		case "done":
			v.Done++
		case "in_progress":
			v.InProgress++
		default:
			v.Todo++
			if len(t.OpenBlockers) > 0 {
				v.Blocked++
			}
		}
		if i, ok := epicAt[t.EpicID]; ok {
			v.Epics[i].Total++
			if t.Status == "done" {
				v.Epics[i].Done++
			}
		}
	}
	v.layWaves()
	return nil
}

// layWaves puts every ticket in a wave by dependency depth over all blocks, done or not: a
// ticket without blockers is in wave 1, any other one wave after its deepest blocker. Tickets in
// a dependency cycle (and those behind one) get wave 0 and are listed in Cycle.
func (v *View) layWaves() {
	at := map[string]int{}
	for i, t := range v.Tickets {
		at[t.ID] = i
	}
	const visiting = -1
	wave := map[string]int{}
	var depth func(id string) int
	depth = func(id string) int {
		if w, ok := wave[id]; ok {
			if w == visiting {
				return 0
			}
			return w
		}
		wave[id] = visiting
		w := 1
		for _, b := range v.Tickets[at[id]].Blockers {
			d := depth(b)
			if d == 0 {
				w = 0
				break
			}
			w = max(w, d+1)
		}
		wave[id] = w
		return w
	}
	for i := range v.Tickets {
		v.Tickets[i].Wave = depth(v.Tickets[i].ID)
	}
	v.Waves, v.Cycle = nil, nil
	for _, t := range v.Tickets {
		if t.Wave == 0 {
			v.Cycle = append(v.Cycle, t.ID)
			continue
		}
		for len(v.Waves) < t.Wave {
			v.Waves = append(v.Waves, nil)
		}
		v.Waves[t.Wave-1] = append(v.Waves[t.Wave-1], t.ID)
	}
	for _, ids := range append(slices.Clone(v.Waves), v.Cycle) {
		slices.SortFunc(ids, func(a, b string) int { return v.Tickets[at[a]].Compare(v.Tickets[at[b]]) })
	}
}

// recordsSame reports whether stored is the Records hash of files in either layout.
func recordsSame(files map[string][]byte, stored string) bool {
	same, _ := recordsHashMatches(files, stored)
	return same
}
