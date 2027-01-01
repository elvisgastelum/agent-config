package planstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A new plan has readable ids: the epics, tickets, decisions, facts and findings of the plan "rag" are RAG-7K2MX
// and the like, three letters of the plan (plan.prefix) and a random code. A code is new among all plans that this
// machine knows, and two machines that cannot see each other almost never make the same one. A plan without a prefix
// keeps its ids and goes on making them the old way (see ids.go).

// codeLen is how many characters follow the letters of a readable id. With 5, two machines that make 150 tickets each
// without seeing each other get an equal one in 1 of about 1,500 plans; with 4, in 1 of 46.
const codeLen = 5

// codeDigits is Crockford's base32 alphabet, which leaves out the letters that look like a digit, and the U.
const codeDigits = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// readable returns a new id with the letters. The code always has a letter, so it never looks like a ticket of a
// tracker, such as FEX-2.
func (g *idGen) readable(prefix string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	for {
		var code [codeLen]byte
		letter := false
		for i, r := 0, g.random(); i < codeLen; i, r = i+1, r>>5 {
			code[i] = codeDigits[r&31]
			letter = letter || code[i] > '9'
		}
		id := prefix + "-" + string(code[:])
		if _, used := g.used[id]; letter && !used {
			g.use(id, true)
			return id
		}
	}
}

// take keeps the ids from being made again.
func (g *idGen) take(ids []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, id := range ids {
		if !g.used[id] {
			g.use(id, false)
		}
	}
}

func (g *idGen) use(id string, made bool) {
	if g.used == nil {
		g.used = map[string]bool{}
	}
	g.used[id] = made
}

// made reports whether readable returned the id, as opposed to somebody who typed it.
func (g *idGen) made(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.used[id]
}

// reservedPrefix starts the ids of PRDs, such as PRD-APP-001.
const reservedPrefix = "PRD"

// cleanPrefix returns the letters that somebody typed in upper case.
func cleanPrefix(typed string) (string, error) {
	p := strings.ToUpper(typed)
	if len(typed) != 3 || strings.Trim(p, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return "", fmt.Errorf("%w: the prefix %q must be three letters from A to Z, such as RAG", ErrInvalidNew, typed)
	}
	if p == reservedPrefix {
		return "", fmt.Errorf("%w: the ids of PRDs start with %s, so choose another prefix", ErrInvalidNew, p)
	}
	return p, nil
}

// choosePrefix makes the letters of a new plan from its name: of three words the first letter of each, of two words
// two letters and one, of one word the first three. When another plan has them, the last letter changes first, to a
// later one of the name if possible.
func choosePrefix(name string, taken func(string) bool) (string, error) {
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	name = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, strings.ToUpper(name))
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' })
	all := strings.Join(words, "")
	at := []int{0, 1, 2} // where the letters are in all
	switch {
	case len(words) > 2:
		at = []int{0, len(words[0]), len(words[0]) + len(words[1])}
	case len(words) == 2 && len(words[0]) > 1:
		at[2] = len(words[0])
	}
	first, rest := "", ""
	for _, i := range at {
		if i < len(all) {
			first, rest = first+all[i:i+1], all[i+1:]
		}
	}
	for len(first) < 3 {
		first += "X"
	}
	free := func(p string) bool { return p != reservedPrefix && !taken(p) }
	for _, last := range first[2:] + rest + letters {
		if p := first[:2] + string(last); free(p) {
			return p, nil
		}
	}
	for _, a := range first[:1] + letters {
		for _, b := range letters {
			for _, c := range letters {
				if p := string([]rune{a, b, c}); free(p) {
					return p, nil
				}
			}
		}
	}
	return "", errors.New("planstore: every prefix belongs to another plan")
}

// PrefixTakenError means that another plan has the letters that somebody chose for a new one.
type PrefixTakenError struct{ Prefix, Plan string }

func (e *PrefixTakenError) Error() string {
	return fmt.Sprintf("the ids of plan %s start with %s already; choose another prefix", e.Plan, e.Prefix)
}

// newPrefix returns the letters of a new plan beside the plans that this machine knows.
func newPrefix(ctx context.Context, o NewOptions, plans []Plan) (string, error) {
	taken := map[string]string{}
	for _, p := range plans {
		taken[p.prefix(ctx)] = p.ID
	}
	if o.Prefix == "" {
		return choosePrefix(o.Name, func(prefix string) bool { return taken[prefix] != "" })
	}
	prefix, err := cleanPrefix(o.Prefix)
	if err == nil && taken[prefix] != "" {
		err = &PrefixTakenError{prefix, taken[prefix]}
	}
	return prefix, err
}

// prefix is the letters of the plan, from its engine when this checkout does not have its files. It is "" for a plan
// without them, and for one that cannot be read, which must not keep others from being made.
func (p Plan) prefix(ctx context.Context) string {
	if there, err := isRegular(filepath.Join(p.Dir, PlanJSON)); there || err != nil {
		return filePrefix(p.Dir)
	}
	db, err := Open(p.DB)
	if err != nil {
		return ""
	}
	defer func() { _ = db.Close() }()
	prefix, _ := storePrefix(ctx, db)
	return prefix
}

func filePrefix(dir string) string {
	var plan struct{ Prefix string }
	data, err := os.ReadFile(filepath.Join(dir, PlanJSON))
	if err != nil || json.Unmarshal(data, &plan) != nil {
		return ""
	}
	return plan.Prefix
}

// The columns that only a plan with readable ids has. createdColumn has the time a record was made, which the id does
// not tell: within a plan every record is later than those before it, so it is their order.
const (
	prefixColumn  = "prefix"
	createdColumn = "created_at"
	createdLayout = "2006-01-02 15:04:05.000"
)

var readableColumns = map[string]string{
	prefixColumn:  "TEXT CHECK (prefix GLOB '[A-Z][A-Z][A-Z]')",
	createdColumn: "TEXT",
}

// newerTable is in the engine of a plan with readable ids, with one row. agi v0.37.1 and older would write records
// with ids of the old kind into the plan, but they refuse a store with rows in a table that they do not know, and
// print its name.
const newerTable = "needs agi " + readableSince + " or newer"

const readableSince = "0.38.0"

func isReadable(ctx context.Context, q querier) (bool, error) {
	cols, err := tableColumns(ctx, q, newerTable)
	if err != nil {
		return false, fmt.Errorf("planstore: read the tables: %w", err)
	}
	return len(cols) > 0, nil
}

// storePrefix is the letters of the plan in the store, "" without readable ids.
func storePrefix(ctx context.Context, q querier) (string, error) {
	if readable, err := isReadable(ctx, q); err != nil || !readable {
		return "", err
	}
	var prefix sql.NullString
	if err := q.QueryRowContext(ctx, "SELECT "+prefixColumn+" FROM plan").Scan(&prefix); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("planstore: read the prefix: %w", err)
	}
	return prefix.String, nil
}

// integerKeys are the tables with an INTEGER key in the plan schema, which is a TEXT key with readable ids.
var integerKeys = []string{"facts", "decisions", "findings"}

// setReadable gives a store the tables of a plan with readable ids, or takes them back: checkouts share an engine, and
// a plan can be made again under its old name. A store that changes loses its records.
func setReadable(ctx context.Context, q querier, on bool) error {
	if is, err := isReadable(ctx, q); err != nil || is == on {
		return err
	}
	var steps []string
	for _, k := range Kinds() {
		cols, err := tableColumns(ctx, q, k.Table)
		if err != nil {
			return fmt.Errorf("planstore: read %s: %w", k.Table, err)
		}
		if len(cols) > 0 {
			steps = append(steps, "DELETE FROM "+quote(k.Table))
		}
	}
	for _, table := range integerKeys {
		steps = append(steps, "DROP TABLE "+table)
	}
	if on {
		steps = append(steps, strings.ReplaceAll(Schema(), "id INTEGER PRIMARY KEY,", "id TEXT PRIMARY KEY,"),
			// An id does not say which of two decisions is older, so checkReadable looks for loops.
			`ALTER TABLE decisions ADD COLUMN supersedes TEXT REFERENCES decisions(id) CONSTRAINT "a decision cannot supersede itself" CHECK (supersedes <> id)`,
			"CREATE TABLE "+quote(newerTable)+" (id INTEGER PRIMARY KEY)", "INSERT INTO "+quote(newerTable)+" VALUES (1)")
	} else {
		steps = append(steps, Schema(), "DROP TABLE "+quote(newerTable))
	}
	for _, k := range Kinds() {
		switch {
		case k.Readable == "":
		case on:
			steps = append(steps, "ALTER TABLE "+k.Table+" ADD COLUMN "+k.Readable+" "+readableColumns[k.Readable])
		case !slices.Contains(integerKeys, k.Table): // those are new
			steps = append(steps, "ALTER TABLE "+k.Table+" DROP COLUMN "+k.Readable)
		}
	}
	for _, step := range steps {
		if _, err := q.ExecContext(ctx, step); err != nil {
			return fmt.Errorf("planstore: change the tables for the ids of the plan: %w", err)
		}
	}
	if on {
		_, err := ensureExtra(ctx, q, everyKind)
		return err
	}
	return nil
}

// madeOrder is what a query sorts the records of a table by to show them in the order they were made. Without readable
// ids the id itself says it.
func madeOrder(readable bool, table string) string {
	if readable {
		return table + "." + createdColumn + ", " + table + "." + idColumn
	}
	return table + "." + idColumn
}

// TicketOrder is the ORDER BY of a query on the tickets of the plan that shows them in the order they were made.
func (p Plan) TicketOrder(ctx context.Context) string {
	return madeOrder(p.prefix(ctx) != "", "tickets")
}

// sortByCreation puts the records of each table, which are together, in the order they were made.
func sortByCreation(recs []record) {
	for len(recs) > 0 {
		n := 1
		for n < len(recs) && recs[n].kind.Table == recs[0].kind.Table {
			n++
		}
		slices.SortStableFunc(recs[:n], func(a, b record) int {
			made := func(r record) string { s, _ := r.vals[createdColumn].(string); return s }
			return strings.Compare(made(a), made(b))
		})
		recs = recs[n:]
	}
}

// readableRow is a record with a readable id in the store.
type readableRow struct {
	table, id string
	rowid     int64 // the statements in the skills sort by it
	created   sql.NullString
}

// readableRows returns them by table, in the order they were inserted.
func readableRows(ctx context.Context, q querier) ([]readableRow, error) {
	var out []readableRow
	for _, k := range Kinds() {
		if k.Readable != createdColumn {
			continue
		}
		rows, err := q.QueryContext(ctx, "SELECT id, rowid, "+createdColumn+" FROM "+k.Table+" ORDER BY rowid")
		if err != nil {
			return nil, fmt.Errorf("planstore: read %s: %w", k.Table, err)
		}
		for rows.Next() {
			r := readableRow{table: k.Table}
			if err := rows.Scan(&r.id, &r.rowid, &r.created); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("planstore: read %s: %w", k.Table, err)
			}
			out = append(out, r)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, fmt.Errorf("planstore: read %s: %w", k.Table, err)
		}
	}
	return out, nil
}

// readableInsert is a statement that inserts into a plan with readable ids.
type readableInsert struct {
	before []readableRow
	files  *textBackend // nil for a plan that is only a SQLite file
}

// startReadable looks at the store before the statement, and keeps its new ids from being one of the machine's plans.
func startReadable(ctx context.Context, tx *sql.Tx, prefix string, files *textBackend) (*readableInsert, error) {
	before, err := readableRows(ctx, tx)
	if err != nil {
		return nil, err
	}
	var known []string
	for _, r := range before {
		known = append(known, r.id)
	}
	if files != nil {
		more, err := files.knownIDs(ctx, tx, prefix)
		if err != nil {
			return nil, err
		}
		known = append(known, more...)
	}
	ids.take(known)
	return &readableInsert{before, files}, nil
}

// finish gives the records that the statement made their time, and refuses an id that agi did not make. A record that
// was there keeps its time and its place, also when INSERT OR REPLACE wrote it again.
func (w *readableInsert) finish(ctx context.Context, tx *sql.Tx) error {
	now := eventClock().UTC()
	before := map[[2]string]readableRow{}
	var newest time.Time
	for _, r := range w.before {
		before[[2]string{r.table, r.id}] = r
		// A clock that is a day ahead is wrong, and would give every later record its time.
		if at, err := time.Parse(createdLayout, r.created.String); err == nil && at.After(newest) && at.Before(now.Add(24*time.Hour)) {
			newest = at
		}
	}
	after, err := readableRows(ctx, tx)
	if err != nil {
		return err
	}
	for _, r := range after {
		want, known := before[[2]string{r.table, r.id}]
		if !known {
			want = r
			if w.files != nil {
				want.created, known = w.files.filed(r.table, r.id) // a deleted record that comes back
			}
		}
		if !known {
			if !ids.made(r.id) {
				return &RefusedError{Reason: "an id for " + r.table + " is refused: agi makes the ids of this plan. Leave the id out of the INSERT, end it with RETURNING id, and use the id that it prints; nothing was written"}
			}
			if newest = newest.Add(time.Millisecond); newest.Before(now) {
				newest = now
			}
			want.created = sql.NullString{String: newest.Format(createdLayout), Valid: true}
		}
		if r == want {
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE "+r.table+" SET rowid = ?, "+createdColumn+" = ? WHERE id = ?", want.rowid, want.created, r.id); err != nil {
			return fmt.Errorf("planstore: set the time of %s %s: %w", r.table, r.id, err)
		}
	}
	return nil
}

// checkReadable refuses a statement that took the letters from the plan, which every later id needs, or that closed a
// loop of decisions. loops is what decisionLoops said before the statement: what was wrong already does not stop it.
func checkReadable(ctx context.Context, tx *sql.Tx, prefix string, loops []string) error {
	now, err := storePrefix(ctx, tx)
	if err != nil {
		return err
	}
	if now != prefix {
		return &RefusedError{Reason: fmt.Sprintf("a statement that takes the prefix %s from the plan is refused: change its row with UPDATE; nothing was written", prefix)}
	}
	after, err := decisionLoops(ctx, tx)
	if err != nil {
		return err
	}
	if after = slices.DeleteFunc(after, func(id string) bool { return slices.Contains(loops, id) }); len(after) > 0 {
		return &RefusedError{Reason: "decisions that supersede each other in a loop are refused: " + strings.Join(after, ", ") + "; nothing was written"}
	}
	return nil
}

// decisionLoops returns the decisions that supersede themselves over others, which two machines can make together.
func decisionLoops(ctx context.Context, tx *sql.Tx) (ids []string, err error) {
	var list string
	if err := tx.QueryRowContext(ctx, `WITH RECURSIVE up(id, older) AS (
  SELECT id, supersedes FROM decisions WHERE supersedes IS NOT NULL
  UNION SELECT up.id, d.supersedes FROM up JOIN decisions d ON d.id = up.older WHERE d.supersedes IS NOT NULL
) SELECT coalesce(group_concat(id, ' '), '') FROM (SELECT id FROM up WHERE id = older ORDER BY id)`).Scan(&list); err != nil {
		return nil, fmt.Errorf("planstore: compare the decisions: %w", err)
	}
	return strings.Fields(list), nil
}

// filed returns the time in the file of a record, and whether there is one.
func (b *textBackend) filed(table, id string) (created sql.NullString, ok bool) {
	k, _ := kindOf(table)
	rel, err := FileName(k, []any{id})
	if err != nil {
		return created, false
	}
	data, ok := b.disk[rel]
	if !ok {
		return created, false
	}
	vals, err := decodeRecord(data, rel)
	created.String, created.Valid = vals[createdColumn].(string)
	return created, err == nil
}

// knownIDs returns the ids with the letters that files name: the records of every plan on this machine that has the
// same letters, and the events of this one, which also know what was deleted.
func (b *textBackend) knownIDs(ctx context.Context, tx *sql.Tx, prefix string) (known []string, err error) {
	bodies, err := engineEventBodies(ctx, tx)
	if err != nil {
		return nil, err
	}
	events, err := decodeEvents(bodies, engineWhere)
	if err != nil {
		return nil, err
	}
	for _, e := range events {
		if id, ok := e.Key[idColumn].(string); ok {
			known = append(known, id)
		}
	}
	dirs := []string{b.plan.Dir}
	for _, root := range []string{filepath.Dir(filepath.Dir(b.plan.Dir)), b.plan.others} {
		if root == "" {
			continue
		}
		plans, err := scanDir(root, PlanJSON)
		if err != nil {
			return nil, err
		}
		for _, id := range plans {
			if dir := filepath.Join(root, id[0], id[1]); dir != b.plan.Dir && filePrefix(dir) == prefix {
				dirs = append(dirs, dir)
			}
		}
	}
	for _, dir := range dirs {
		known = append(known, readableFiles(dir, prefix)...)
	}
	return known, nil
}

// readableFiles returns the ids with the letters that have a record file in the folder of a plan.
func readableFiles(dir, prefix string) (ids []string) {
	for _, k := range Kinds() {
		if k.Readable != createdColumn {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(dir, k.Table, prefix+"-*.json"))
		for _, file := range files {
			ids = append(ids, strings.TrimSuffix(filepath.Base(file), ".json"))
		}
	}
	return ids
}
