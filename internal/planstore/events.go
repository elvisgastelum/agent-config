package planstore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Progress (tickets.status, tickets.pr_url, epics.pr_url, epics.merged_at and the ticket_sessions
// rows) is a committed event log: every change agi makes writes one new file
// progress/events/<id>.json into the plan directory, and nothing in that directory is ever
// rewritten or removed. Two branches that each add events add files with different names, so git
// never conflicts on them. A field's current value is its newest event, in id order (ids sort by
// the time they were made). A field without an event holds its column default.
//
// The engine (the plan's plan.sqlite in the main checkout) keeps every event it has seen in
// eventsTable, the union of the event files of every checkout that used it, so all worktrees see
// a change at once and a rebuild from one checkout's records keeps the events of the others.

// EventsDir is the directory of the progress event files, relative to the plan directory.
const EventsDir = "progress/events"

// eventsTable holds the engine's events: the exact bytes of each event file, by id. Like
// cacheMetaTable it is never part of Schema() and agi query refuses writes to it.
const eventsTable = "agi_events"

// rowField is the field of an event that creates (value: an object of the row's other columns)
// or deletes (value: null) a ProgressTables row.
const rowField = "*"

// sessionKey is the key of the ticket_sessions rows.
var sessionKey = []string{"ticket_id", "session_id"}

// Event is one progress change.
type Event struct {
	ID    string         // the file name without .json; sorts by the time it was made
	Table string         // tickets, epics or ticket_sessions
	Key   map[string]any // the row's key columns
	Field string         // a progress column, or rowField for a whole ProgressTables row
	Value any            // nil, string, int64 or float64; for rowField nil or map[string]any
	Time  string         // when it was made, UTC RFC 3339 with milliseconds
}

// eventKeyColumns returns the key columns of a table whose progress is logged, or nil when the
// table has none.
func eventKeyColumns(table string) []string {
	if slices.Contains(ProgressTables, table) {
		if table == "ticket_sessions" {
			return sessionKey
		}
		return nil
	}
	for _, k := range Kinds() {
		if k.Table == table && len(k.Progress) > 0 {
			return k.Key
		}
	}
	return nil
}

// progressKinds are the Kinds with progress columns.
func progressKinds() []Kind {
	var out []Kind
	for _, k := range Kinds() {
		if len(k.Progress) > 0 {
			out = append(out, k)
		}
	}
	return out
}

// validEventID reports whether id can name an event file: an id the generator makes (14 digits and
// lowercase letters of Crockford's base32), so ids sort as text in the order they were made, need
// no escaping, and a new id can always sort after the newest one (see idGen.textAfter).
func validEventID(id string) bool {
	_, _, ok := parseTextID(id)
	return ok
}

// eventRel is the path of an event file relative to the plan directory.
func eventRel(id string) string { return EventsDir + "/" + id + ".json" }

// encodeEvent renders an event the way records are rendered: sorted keys, two-space indent and a
// final newline.
func encodeEvent(e Event) ([]byte, error) {
	obj := map[string]any{"table": e.Table, "key": e.Key, "field": e.Field, "value": e.Value, "time": e.Time}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(obj); err != nil {
		return nil, fmt.Errorf("planstore: event %s: %w", e.ID, err)
	}
	return buf.Bytes(), nil
}

// decodeEvent reads and checks one event: exactly the keys table, key, field, value and time;
// a known table and field; the table's key columns with string or integer values; scalar values
// (an object of scalars or null for rowField).
func decodeEvent(id, where string, data []byte) (Event, error) {
	bad := func(format string, args ...any) (Event, error) {
		return Event{}, fmt.Errorf("planstore: event %s: %s", where, fmt.Sprintf(format, args...))
	}
	if !validEventID(id) {
		return bad("the id %q is not an id agi makes (14 digits and lowercase letters, no i, l, o or u)", id)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return bad("%v", err)
	}
	if raw == nil {
		return bad("not a JSON object")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return bad("more than one JSON value")
	}
	for k := range raw {
		switch k {
		case "table", "key", "field", "value", "time":
		default:
			return bad("unknown key %q", k)
		}
	}
	e := Event{ID: id}
	var ok bool
	if e.Table, ok = raw["table"].(string); !ok {
		return bad("table must be a string")
	}
	keyCols := eventKeyColumns(e.Table)
	if keyCols == nil {
		return bad("the table %q has no progress", e.Table)
	}
	if e.Field, ok = raw["field"].(string); !ok {
		return bad("field must be a string")
	}
	if e.Time, ok = raw["time"].(string); !ok {
		return bad("time must be a string")
	}
	key, ok := raw["key"].(map[string]any)
	if !ok || len(key) != len(keyCols) {
		return bad("key must be an object of %s", strings.Join(keyCols, ", "))
	}
	e.Key = map[string]any{}
	for _, c := range keyCols {
		v, err := scalar(key[c])
		if err != nil {
			return bad("key %s: %v", c, err)
		}
		switch v.(type) {
		case string, int64:
		default:
			return bad("key %s must be a string or an integer", c)
		}
		e.Key[c] = v
	}
	value, present := raw["value"]
	if !present {
		return bad("value is missing")
	}
	if e.Table == "ticket_sessions" {
		if e.Field == rowField {
			if value == nil {
				return e, nil
			}
			obj, ok := value.(map[string]any)
			if !ok {
				return bad("the value of a %s event must be an object or null", rowField)
			}
			row := map[string]any{}
			for c, v := range obj {
				if slices.Contains(sessionKey, c) {
					return bad("the row value holds the key column %s", c)
				}
				sv, err := scalar(v)
				if err != nil {
					return bad("value %s: %v", c, err)
				}
				row[c] = sv
			}
			e.Value = row
			return e, nil
		}
		if e.Field == "" || slices.Contains(sessionKey, e.Field) {
			return bad("the field %q cannot change", e.Field)
		}
	} else {
		var kind Kind
		for _, k := range progressKinds() {
			if k.Table == e.Table {
				kind = k
			}
		}
		if !slices.Contains(kind.Progress, e.Field) {
			return bad("%s is not a progress column of %s", e.Field, e.Table)
		}
	}
	v, err := scalar(value)
	if err != nil {
		return bad("value: %v", err)
	}
	e.Value = v
	return e, nil
}

// scalar turns a decoded JSON value into nil, string, int64 or float64.
func scalar(v any) (any, error) {
	switch x := v.(type) {
	case nil, string:
		return x, nil
	case json.Number:
		if i, err := strconv.ParseInt(string(x), 10, 64); err == nil {
			return i, nil
		}
		if f, err := strconv.ParseFloat(string(x), 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
			return f, nil
		}
		return nil, fmt.Errorf("the number %s is not valid", x)
	}
	return nil, errors.New("must be a string, number or null")
}

// eventFiles returns the bytes of the plan's event files by id. A missing directory holds none;
// a file whose name is not <id>.json with a valid id is refused.
func eventFiles(dir string) (map[string][]byte, error) {
	out := map[string][]byte{}
	sub := filepath.Join(dir, filepath.FromSlash(EventsDir))
	entries, err := os.ReadDir(sub)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("planstore: read %s: %w", EventsDir, err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if !validEventID(id) {
			return nil, fmt.Errorf("planstore: %s/%s: an event file is named <id>.json, with an id agi makes (14 digits and lowercase letters, no i, l, o or u)", EventsDir, name)
		}
		data, err := os.ReadFile(filepath.Join(sub, name))
		if err != nil {
			return nil, fmt.Errorf("planstore: read %s/%s: %w", EventsDir, name, err)
		}
		out[id] = data
	}
	return out, nil
}

// decodeEvents decodes events by id and returns them sorted by id.
func decodeEvents(raw map[string][]byte, where func(id string) string) ([]Event, error) {
	ids := make([]string, 0, len(raw))
	for id := range raw {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Event, 0, len(ids))
	for _, id := range ids {
		e, err := decodeEvent(id, where(id), raw[id])
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func fileWhere(id string) string   { return eventRel(id) }
func engineWhere(id string) string { return id + " in the engine" }

// ensureEventsTable creates eventsTable when missing.
func ensureEventsTable(ctx context.Context, q querier) error {
	if _, err := q.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS "+eventsTable+" (id TEXT PRIMARY KEY, body TEXT NOT NULL)"); err != nil {
		return fmt.Errorf("planstore: events table: %w", err)
	}
	return nil
}

// engineEventBodies returns the engine's events by id; none when the table does not exist.
func engineEventBodies(ctx context.Context, q querier) (map[string][]byte, error) {
	out := map[string][]byte{}
	cols, err := tableColumns(ctx, q, eventsTable)
	if err != nil {
		return nil, fmt.Errorf("planstore: read events: %w", err)
	}
	if len(cols) == 0 {
		return out, nil
	}
	rows, err := q.QueryContext(ctx, "SELECT id, body FROM "+eventsTable)
	if err != nil {
		return nil, fmt.Errorf("planstore: read events: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, body string
		if err := rows.Scan(&id, &body); err != nil {
			return nil, fmt.Errorf("planstore: read events: %w", err)
		}
		out[id] = []byte(body)
	}
	return out, rows.Err()
}

// unionEvents adds the file events the engine does not hold to eventsTable, and replaces an
// engine copy whose bytes differ from the file (the committed file wins). It checks every file
// event first and reports whether the engine changed.
func unionEvents(ctx context.Context, q querier, files map[string][]byte) (bool, error) {
	if _, err := decodeEvents(files, fileWhere); err != nil {
		return false, err
	}
	if err := ensureEventsTable(ctx, q); err != nil {
		return false, err
	}
	have, err := engineEventBodies(ctx, q)
	if err != nil {
		return false, err
	}
	ids := make([]string, 0, len(files))
	for id := range files {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	changed := false
	for _, id := range ids {
		old, ok := have[id]
		if ok && bytes.Equal(old, files[id]) {
			continue
		}
		if _, err := q.ExecContext(ctx, "INSERT OR REPLACE INTO "+eventsTable+" (id, body) VALUES (?, ?)", id, string(files[id])); err != nil {
			return false, fmt.Errorf("planstore: add event %s: %w", id, err)
		}
		changed = true
	}
	return changed, nil
}

// mergedEvents is the union of the engine's events and files (a file wins over an engine copy
// with the same id), decoded and sorted by id.
func mergedEvents(engine, files map[string][]byte) ([]Event, error) {
	all := map[string][]byte{}
	for id, b := range engine {
		all[id] = b
	}
	for id, b := range files {
		all[id] = b
	}
	return decodeEvents(all, func(id string) string {
		if _, ok := files[id]; ok {
			return fileWhere(id)
		}
		return engineWhere(id)
	})
}

// keyText is a comparable text for a row key: its values in key column order, typed.
func keyText(cols []string, key map[string]any) string {
	vals := make([]any, len(cols))
	for i, c := range cols {
		vals[i] = key[c]
	}
	b, _ := json.Marshal(vals)
	return string(b)
}

// eventSlot names what an event sets: one field of a row, or for ticket_sessions the whole row,
// which its row and column events share.
func eventSlot(e Event) string {
	slot := e.Table + "\x00" + keyText(eventKeyColumns(e.Table), e.Key)
	if e.Table == "ticket_sessions" {
		return slot
	}
	return slot + "\x00" + e.Field
}

// uncovered returns the changes whose slot none of events sets.
func uncovered(changes, events []Event) []Event {
	set := make(map[string]bool, len(events))
	for _, e := range events {
		set[eventSlot(e)] = true
	}
	out := changes[:0:0]
	for _, c := range changes {
		if !set[eventSlot(c)] {
			out = append(out, c)
		}
	}
	return out
}

// folded is what a list of events comes to: the newest value of every progress field, and the
// rows of the ProgressTables.
type folded struct {
	fields   map[string]map[string]foldedField // table -> key text -> field values
	sessions map[string]foldedRow              // key text -> row (absent when deleted or never made)
}

type foldedField struct {
	key    map[string]any
	values map[string]any // field -> value
}

type foldedRow struct {
	key  map[string]any
	cols map[string]any
}

// fold applies the events in order (they must be sorted by id): a field takes the value of its
// newest event; a session row is made or removed by a rowField event and changed by a field
// event while it exists.
func fold(events []Event) folded {
	f := folded{fields: map[string]map[string]foldedField{}, sessions: map[string]foldedRow{}}
	for _, e := range events {
		kt := keyText(eventKeyColumns(e.Table), e.Key)
		if e.Table == "ticket_sessions" {
			if e.Field == rowField {
				if e.Value == nil {
					delete(f.sessions, kt)
					continue
				}
				cols := map[string]any{}
				for c, v := range e.Value.(map[string]any) {
					cols[c] = v
				}
				f.sessions[kt] = foldedRow{key: e.Key, cols: cols}
				continue
			}
			if row, ok := f.sessions[kt]; ok {
				row.cols[e.Field] = e.Value
			}
			continue
		}
		byKey := f.fields[e.Table]
		if byKey == nil {
			byKey = map[string]foldedField{}
			f.fields[e.Table] = byKey
		}
		ff, ok := byKey[kt]
		if !ok {
			ff = foldedField{key: e.Key, values: map[string]any{}}
			byKey[kt] = ff
		}
		ff.values[e.Field] = e.Value
	}
	return f
}

// progressDefaults returns the default of every progress column the store has, by table: the
// value a row imported from its record (which leaves progress out) starts with.
func progressDefaults(ctx context.Context, q querier) (map[string]map[string]any, error) {
	out := map[string]map[string]any{}
	for _, k := range progressKinds() {
		rows, err := q.QueryContext(ctx, "SELECT name, dflt_value FROM pragma_table_info(?)", k.Table)
		if err != nil {
			return nil, fmt.Errorf("planstore: progress defaults of %s: %w", k.Table, err)
		}
		dflt := map[string]sql.NullString{}
		for rows.Next() {
			var name string
			var d sql.NullString
			if err := rows.Scan(&name, &d); err != nil {
				rows.Close()
				return nil, fmt.Errorf("planstore: progress defaults of %s: %w", k.Table, err)
			}
			dflt[name] = d
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("planstore: progress defaults of %s: %w", k.Table, err)
		}
		vals := map[string]any{}
		for _, c := range k.Progress {
			d, ok := dflt[c]
			if !ok {
				continue // the store has no such column
			}
			if !d.Valid {
				vals[c] = nil
				continue
			}
			var v any
			// The default is the schema's own constant expression.
			if err := q.QueryRowContext(ctx, "SELECT "+d.String).Scan(&v); err != nil {
				return nil, fmt.Errorf("planstore: progress default of %s.%s: %w", k.Table, c, err)
			}
			vals[c] = normalizeValue(v)
		}
		out[k.Table] = vals
	}
	return out, nil
}

// normalizeValue makes a scanned value comparable with a decoded one: bytes become a string.
func normalizeValue(v any) any {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return v
}

func sameValue(a, b any) bool {
	a, b = normalizeValue(a), normalizeValue(b)
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case int64:
		y, ok := b.(int64)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	}
	return false
}

// applyFold sets the store's progress to what events fold to: every progress column back to its
// default, then each field with an event to its newest value; the ProgressTables rows are
// replaced by the folded rows whose ticket exists. Events of rows the store does not have are
// skipped. An event naming a column the store does not have is refused.
func applyFold(ctx context.Context, q querier, events []Event) error {
	f := fold(events)
	defaults, err := progressDefaults(ctx, q)
	if err != nil {
		return err
	}
	for _, k := range progressKinds() {
		vals := defaults[k.Table]
		if len(vals) == 0 {
			continue
		}
		cols := make([]string, 0, len(vals))
		for c := range vals {
			cols = append(cols, c)
		}
		sort.Strings(cols)
		sets := make([]string, len(cols))
		args := make([]any, len(cols))
		for i, c := range cols {
			sets[i] = quote(c) + " = ?"
			args[i] = vals[c]
		}
		if _, err := q.ExecContext(ctx, "UPDATE "+quote(k.Table)+" SET "+strings.Join(sets, ", "), args...); err != nil {
			return fmt.Errorf("planstore: reset progress of %s: %w", k.Table, err)
		}
		wheres := make([]string, len(k.Key))
		for i, c := range k.Key {
			wheres[i] = quote(c) + " = ?"
		}
		byKey := f.fields[k.Table]
		keys := make([]string, 0, len(byKey))
		for kt := range byKey {
			keys = append(keys, kt)
		}
		sort.Strings(keys)
		for _, kt := range keys {
			ff := byKey[kt]
			fields := make([]string, 0, len(ff.values))
			for c := range ff.values {
				fields = append(fields, c)
			}
			sort.Strings(fields)
			for _, c := range fields {
				if _, ok := vals[c]; !ok {
					return fmt.Errorf("planstore: a progress event sets %s.%s, which the store does not have", k.Table, c)
				}
				args := []any{ff.values[c]}
				for _, kc := range k.Key {
					args = append(args, ff.key[kc])
				}
				if _, err := q.ExecContext(ctx, "UPDATE "+quote(k.Table)+" SET "+quote(c)+" = ? WHERE "+strings.Join(wheres, " AND "), args...); err != nil {
					return fmt.Errorf("planstore: apply progress of %s: %w", k.Table, err)
				}
			}
		}
	}
	for _, t := range ProgressTables {
		cols, err := tableColumns(ctx, q, t)
		if err != nil {
			return fmt.Errorf("planstore: apply progress of %s: %w", t, err)
		}
		if len(cols) == 0 {
			if len(f.sessions) > 0 {
				return fmt.Errorf("planstore: progress events hold %s rows, which the store has no table for", t)
			}
			continue
		}
		if _, err := q.ExecContext(ctx, "DELETE FROM "+quote(t)); err != nil {
			return fmt.Errorf("planstore: apply progress of %s: %w", t, err)
		}
		keys := make([]string, 0, len(f.sessions))
		for kt := range f.sessions {
			keys = append(keys, kt)
		}
		sort.Strings(keys)
		for _, kt := range keys {
			row := f.sessions[kt]
			var has bool
			if err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM tickets WHERE id = ?)", row.key["ticket_id"]).Scan(&has); err != nil {
				return fmt.Errorf("planstore: apply progress of %s: %w", t, err)
			}
			if !has {
				continue
			}
			names := append([]string{}, sessionKey...)
			for c := range row.cols {
				names = append(names, c)
			}
			sort.Strings(names[len(sessionKey):])
			args := make([]any, len(names))
			for i, c := range names {
				if !slices.Contains(cols, c) {
					return fmt.Errorf("planstore: a progress event sets %s.%s, which the store does not have", t, c)
				}
				if i < len(sessionKey) {
					args[i] = row.key[c]
				} else {
					args[i] = row.cols[c]
				}
			}
			marks := strings.TrimSuffix(strings.Repeat("?, ", len(names)), ", ")
			if _, err := q.ExecContext(ctx, "INSERT INTO "+quote(t)+" ("+strings.Join(quoteAll(names), ", ")+") VALUES ("+marks+")", args...); err != nil {
				return fmt.Errorf("planstore: apply progress of %s: %w", t, err)
			}
		}
	}
	return nil
}

// progressChanges compares the store's progress with what events fold to and returns one new
// event for every difference, in a stable order, without an id or time (see stampEvents): a progress column whose
// value differs from its newest event (or from its default, with no event); a ProgressTables row
// that is new (rowField with its columns), gone while its ticket still exists (rowField, null),
// or has a changed column. Rows whose ticket is gone (a deleted ticket takes its sessions) get no
// event, so another branch that still has the ticket keeps them.
func progressChanges(ctx context.Context, q querier, events []Event) ([]Event, error) {
	f := fold(events)
	defaults, err := progressDefaults(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []Event
	for _, k := range progressKinds() {
		vals := defaults[k.Table]
		if len(vals) == 0 {
			continue
		}
		cols := make([]string, 0, len(vals))
		for c := range vals {
			cols = append(cols, c)
		}
		sort.Strings(cols)
		rows, err := readAll(ctx, q, k.Table, k.Key, cols)
		if err != nil {
			return nil, err
		}
		sort.Slice(rows, func(i, j int) bool {
			return keyText(k.Key, rowKey(k.Key, rows[i].key)) < keyText(k.Key, rowKey(k.Key, rows[j].key))
		})
		for _, r := range rows {
			key := rowKey(k.Key, r.key)
			ff, hasEvents := f.fields[k.Table][keyText(k.Key, key)]
			for i, c := range cols {
				want, ok := ff.values[c]
				if !hasEvents || !ok {
					want = vals[c]
				}
				if got := normalizeValue(r.vals[i]); !sameValue(got, want) {
					out = append(out, Event{Table: k.Table, Key: key, Field: c, Value: got})
				}
			}
		}
	}
	for _, t := range ProgressTables {
		cols, err := tableColumns(ctx, q, t)
		if err != nil {
			return nil, fmt.Errorf("planstore: read %s: %w", t, err)
		}
		if len(cols) == 0 {
			continue
		}
		var other []string
		for _, c := range cols {
			if !slices.Contains(sessionKey, c) {
				other = append(other, c)
			}
		}
		rows, err := readAll(ctx, q, t, sessionKey, other)
		if err != nil {
			return nil, err
		}
		actual := map[string]foldedRow{}
		for _, r := range rows {
			key := rowKey(sessionKey, r.key)
			vals := map[string]any{}
			for i, c := range other {
				vals[c] = normalizeValue(r.vals[i])
			}
			actual[keyText(sessionKey, key)] = foldedRow{key: key, cols: vals}
		}
		keys := map[string]bool{}
		for kt := range actual {
			keys[kt] = true
		}
		for kt := range f.sessions {
			keys[kt] = true
		}
		sorted := make([]string, 0, len(keys))
		for kt := range keys {
			sorted = append(sorted, kt)
		}
		sort.Strings(sorted)
		for _, kt := range sorted {
			got, isNow := actual[kt]
			want, was := f.sessions[kt]
			switch {
			case isNow && !was:
				row := map[string]any{}
				for c, v := range got.cols {
					row[c] = v
				}
				out = append(out, Event{Table: t, Key: got.key, Field: rowField, Value: row})
			case !isNow && was:
				var has bool
				if err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM tickets WHERE id = ?)", want.key["ticket_id"]).Scan(&has); err != nil {
					return nil, fmt.Errorf("planstore: read %s: %w", t, err)
				}
				if has {
					out = append(out, Event{Table: t, Key: want.key, Field: rowField, Value: nil})
				}
			case isNow && was:
				for _, c := range other {
					wv, ok := want.cols[c]
					if !ok {
						wv = nil
					}
					if !sameValue(got.cols[c], wv) {
						out = append(out, Event{Table: t, Key: got.key, Field: c, Value: got.cols[c]})
					}
				}
				for c := range want.cols {
					if !slices.Contains(other, c) {
						return nil, fmt.Errorf("planstore: a progress event sets %s.%s, which the store does not have", t, c)
					}
				}
			}
		}
	}
	return out, nil
}

// stampEvents gives new events their ids, in order, and the time now. Every id sorts after floor,
// the newest event id known (see newestEventID), so a new event wins the fold even when events
// pulled from another machine carry ids ahead of this clock.
func stampEvents(events []Event, now time.Time, floor string) error {
	stamp := now.UTC().Format("2006-01-02T15:04:05.000Z")
	for i := range events {
		id, err := ids.textAfter(floor)
		if err != nil {
			return err
		}
		events[i].ID, events[i].Time = id, stamp
		floor = id
	}
	return nil
}

// newestEventID is the greatest id among the events of the sets, keyed by id ("" for none).
func newestEventID(sets ...map[string][]byte) string {
	newest := ""
	for _, set := range sets {
		for id := range set {
			if id > newest {
				newest = id
			}
		}
	}
	return newest
}

// rowKey maps key columns to the scanned key values.
func rowKey(cols []string, vals []any) map[string]any {
	key := make(map[string]any, len(cols))
	for i, c := range cols {
		key[c] = normalizeValue(vals[i])
	}
	return key
}

// addEvents encodes new events and inserts them into the engine; it returns their files by
// relative path.
func addEvents(ctx context.Context, q querier, events []Event) (map[string][]byte, error) {
	files := map[string][]byte{}
	if len(events) == 0 {
		return files, nil
	}
	if err := ensureEventsTable(ctx, q); err != nil {
		return nil, err
	}
	for _, e := range events {
		data, err := encodeEvent(e)
		if err != nil {
			return nil, err
		}
		// A duplicate id fails the primary key: an existing event is never replaced here.
		if _, err := q.ExecContext(ctx, "INSERT INTO "+eventsTable+" (id, body) VALUES (?, ?)", e.ID, string(data)); err != nil {
			return nil, fmt.Errorf("planstore: add event %s: %w", e.ID, err)
		}
		files[eventRel(e.ID)] = data
	}
	return files, nil
}

// renderProgress renders the store's progress for the knowledge hash: one entry per row of each
// progress Kind (its progress columns) and per ProgressTables row (every column), keyed under
// "progress/", which no record path uses.
func renderProgress(ctx context.Context, q querier) (map[string][]byte, error) {
	out := map[string][]byte{}
	add := func(name string, obj map[string]any) error {
		b, err := json.Marshal(obj)
		if err != nil {
			return fmt.Errorf("planstore: render progress %s: %w", name, err)
		}
		out["progress/"+name] = b
		return nil
	}
	for _, k := range progressKinds() {
		have, err := tableColumns(ctx, q, k.Table)
		if err != nil {
			return nil, fmt.Errorf("planstore: render progress of %s: %w", k.Table, err)
		}
		var cols []string
		for _, c := range k.Progress {
			if slices.Contains(have, c) {
				cols = append(cols, c)
			}
		}
		if len(cols) == 0 {
			continue
		}
		rows, err := readAll(ctx, q, k.Table, k.Key, cols)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			name, err := FileName(Kind{Table: k.Table, Key: k.Key}, normalizeAll(r.key))
			if err != nil {
				return nil, err
			}
			obj := map[string]any{}
			for i, c := range cols {
				obj[c] = normalizeValue(r.vals[i])
			}
			if err := add(name, obj); err != nil {
				return nil, err
			}
		}
	}
	for _, t := range ProgressTables {
		cols, err := tableColumns(ctx, q, t)
		if err != nil {
			return nil, fmt.Errorf("planstore: render progress of %s: %w", t, err)
		}
		if len(cols) == 0 {
			continue
		}
		rows, err := readAll(ctx, q, t, nil, cols)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			obj := map[string]any{}
			var key []any
			for i, c := range cols {
				obj[c] = normalizeValue(r.vals[i])
				if slices.Contains(sessionKey, c) {
					key = append(key, normalizeValue(r.vals[i]))
				}
			}
			kb, _ := json.Marshal(key)
			if err := add(t+"/"+string(kb), obj); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func normalizeAll(vals []any) []any {
	out := make([]any, len(vals))
	for i, v := range vals {
		out[i] = normalizeValue(v)
	}
	return out
}

// progressIsDefault reports whether the store holds no progress: every progress column at its
// default and no ProgressTables row.
func progressIsDefault(ctx context.Context, q querier) (bool, error) {
	changes, err := progressChanges(ctx, q, nil)
	if err != nil {
		return false, err
	}
	return len(changes) == 0, nil
}
