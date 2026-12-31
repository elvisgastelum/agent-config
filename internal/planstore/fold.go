package planstore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"modernc.org/sqlite"
)

// A plan's state is a fold: the value in a record file is the base, and every event sets one field
// over it (Kind.Mutable lists the fields that can change). A rowField event with a null value is a
// tombstone: it deletes the record while its file stays, so another branch that still writes to the
// record never conflicts with the deletion. The newest event of a field, and of the row, wins, in
// id order; a deleted record stays deleted however new its field events are.
//
// A record that names a record the plan does not have (deleted beside it on another branch, or
// never pulled) does not fail the plan: the reference is set aside and reported, and it comes back
// by itself once the record it names is there.

// Fields merge one by one, so two branches can each make a valid change and break a rule of the
// table together (a deferred element needs a reason). One of the fields then keeps the value of the
// record file, and the event is set aside and reported the same way.

// SetAside is one dangling reference, one event that breaks a rule of its table, or one body file that
// cannot be a body, that was left out of the plan while it was read. The files stay.
type SetAside struct {
	Table  string         `json:"table"`
	Key    map[string]any `json:"key"`    // the key of the record that holds the reference
	Field  string         `json:"field"`  // the column
	Value  any            `json:"value"`  // what it names, or the value the event sets
	Parent string         `json:"parent"` // the table of the record it names; "" for an event that breaks a rule
	// Deleted: the named record was deleted by a tombstone (or was itself set aside because of
	// one). False: no file holds it.
	Deleted bool `json:"deleted,omitempty"`
	// Row: the column cannot be empty, so the whole record is left out. False: the record is
	// there and only this column reads something else: Reads.
	Row bool `json:"row,omitempty"`
	// Reads is what the column reads instead: NULL for a reference, the value of the record file
	// for an event that breaks a rule.
	Reads any `json:"reads,omitempty"`
	// File is set only for a body file that is left out (see body.go), and Why says the reason. Of the
	// fields above only Table and Field can be set then: the record of the file, if there is one.
	File string `json:"file,omitempty"`
	Why  string `json:"why,omitempty"`
}

// String is the reference in one line, such as
// "blocks T1, T2: blocker names the deleted tickets T1; the record is left out".
// It is safe to print: the keys and values come from other people's records, so each one is
// escaped and capped (see plainText).
func (s SetAside) String() string {
	return s.text(plainText)
}

// text is the line with every key and value written by str.
func (s SetAside) text(str func(any) string) string {
	if s.File != "" {
		return fmt.Sprintf("the body file %s is left out: %s", PlainText(s.File, 0), s.Why)
	}
	var parts []string
	for _, k := range Kinds() {
		if k.Table != s.Table {
			continue
		}
		for _, c := range k.Key {
			parts = append(parts, str(s.Key[c]))
		}
	}
	if s.Parent == "" {
		return fmt.Sprintf("%s %s: %s = %s breaks a rule of the table together with the other fields; it reads %s", s.Table, strings.Join(parts, ", "), s.Field, str(show(s.Value)), str(show(s.Reads)))
	}
	state, effect := "missing", "the field reads empty"
	if s.Deleted {
		state = "deleted"
	}
	if s.Row {
		effect = "the record is left out"
	}
	return fmt.Sprintf("%s %s: %s names the %s %s %s; %s", s.Table, strings.Join(parts, ", "), s.Field, state, s.Parent, str(s.Value), effect)
}

func show(v any) any {
	if v == nil {
		return "NULL"
	}
	return v
}

// plainTextMax is how many characters plainText keeps of one value.
const plainTextMax = 60

// plainText is one value of a record for a terminal: escaped, and cut when it is long.
func plainText(v any) string {
	return PlainText(fmt.Sprint(v), plainTextMax)
}

// PlainText is s on one line for a terminal: a character that does not print (a line break, an
// escape sequence, a text direction mark) is written as its Go escape, such as \x1b. More than
// limit characters are cut; 0 is no limit.
func PlainText(s string, limit int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		c := string(r)
		if !unicode.IsPrint(r) {
			c = strings.Trim(strconv.QuoteRune(r), "'")
		}
		if n += utf8.RuneCountInString(c); limit > 0 && n > limit {
			return b.String() + "..."
		}
		b.WriteString(c)
	}
	return b.String()
}

// decodeSetAside reads a JSON list of SetAside with exact integers.
func decodeSetAside(data []byte) ([]SetAside, error) {
	if len(data) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var out []SetAside
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	for i := range out {
		var err error
		if out[i].Value, err = scalar(out[i].Value); err != nil {
			return nil, err
		}
		if out[i].Reads, err = scalar(out[i].Reads); err != nil {
			return nil, err
		}
		for c, v := range out[i].Key {
			if out[i].Key[c], err = scalar(v); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// kindOf returns the Kind of a record table.
func kindOf(table string) (Kind, bool) {
	for _, k := range Kinds() {
		if k.Table == table {
			return k, true
		}
	}
	return Kind{}, false
}

// key returns the record's key columns.
func (r record) key() map[string]any {
	key := make(map[string]any, len(r.kind.Key))
	for _, c := range r.kind.Key {
		key[c] = r.vals[c]
	}
	return key
}

// canonicalPath is the path agi gives the record's file; a file renamed by hand has another one.
func (r record) canonicalPath() (string, error) {
	vals := make([]any, len(r.kind.Key))
	for i, c := range r.kind.Key {
		vals[i] = r.vals[c]
	}
	return FileName(r.kind, vals)
}

// with returns the record with the fields set over it. r is not changed.
func (r record) with(fields map[string]any) record {
	vals := make(map[string]any, len(r.vals)+len(fields))
	for c, v := range r.vals {
		vals[c] = v
	}
	for c, v := range fields {
		vals[c] = v
	}
	r.vals = vals
	return r
}

// foldRecords returns the records with the fields of f set over them, without the deleted ones, and
// the events it set aside because their values break a rule of the table. recs is not changed. The
// store's record tables must be empty: a record with events is tried there and taken out again.
func foldRecords(ctx context.Context, q querier, recs []record, f folded) ([]record, []SetAside, error) {
	out := make([]record, 0, len(recs))
	var aside []SetAside
	for _, r := range recs {
		kt := keyText(r.kind.Key, r.key())
		if f.deleted[r.kind.Table][kt] {
			continue
		}
		ff, ok := f.fields[r.kind.Table][kt]
		if !ok {
			out = append(out, r)
			continue
		}
		full := r.with(ff.values)
		valid, err := breaksNoRule(ctx, q, full)
		if err != nil {
			return nil, nil, err
		}
		if valid {
			out = append(out, full)
			continue
		}
		// Hold back one event, the newest that makes the record valid; failing that, all of them.
		cols := make([]string, 0, len(ff.values))
		for c := range ff.values {
			cols = append(cols, c)
		}
		sort.Slice(cols, func(i, j int) bool { return ff.ids[cols[i]] > ff.ids[cols[j]] })
		hold := cols
		for _, c := range cols {
			if valid, err = breaksNoRule(ctx, q, full.without(r, c)); err != nil {
				return nil, nil, err
			}
			if valid {
				hold = []string{c}
				break
			}
		}
		defaults, err := columnDefaults(ctx, q, r.kind.Table)
		if err != nil {
			return nil, nil, err
		}
		for _, c := range hold {
			reads, ok := r.vals[c]
			if !ok {
				reads = defaults[c]
			}
			aside = append(aside, SetAside{Table: r.kind.Table, Key: r.key(), Field: c, Value: ff.values[c], Reads: reads})
		}
		out = append(out, full.without(r, hold...))
	}
	return out, aside, nil
}

// without returns the record with the columns back to what base holds.
func (r record) without(base record, cols ...string) record {
	r = r.with(nil)
	for _, c := range cols {
		if v, ok := base.vals[c]; ok {
			r.vals[c] = v
		} else {
			delete(r.vals, c)
		}
	}
	return r
}

// The extended result codes of a failed CHECK and a failed NOT NULL.
const (
	sqliteCheckFailed   = 275
	sqliteNotNullFailed = 1299
)

// breaksNoRule reports whether the table takes the record: its CHECK and NOT NULL rules hold.
func breaksNoRule(ctx context.Context, q querier, r record) (bool, error) {
	err := insertRecord(ctx, q, r)
	var se *sqlite.Error
	if errors.As(err, &se) && (se.Code() == sqliteCheckFailed || se.Code() == sqliteNotNullFailed) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := q.ExecContext(ctx, "DELETE FROM "+quote(r.kind.Table)); err != nil {
		return false, fmt.Errorf("planstore: import: check %s: %w", r.path, err)
	}
	return true, nil
}

// reference is one foreign key of a table.
type reference struct {
	parent   string
	from, to []string
	nullable string // a referencing column that may be NULL; "" when none may
}

// references returns the foreign keys of a table, from the store's schema.
func references(ctx context.Context, q querier, table string) ([]reference, error) {
	rows, err := q.QueryContext(ctx, `SELECT f.id, f."table", f."from", f."to", c."notnull" = 0 AND c.pk = 0
		FROM pragma_foreign_key_list(?1) f JOIN pragma_table_info(?1) c ON c.name = f."from" ORDER BY f.id, f.seq`, table)
	if err != nil {
		return nil, fmt.Errorf("planstore: references of %s: %w", table, err)
	}
	defer rows.Close()
	var out []reference
	last := int64(-1)
	for rows.Next() {
		var id int64
		var parent, from string
		var to sql.NullString
		var nullable bool
		if err := rows.Scan(&id, &parent, &from, &to, &nullable); err != nil {
			return nil, fmt.Errorf("planstore: references of %s: %w", table, err)
		}
		if id != last {
			out = append(out, reference{parent: parent})
			last = id
		}
		r := &out[len(out)-1]
		if !to.Valid { // REFERENCES parent without columns means its primary key
			k, ok := kindOf(parent)
			if !ok || len(k.Key) <= len(r.to) {
				return nil, fmt.Errorf("planstore: references of %s: cannot tell which column of %s the column %s names", table, parent, from)
			}
			to.String = k.Key[len(r.to)]
		}
		r.from, r.to = append(r.from, from), append(r.to, to.String)
		if nullable && r.nullable == "" {
			r.nullable = from
		}
	}
	return out, rows.Err()
}

// setAsideDangling takes out of recs (already folded) every reference to a record that recs does
// not hold: the column becomes NULL when it may, otherwise the whole record is left out, which can
// leave the records that name it dangling in turn. It returns the records that stay and what was
// set aside. recs is not changed.
func setAsideDangling(ctx context.Context, q querier, recs []record, f folded) ([]record, []SetAside, error) {
	refs := map[string][]reference{}
	for _, r := range recs {
		t := r.kind.Table
		if _, ok := refs[t]; ok {
			continue
		}
		var err error
		if refs[t], err = references(ctx, q, t); err != nil {
			return nil, nil, err
		}
	}
	// gone holds the records set aside because of a tombstone, by table and key text.
	gone := map[string]map[string]bool{}
	recs = slices.Clone(recs)
	var aside []SetAside
	for {
		held := map[string]map[string]bool{} // "table(columns)" -> texts of the values records hold there
		holds := func(ref reference, text string) bool {
			at := ref.parent + "(" + strings.Join(ref.to, ",") + ")"
			set, ok := held[at]
			if !ok {
				set = map[string]bool{}
				for _, r := range recs {
					if r.kind.Table == ref.parent {
						set[keyText(ref.to, r.vals)] = true
					}
				}
				held[at] = set
			}
			return set[text]
		}
		kept := make([]record, 0, len(recs))
		for _, r := range recs {
			leave := false
			for _, ref := range refs[r.kind.Table] {
				target := make(map[string]any, len(ref.from))
				null := false
				for i, c := range ref.from {
					if target[ref.to[i]] = r.vals[c]; r.vals[c] == nil {
						null = true
					}
				}
				text := keyText(ref.to, target)
				if null || holds(ref, text) {
					continue
				}
				field := ref.nullable
				if field == "" {
					field = ref.from[0]
				}
				s := SetAside{Table: r.kind.Table, Key: r.key(), Field: field, Value: r.vals[field], Parent: ref.parent,
					Deleted: f.deleted[ref.parent][text] || gone[ref.parent][text], Row: ref.nullable == ""}
				aside = append(aside, s)
				if s.Row {
					leave = true
					if s.Deleted {
						if gone[s.Table] == nil {
							gone[s.Table] = map[string]bool{}
						}
						gone[s.Table][keyText(r.kind.Key, s.Key)] = true
					}
					break
				}
				r = r.with(map[string]any{field: nil})
			}
			if !leave {
				kept = append(kept, r)
			}
		}
		if len(kept) == len(recs) {
			return kept, aside, nil
		}
		recs = kept
	}
}

// loadRecords replaces the store's rows and progress with what the record files and the events
// (sorted by id) fold to, inside the caller's transaction.
func loadRecords(ctx context.Context, q querier, recs []record, events []Event) (ImportResult, error) {
	f := fold(events)
	res, err := importRecords(ctx, q, recs, f)
	if err != nil {
		return res, err
	}
	return res, applySessions(ctx, q, f)
}

// loadFiles is loadRecords from record files and the engine's own events. It also makes the design
// tables, which the engine always has.
func loadFiles(ctx context.Context, tx *sql.Tx, files map[string][]byte) (ImportResult, error) {
	recs, err := parseRecords(files)
	if err != nil {
		return ImportResult{}, err
	}
	bodies, err := engineEventBodies(ctx, tx)
	if err != nil {
		return ImportResult{}, err
	}
	evs, err := decodeEvents(bodies, engineWhere)
	if err != nil {
		return ImportResult{}, err
	}
	res, err := loadRecords(ctx, tx, recs, evs)
	if err != nil {
		return res, err
	}
	_, err = ensureDesign(ctx, tx)
	return res, err
}

// asideIndex finds what was set aside by table and key text.
type asideIndex struct {
	rows map[string]SetAside       // records left out
	cols map[string]map[string]any // columns that read something else, and what
	held map[string][]string       // the ones of cols whose event breaks a rule
}

func indexAside(aside []SetAside) asideIndex {
	x := asideIndex{rows: map[string]SetAside{}, cols: map[string]map[string]any{}, held: map[string][]string{}}
	for _, s := range aside {
		if s.File != "" {
			continue // nextBodies looks at the file itself
		}
		k, ok := kindOf(s.Table)
		if !ok {
			continue
		}
		at := s.Table + keyText(k.Key, s.Key)
		if s.Row {
			x.rows[at] = s
			continue
		}
		if x.cols[at] == nil {
			x.cols[at] = map[string]any{}
		}
		x.cols[at][s.Field] = s.Reads
		if s.Parent == "" {
			x.held[at] = append(x.held[at], s.Field)
		}
	}
	return x
}

// unchanged reports whether the column of the record at still reads what it was set aside for.
func (x asideIndex) unchanged(at, col string, got any) bool {
	reads, ok := x.cols[at][col]
	return ok && sameStored(got, reads)
}

// nextFiles works out the record files of the plan after a write. disk holds the files as they are,
// after what the store renders to now, and before what it rendered to before the write (nil when
// that is not known: then every file is written the way agi renders it). f and aside are what the
// store was loaded with.
//
// The files of deleted and set aside records always stay. With fieldEvents no file that exists is
// changed or removed: events carry every change. Without it a changed row rewrites its file and a
// deleted row removes it; a rewritten file keeps what the store cannot show, the base of its
// progress fields and a reference that was set aside. A new row with the key of a record that was
// left out is refused, because it would replace that record.
//
// The body files follow their records, and are written with fieldEvents too: see nextBodies.
//
// canon is disk with each file under the name agi gives it.
func nextFiles(disk, before, after map[string][]byte, f folded, aside []SetAside, fieldEvents bool) (canon, next map[string][]byte, err error) {
	if _, ok := disk[PlanJSON]; !ok {
		next = maps.Clone(after) // no JSON plan yet
		return disk, next, nextBodies(disk, nil, after, next, nil)
	}
	recs, err := parseRecords(disk)
	if err != nil {
		return nil, nil, err
	}
	x := indexAside(aside)
	loaded := make(map[string]bool, len(recs))
	canon = make(map[string][]byte, len(disk))
	next = make(map[string][]byte, len(after))
	for _, r := range recs {
		rel, err := r.canonicalPath()
		if err != nil {
			return nil, nil, err
		}
		old := disk[r.path]
		canon[rel] = old
		kt := keyText(r.kind.Key, r.key())
		at := r.kind.Table + kt
		data, live := after[rel]
		if _, left := x.rows[at]; !left && !f.deleted[r.kind.Table][kt] {
			loaded[rel] = true
		}
		if s, left := x.rows[at]; left && live {
			vals, err := decodeRecord(data, rel)
			if err != nil {
				return nil, nil, err
			}
			vals = r.kind.showExtra(vals)
			if !matches(r, f.fields[r.kind.Table][kt], vals, x, at) {
				return nil, nil, fmt.Errorf("planstore: %s is already a record of the plan that was set aside (%s); bring back what it names, or use another id; nothing was written", rel, s)
			}
			next[rel] = old
			continue
		}
		switch {
		case !live:
			_, left := x.rows[at]
			if fieldEvents || left || f.deleted[r.kind.Table][kt] {
				next[rel] = old
			}
			continue
		case fieldEvents, before != nil && bytes.Equal(before[rel], data):
			next[rel] = old
			continue
		}
		vals, err := decodeRecord(data, rel)
		if err != nil {
			return nil, nil, err
		}
		vals = r.kind.showExtra(vals)
		if before == nil && sameUnderEvents(r, f.fields[r.kind.Table][kt], vals, x, at) {
			next[rel] = old
			continue
		}
		kept := false
		for _, c := range r.kind.Progress {
			if v, ok := r.vals[c]; ok {
				vals[c], kept = v, true
			}
		}
		for c := range x.cols[at] {
			got, rendered := vals[c]
			if v, ok := r.vals[c]; ok && rendered && x.unchanged(at, c, got) {
				vals[c], kept = v, true
			}
		}
		if kept {
			if r.kind.File != "" {
				delete(vals, r.kind.Key[0])
			}
			if data, err = encodeRecord(r.kind.hideExtra(vals)); err != nil {
				return nil, nil, fmt.Errorf("planstore: export %s: %w", rel, err)
			}
		}
		next[rel] = data
	}
	for rel, data := range after {
		if _, ok := next[rel]; !ok && !isBody(rel) {
			next[rel] = data
		}
	}
	for _, rel := range bodyPaths(disk) {
		canon[rel] = disk[rel]
	}
	if err := nextBodies(disk, canon, after, next, loaded); err != nil {
		return nil, nil, err
	}
	// after holds no two such names, but a file that stays can collide with a new one. Two body files
	// that stay as they are were there before: at least one has no record, and is reported.
	stays := func(rel string) bool {
		old, ok := disk[rel]
		return ok && isBody(rel) && bytes.Equal(old, next[rel])
	}
	lower := make(map[string]string, len(next))
	for rel := range next {
		if other, dup := lower[strings.ToLower(rel)]; dup && !(stays(rel) && stays(other)) {
			if other > rel {
				other, rel = rel, other
			}
			return nil, nil, fmt.Errorf("planstore: export: %s and %s differ only in letter case, so they collide on Windows and macOS; use another id", other, rel)
		}
		lower[strings.ToLower(rel)] = rel
	}
	return canon, next, nil
}

// matches reports whether the rendered row vals is the record r with the fields of ff over it, but
// for the columns that were set aside. at is the record's place in x.
func matches(r record, ff foldedField, vals map[string]any, x asideIndex, at string) bool {
	for c, v := range vals {
		if x.unchanged(at, c, v) {
			continue
		}
		want, ok := ff.values[c]
		if !ok {
			if want, ok = r.vals[c]; !ok && !slices.Contains(r.kind.Extra, c) {
				return false
			}
		}
		if !sameStored(v, want) {
			return false
		}
	}
	return true
}

// sameUnderEvents reports whether the rendered row vals differs from its record r only by the
// fields that events set, at least one of them kept in record files.
func sameUnderEvents(r record, ff foldedField, vals map[string]any, x asideIndex, at string) bool {
	for c := range ff.values {
		if _, ok := vals[c]; ok {
			return matches(r, ff, vals, x, at)
		}
	}
	return false
}

// encodeRecord renders one record file: sorted keys, two-space indent and a final newline.
func encodeRecord(vals map[string]any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(vals); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sameStored is sameValue for a value of the store and one of a record file or event, which SQLite
// may have converted to the column's type (1 and 1.0, or 5 in a text column).
func sameStored(a, b any) bool {
	if sameValue(a, b) {
		return true
	}
	a, b = normalizeValue(a), normalizeValue(b)
	_, aText := a.(string)
	_, bText := b.(string)
	if a == nil || b == nil || (aText && bText) {
		return false
	}
	num := func(v any) (float64, bool) {
		switch x := v.(type) {
		case int64:
			return float64(x), true
		case float64:
			return x, true
		case string:
			f, err := strconv.ParseFloat(x, 64)
			return f, err == nil
		}
		return 0, false
	}
	// Two integers are compared exactly by sameValue; a float cannot tell large ones apart.
	if ia, ok := a.(int64); ok {
		if ib, ok := b.(int64); ok {
			return ia == ib
		}
		if s, ok := b.(string); ok && s == strconv.FormatInt(ia, 10) {
			return true
		}
	}
	x, okX := num(a)
	y, okY := num(b)
	return okX && okY && x == y
}

// ErrFixedField means a write changed a field that never changes once its record is made (it is not
// in Kind.Mutable), in a plan whose changes are events.
var ErrFixedField = errors.New("the field never changes once its record is made")

// storeChanges compares the store with what recs, the record files as they are after this write, and
// events fold to, and returns one new event for every difference, in a stable order, without an id
// or time (see stampEvents). aside is what the store was loaded without; it is never a change.
//
// Every difference in a progress field is an event, and so is one in a field that already has an
// event, which would otherwise win over the rewritten record. A row that a tombstone deletes and
// that is in the store again gets an event that restores it. With fieldEvents every Kind.Mutable
// field is compared, a record the store no longer has gets a tombstone, and a change to any other
// field is refused with ErrFixedField. A new block gets an event too, which says who made it.
//
// A write to a record with an event that breaks a rule settles it: the column gets an event with the
// value it reads, so the record stays as the write left it. written names the record files the write
// changes, for the changes that are not events. pulled is what the events fold to that the store was
// not loaded with yet: an event that only keeps a value, which nobody wrote, never beats one of them.
//
// A ProgressTables row gets an event when it is new (rowField with its columns), gone while its
// ticket still exists (rowField, null), or has a changed column. Rows whose ticket is gone (a
// deleted ticket takes its sessions) get no event, so another branch that still has the ticket
// keeps them.
func storeChanges(ctx context.Context, q querier, recs []record, events []Event, aside []SetAside, written []string, pulled folded, fieldEvents bool) ([]Event, error) {
	f := fold(events)
	x := indexAside(aside)
	var out []Event
	for _, k := range Kinds() {
		if !fieldEvents && len(k.Progress) == 0 && len(f.fields[k.Table]) == 0 && len(f.deleted[k.Table]) == 0 {
			continue
		}
		src, cols, err := sourceTable(ctx, q, k)
		if err != nil {
			return nil, fmt.Errorf("planstore: read %s: %w", k.Table, err)
		}
		if len(cols) == 0 {
			continue
		}
		defaults, err := columnDefaults(ctx, q, src)
		if err != nil {
			return nil, err
		}
		cols = slices.DeleteFunc(cols, func(c string) bool { return slices.Contains(k.Key, c) || (k.Body && c == bodyColumn) })
		sort.Strings(cols)
		rows, err := readAll(ctx, q, src, k.Key, cols)
		if err != nil {
			return nil, err
		}
		sortRows(k.Key, rows)
		base := map[string]record{}
		for _, r := range recs {
			if r.kind.Table == k.Table {
				base[keyText(k.Key, r.key())] = r
			}
		}
		live := map[string]bool{}
		for _, r := range rows {
			key := rowKey(k.Key, r.key)
			kt := keyText(k.Key, key)
			live[kt] = true
			at, had := k.Table+kt, len(out)
			now := map[string]any{}
			if f.deleted[k.Table][kt] {
				out = append(out, Event{Table: k.Table, Key: key, Field: rowField, Value: map[string]any{}})
			} else if fieldEvents && k.Table == "blocks" && slices.Contains(written, base[kt].path) {
				// A new one. Its record has no room for who made it: two people who add the same block must write the
				// same file. So an event says it, as one does for a block that comes back.
				out = append(out, Event{Table: k.Table, Key: key, Field: rowField, Value: map[string]any{}})
			}
			ff := f.fields[k.Table][kt]
			for i, c := range cols {
				got := normalizeValue(r.vals[i])
				now[c] = got
				want, set := ff.values[c]
				mutable := slices.Contains(k.Mutable, c)
				if !set {
					if !fieldEvents && !slices.Contains(k.Progress, c) {
						continue // its change is in the rewritten record file
					}
					var known bool
					if want, known = base[kt].vals[c]; !known {
						if want, known = defaults[c]; !known {
							// A default such as datetime('now') differs on every load: keep this one.
							if _, ok := pulled.fields[k.Table][kt].values[c]; mutable && !ok {
								out = append(out, Event{Table: k.Table, Key: key, Field: c, Value: got})
							}
							continue
						}
					}
				}
				if sameStored(got, want) || x.unchanged(at, c, got) {
					continue
				}
				if !mutable {
					instead := ""
					if k.Table == "decisions" {
						instead = fmt.Sprintf("; add a new decision with supersedes = '%v' instead", key["id"])
					}
					return nil, fmt.Errorf("planstore: %s.%s of %s: %w; nothing was written%s", k.Table, c, kt, ErrFixedField, instead)
				}
				out = append(out, Event{Table: k.Table, Key: key, Field: c, Value: got})
			}
			if len(out) == had && !slices.Contains(written, base[kt].path) {
				continue
			}
			for _, c := range x.held[at] {
				if x.unchanged(at, c, now[c]) && pulled.fields[k.Table][kt].ids[c] < ff.ids[c] {
					out = append(out, Event{Table: k.Table, Key: key, Field: c, Value: now[c]})
				}
			}
		}
		if !fieldEvents || k.File != "" {
			continue
		}
		var gone []string
		for kt := range base {
			if _, left := x.rows[k.Table+kt]; !left && !live[kt] && !f.deleted[k.Table][kt] {
				gone = append(gone, kt)
			}
		}
		sort.Strings(gone)
		for _, kt := range gone {
			out = append(out, Event{Table: k.Table, Key: base[kt].key(), Field: rowField, Value: nil})
		}
	}
	sessions, err := sessionChanges(ctx, q, f)
	return append(out, sessions...), err
}

// pulledChanges returns an event for each field that the engine changed in its rows (render) since it
// was loaded from disk and that only a pulled event sets: the rewritten record file would lose to
// that event. known is what the engine's own events fold to, pulled what the checkout's do.
func pulledChanges(ctx context.Context, q querier, disk, render []record, known, pulled folded, aside []SetAside) ([]Event, error) {
	x := indexAside(aside)
	rows := map[string]record{}
	for _, r := range render {
		rows[r.kind.Table+keyText(r.kind.Key, r.key())] = r
	}
	var out []Event
	for _, r := range disk {
		kt := keyText(r.kind.Key, r.key())
		row, ok := rows[r.kind.Table+kt]
		if !ok {
			continue
		}
		fields := pulled.fields[r.kind.Table][kt].values
		for _, c := range r.kind.Mutable {
			if _, ok := fields[c]; !ok || slices.Contains(r.kind.Progress, c) {
				continue
			}
			if _, ok := known.fields[r.kind.Table][kt].values[c]; ok {
				continue // storeChanges compares it
			}
			was, ok := r.vals[c]
			if !ok {
				defaults, err := columnDefaults(ctx, q, r.kind.Table)
				if err != nil {
					return nil, err
				}
				was, ok = defaults[c]
			}
			if ok && !sameStored(row.vals[c], was) && !x.unchanged(r.kind.Table+kt, c, row.vals[c]) {
				out = append(out, Event{Table: r.kind.Table, Key: r.key(), Field: c, Value: row.vals[c]})
			}
		}
	}
	return out, nil
}

// columnDefaults returns the constant default of each column of a table, nil for a column without
// one. A column whose default is computed (an expression in parentheses) is left out.
func columnDefaults(ctx context.Context, q querier, table string) (map[string]any, error) {
	rows, err := q.QueryContext(ctx, "SELECT name, dflt_value FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, fmt.Errorf("planstore: defaults of %s: %w", table, err)
	}
	exprs := map[string]sql.NullString{}
	for rows.Next() {
		var name string
		var d sql.NullString
		if err := rows.Scan(&name, &d); err != nil {
			rows.Close()
			return nil, fmt.Errorf("planstore: defaults of %s: %w", table, err)
		}
		exprs[name] = d
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("planstore: defaults of %s: %w", table, err)
	}
	vals := make(map[string]any, len(exprs))
	for c, d := range exprs {
		if !d.Valid {
			vals[c] = nil
			continue
		}
		if strings.Contains(d.String, "(") {
			continue
		}
		var v any
		// The default is the schema's own constant.
		if err := q.QueryRowContext(ctx, "SELECT "+d.String).Scan(&v); err != nil {
			return nil, fmt.Errorf("planstore: default of %s.%s: %w", table, c, err)
		}
		vals[c] = normalizeValue(v)
	}
	return vals, nil
}

func sortRows(keyCols []string, rows []progressRow) {
	sort.Slice(rows, func(i, j int) bool {
		return keyText(keyCols, rowKey(keyCols, rows[i].key)) < keyText(keyCols, rowKey(keyCols, rows[j].key))
	})
}
