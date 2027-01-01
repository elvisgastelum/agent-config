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
	"unicode/utf8"

	"github.com/elvisgastelum/agent-config/internal/items/design"
)

// Kind is one table of the plan store as it is written to the plan directory.
type Kind struct {
	Table    string   // SQLite table; also the directory name under the plan dir
	Legacy   string   // directory a plan written before the design_ rename holds the records in (figma_*); empty for the core tables
	Key      []string // columns that name a row's file, joined by "--": tickets/T1.json, blocks/<blocker>--<blocked>.json
	Mutable  []string // every column that may change after the record is made; an event can set each (see fold.go)
	Progress []string // progress columns, all of them Mutable: kept out of the record files and written as progress events (see events.go)
	Extra    []string // columns the schema does not have: added to the table on demand, and left out of the file when NULL (see extra.go)
	Body     bool     // a record can have a body in Markdown: the column body of Extra, in a file of its own (see body.go)
	Origin   []string // columns that record who made the row, all of them Extra (see Origin)
	File     string   // set only for the singleton plan row: "plan.json" (PlanJSON) at the plan dir root; its key column id is left out of the JSON and is always 1 on import
	Optional bool     // table may be absent from a store (design_*)
	Readable string   // a column that only a plan with readable ids has, left out of the file when NULL (see readable.go)
}

// ProgressTables are whole tables of progress: kept out of the record files and written as
// progress events (see events.go).
var ProgressTables = []string{"ticket_sessions"}

// Kinds lists the exported tables: the core tables, then the design item's tables (Optional). A
// column that is neither in Key nor in Mutable, nor a body, never changes: when the plan was made, and every
// column of a decision, which a new decision replaces instead.
func Kinds() []Kind {
	kinds := []Kind{
		{Table: "plan", Key: []string{"id"}, File: PlanJSON, Body: true, Extra: []string{bodyColumn}, Readable: prefixColumn,
			Mutable: []string{"title", "kind", "request", "outcome", "status", "tracker", "state"}},
		{Table: "facts", Key: []string{"id"}, Readable: createdColumn, Mutable: []string{"topic", "fact", "source"}},
		{Table: "decisions", Key: []string{"id"}, Readable: createdColumn, Origin: originFields[:],
			Extra: append(slices.Clone(originFields[:]), "scope", "supersedes")},
		{Table: "epics", Key: []string{"id"}, Readable: createdColumn, Body: true, Extra: []string{bodyColumn}, Progress: []string{"pr_url", "merged_at"},
			Mutable: []string{"title", "goal", "done_when", "position", "tracker_id", "pr_url", "merged_at"}},
		{Table: "tickets", Key: []string{"id"}, Readable: createdColumn, Body: true, Progress: []string{"status", "pr_url"},
			Mutable: []string{"epic_id", "kind", "title", "outcome", "done_when", "size", "touches", "status", "tracker_id", "pr_url",
				"repo", "assignee", "points", "due_date", "sprint"},
			Extra: []string{"repo", "assignee", "points", "due_date", "sprint", bodyColumn}},
		{Table: "blocks", Key: []string{"blocker", "blocked"}},
		{Table: "findings", Key: []string{"id"}, Readable: createdColumn,
			Mutable: []string{"kind", "lens", "detail", "why", "recommendation", "status", "resolution", "ticket_id"}},
	}
	for _, t := range design.Tables() {
		mutable := slices.DeleteFunc(slices.Clone(t.Columns), func(c string) bool { return slices.Contains(t.Key, c) })
		kinds = append(kinds, Kind{Table: t.Name, Legacy: t.Legacy, Key: t.Key, Mutable: mutable, Optional: true})
	}
	return kinds
}

// KnownTables lists, sorted, every table a plan store may hold: each Kind table and ProgressTables.
func KnownTables() []string {
	var out []string
	for _, k := range Kinds() {
		out = append(out, k.Table)
	}
	out = append(out, ProgressTables...)
	sort.Strings(out)
	return out
}

// FileName is the path of a row's file relative to the plan dir, with forward slashes, such as
// "tickets/T1.json". Every key value is escaped so no value can traverse out of the directory or
// break a Windows name: a byte outside [A-Za-z0-9._-] becomes %XX (uppercase hex), as does a
// trailing '.' and the first character of a Windows device name (CON, NUL, COM1 ...).
func FileName(k Kind, key []any) (string, error) {
	if k.File != "" {
		return k.File, nil
	}
	if len(key) != len(k.Key) {
		return "", fmt.Errorf("planstore: %s takes %d key values, got %d", k.Table, len(k.Key), len(key))
	}
	parts := make([]string, len(key))
	for i, v := range key {
		s, err := keyString(v)
		if err != nil {
			return "", fmt.Errorf("planstore: %s %s: %w", k.Table, k.Key[i], err)
		}
		if s == "" || s == "." || s == ".." {
			return "", fmt.Errorf("planstore: %s %s: the key value %q cannot name a file", k.Table, k.Key[i], s)
		}
		parts[i] = escapePart(s)
	}
	return k.Table + "/" + strings.Join(parts, "--") + ".json", nil
}

func keyString(v any) (string, error) {
	switch x := v.(type) {
	case int64:
		return strconv.FormatInt(x, 10), nil
	case string:
		return x, nil
	case nil:
		return "", errors.New("the key value is null")
	}
	return "", fmt.Errorf("the key value %v (%T) is neither an integer nor a string", v, v)
}

func escapePart(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	out := b.String()
	if strings.HasSuffix(out, ".") {
		out = out[:len(out)-1] + "%2E"
	}
	if isDeviceName(s) {
		out = fmt.Sprintf("%%%02X", out[0]) + out[1:]
	}
	return out
}

// isDeviceName reports whether Windows would read s as a device (CON, PRN, AUX, NUL, COM0-9,
// LPT0-9): the part before the first '.', compared without case.
func isDeviceName(s string) bool {
	base, _, _ := strings.Cut(s, ".")
	base = strings.ToUpper(base)
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9'
}

func quote(id string) string { return `"` + strings.ReplaceAll(id, `"`, `""`) + `"` }

func quoteAll(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = quote(id)
	}
	return out
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// tableColumns returns the table's columns in order; none means the table does not exist.
func tableColumns(ctx context.Context, q querier, table string) ([]string, error) {
	rows, err := q.QueryContext(ctx, "SELECT name FROM pragma_table_info(?) ORDER BY cid", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

// sourceTable is the table a Kind's rows are read from and its columns. It is the Kind's own table;
// for a store made before the design_ rename that is not migrated yet it is the legacy figma_
// table, so a read never has to write. No columns mean the Kind has no table.
func sourceTable(ctx context.Context, q querier, k Kind) (string, []string, error) {
	cols, err := tableColumns(ctx, q, k.Table)
	if err != nil || len(cols) > 0 || k.Legacy == "" {
		return k.Table, cols, err
	}
	var typ string
	switch err := q.QueryRowContext(ctx, "SELECT type FROM sqlite_master WHERE name = ?", k.Legacy).Scan(&typ); {
	case errors.Is(err, sql.ErrNoRows):
		return k.Table, nil, nil
	case err != nil:
		return k.Table, nil, err
	case typ != "table":
		return k.Table, nil, nil
	}
	cols, err = tableColumns(ctx, q, k.Legacy)
	return k.Legacy, cols, err
}

// ExportResult counts what WriteRecordDir did: rows read, files written (changed or new) and files pruned.
type ExportResult struct{ Records, Written, Removed int }

// WriteRecordDir writes every plan row of the store as a record file in dir, one file per row with
// its body file, and removes the *.json files of the Kind directories that the store no longer produces. The store is
// read in one transaction; a file whose bytes are already right is left alone. Progress columns and
// ProgressTables are left out: progress travels as event files in progress/events. It refuses a
// store that holds rows in a table it does not know, and writes nothing then.
func WriteRecordDir(ctx context.Context, db *sql.DB, dir string) (ExportResult, error) {
	var res ExportResult
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return res, fmt.Errorf("planstore: export: begin: %w", err)
	}
	defer tx.Rollback()

	files, n, err := renderRecords(ctx, tx)
	if err != nil {
		return res, err
	}
	res.Records = n
	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("planstore: export: commit: %w", err)
	}

	res.Written, res.Removed, err = writeRecordFiles(dir, files)
	return res, err
}

// writeRecordFiles writes the files under dir (each only when its bytes changed) and prunes the
// *.json files of the Kind directories that files no longer holds.
func writeRecordFiles(dir string, files map[string][]byte) (written, removed int, err error) {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		wrote, err := writeIfChanged(filepath.Join(dir, filepath.FromSlash(name)), files[name])
		if err != nil {
			return written, removed, err
		}
		if wrote {
			written++
		}
	}
	for _, k := range Kinds() {
		if k.File != "" {
			continue
		}
		n, err := prune(dir, k.Table, files)
		if err != nil {
			return written, removed, err
		}
		removed += n
		if k.Legacy != "" {
			n, err := prune(dir, k.Legacy, nil)
			if err != nil {
				return written, removed, err
			}
			removed += n
		}
	}
	return written, removed, nil
}

// renderRecords is the in-memory part of WriteRecordDir: it refuses a store that holds rows in unknown
// tables, then encodes every row of every Kind, and its body, into files keyed by relative path
// (forward slashes). It returns the files and the record count.
func renderRecords(ctx context.Context, q querier) (map[string][]byte, int, error) {
	if err := refuseUnknown(ctx, q); err != nil {
		return nil, 0, err
	}
	files := map[string][]byte{}
	total := 0
	for _, k := range Kinds() {
		src, cols, err := sourceTable(ctx, q, k)
		if err != nil {
			return nil, 0, fmt.Errorf("planstore: export %s: %w", k.Table, err)
		}
		if len(cols) == 0 {
			if k.Optional {
				continue
			}
			return nil, 0, fmt.Errorf("planstore: export: the store has no %s table", k.Table)
		}
		n, err := exportKind(ctx, q, k, src, cols, files)
		if err != nil {
			return nil, 0, err
		}
		if k.File != "" && n == 0 {
			return nil, 0, fmt.Errorf("planstore: export: the store has no plan row")
		}
		total += n
	}
	return files, total, nil
}

func refuseUnknown(ctx context.Context, tx querier) error {
	rows, err := tx.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		return fmt.Errorf("planstore: export: list tables: %w", err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return fmt.Errorf("planstore: export: list tables: %w", err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("planstore: export: list tables: %w", err)
	}
	known := KnownTables()
	// A figma_ table of a store not migrated yet is read as the design_ table it becomes.
	legacyRead := map[string]bool{}
	for _, k := range Kinds() {
		if k.Legacy == "" {
			continue
		}
		if src, _, err := sourceTable(ctx, tx, k); err == nil && src == k.Legacy {
			legacyRead[k.Legacy] = true
		}
	}
	var unknown []string
	for _, name := range tables {
		if _, found := slices.BinarySearch(known, name); found || legacyRead[name] || name == cacheMetaTable || name == eventsTable || name == exportMetaTable || name == newerTable {
			continue
		}
		var has bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+quote(name)+")").Scan(&has); err != nil {
			return fmt.Errorf("planstore: export: read %s: %w", name, err)
		}
		if has {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("planstore: export: the store holds rows in tables the plan files cannot hold: %s", strings.Join(unknown, ", "))
	}
	return nil
}

// exportKind encodes every row of one table into files and returns the row count.
func exportKind(ctx context.Context, tx querier, k Kind, src string, cols []string, files map[string][]byte) (int, error) {
	for _, c := range k.Key {
		if !slices.Contains(cols, c) {
			return 0, fmt.Errorf("planstore: export: %s has no %s column", k.Table, c)
		}
	}
	query := "SELECT " + strings.Join(quoteAll(cols), ", ") + " FROM " + quote(src)
	if k.File != "" {
		query += " WHERE " + quote(k.Key[0]) + " = 1"
	}
	query += " ORDER BY " + strings.Join(quoteAll(k.Key), ", ")
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return 0, fmt.Errorf("planstore: export %s: %w", k.Table, err)
	}
	defer rows.Close()
	n := 0
	folded := map[string]string{} // lower-case file name -> key text
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return 0, fmt.Errorf("planstore: export %s: %w", k.Table, err)
		}
		obj := map[string]any{}
		byName := map[string]any{}
		for i, c := range cols {
			byName[c] = vals[i]
			if k.Body && c == bodyColumn {
				continue
			}
			if slices.Contains(k.Progress, c) || (k.File != "" && slices.Contains(k.Key, c)) ||
				(vals[i] == nil && k.extra(c)) {
				continue
			}
			v, err := jsonValue(vals[i])
			if err != nil {
				return 0, fmt.Errorf("planstore: export %s.%s: %w", k.Table, c, err)
			}
			obj[c] = v
		}
		key := make([]any, len(k.Key))
		for i, c := range k.Key {
			key[i] = byName[c]
		}
		name, err := FileName(k, key)
		if err != nil {
			return 0, err
		}
		if _, dup := files[name]; dup {
			return 0, fmt.Errorf("planstore: export: two %s rows map to the file %s", k.Table, name)
		}
		keyText := make([]string, len(key))
		for i, v := range key {
			keyText[i], _ = keyString(v)
		}
		id := strings.Join(keyText, ", ")
		if other, dup := folded[strings.ToLower(name)]; dup {
			return 0, fmt.Errorf("planstore: export: %s ids %s and %s differ only in letter case, so their files collide on Windows and macOS", k.Table, other, id)
		}
		folded[strings.ToLower(name)] = id
		if files[name], err = encodeRecord(obj); err != nil {
			return 0, fmt.Errorf("planstore: export %s: %w", name, err)
		}
		if k.Body {
			switch text := byName[bodyColumn].(type) {
			case nil:
			case string:
				files[bodyFile(name)] = []byte(text)
			case []byte:
				files[bodyFile(name)] = text
			default:
				files[bodyFile(name)] = []byte(fmt.Sprint(text))
			}
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("planstore: export %s: %w", k.Table, err)
	}
	return n, nil
}

func jsonValue(v any) (any, error) {
	switch x := v.(type) {
	case nil, int64, string:
		return x, nil
	case []byte:
		if !utf8.Valid(x) {
			return nil, errors.New("a blob that is not valid UTF-8 cannot be written as JSON")
		}
		return string(x), nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, fmt.Errorf("the number %v is not finite", x)
		}
		return x, nil
	}
	return nil, fmt.Errorf("the value %v (%T) cannot be written as JSON", v, v)
}

// writeIfChanged writes data to path through a temp file and a rename, and reports whether it wrote.
func writeIfChanged(path string, data []byte) (bool, error) {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return false, nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, fmt.Errorf("planstore: create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return false, fmt.Errorf("planstore: write %s: %w", path, err)
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp.Name(), 0o644)); err != nil {
		os.Remove(tmp.Name())
		return false, fmt.Errorf("planstore: write %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return false, fmt.Errorf("planstore: write %s: %w", path, err)
	}
	return true, nil
}

// prune removes the *.json files of dir/table that keep does not hold, and the directory when it
// ends up empty. It returns how many files it removed.
func prune(dir, table string, keep map[string][]byte) (int, error) {
	sub := filepath.Join(dir, table)
	entries, err := os.ReadDir(sub)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("planstore: read %s: %w", sub, err)
	}
	removed, left := 0, 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			left++
			continue
		}
		if _, ok := keep[table+"/"+e.Name()]; ok {
			left++
			continue
		}
		if err := os.Remove(filepath.Join(sub, e.Name())); err != nil {
			return removed, fmt.Errorf("planstore: remove %s: %w", filepath.Join(sub, e.Name()), err)
		}
		removed++
	}
	if left == 0 {
		if err := os.Remove(sub); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, fmt.Errorf("planstore: remove %s: %w", sub, err)
		}
	}
	return removed, nil
}

// ImportResult counts the rows LoadRecordDir wrote and lists the dangling references it left out.
type ImportResult struct {
	Records  int
	SetAside []SetAside
}

type record struct {
	kind Kind
	path string // relative, forward slashes
	vals map[string]any
	body *string // the text of its body file; nil without one
	// asideBodies: its body file when that cannot be a body, and on the plan's own record also every
	// body file that has no record.
	asideBodies []SetAside
}

// LoadRecordDir replaces the store's plan rows with the record files in dir, all or nothing. Every file is
// read and checked first; then one transaction deletes the rows of every Kind table and of
// ProgressTables, inserts the files' rows and puts back the progress of the rows that
// still exist (and the ProgressTables rows whose ticket still exists). A dangling reference is set
// aside and reported in the result. Events are not read.
func LoadRecordDir(ctx context.Context, dir string, db *sql.DB) (ImportResult, error) {
	var res ImportResult
	recs, err := readRecords(dir)
	if err != nil {
		return res, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return res, fmt.Errorf("planstore: import: begin: %w", err)
	}
	defer tx.Rollback()
	columns := map[string][]string{}
	for _, k := range progressKinds() {
		if columns[k.Table], err = tableColumns(ctx, tx, k.Table); err != nil {
			return res, fmt.Errorf("planstore: import %s: %w", k.Table, err)
		}
	}
	snap, err := snapshotProgress(ctx, tx, columns)
	if err != nil {
		return res, err
	}
	res, err = importRecords(ctx, tx, recs, fold(nil))
	if err != nil {
		return res, err
	}
	if err := restoreProgress(ctx, tx, snap); err != nil {
		return res, err
	}
	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("planstore: import: commit: %w", err)
	}
	return res, nil
}

// readRecords reads and checks every file LoadRecordDir reads, before any database work.
func readRecords(dir string) ([]record, error) {
	files, err := recordFiles(dir)
	if err != nil {
		return nil, err
	}
	return parseRecords(files)
}

// parseRecords decodes and checks record files keyed by relative path (plan.json and the *.json
// files of each Kind's directory), in Kind order and then by path, and gives them their bodies.
func parseRecords(files map[string][]byte) ([]record, error) {
	var recs []record
	for _, k := range Kinds() {
		var paths []string
		if k.File != "" {
			if _, ok := files[k.File]; !ok {
				return nil, fmt.Errorf("planstore: import: no %s", k.File)
			}
			paths = []string{k.File}
		} else {
			for p := range files {
				if strings.HasPrefix(p, k.Table+"/") && !isBody(p) && !strings.Contains(p[len(k.Table)+1:], "/") {
					paths = append(paths, p)
				}
			}
			sort.Strings(paths)
		}
		seen := map[string]string{} // key text -> path
		for _, p := range paths {
			vals, err := decodeRecord(files[p], p)
			if err != nil {
				return nil, err
			}
			if _, ok := vals[bodyColumn]; ok && k.Body {
				return nil, fmt.Errorf("planstore: import %s: the body of a record goes in %s, not in its JSON file", p, bodyFile(p))
			}
			var texts []string
			for _, c := range k.Key {
				if k.File != "" {
					break // the plan row's id is always 1
				}
				v, ok := vals[c]
				if !ok || v == nil {
					return nil, fmt.Errorf("planstore: import %s: the key column %s is missing or null", p, c)
				}
				s, err := keyString(v)
				if err != nil {
					return nil, fmt.Errorf("planstore: import %s: %s: %w", p, c, err)
				}
				texts = append(texts, s)
			}
			if k.File != "" {
				delete(vals, k.Key[0])
				vals[k.Key[0]] = int64(1)
			} else {
				id := strings.Join(texts, "\x00")
				if other, dup := seen[id]; dup {
					return nil, fmt.Errorf("planstore: import: %s and %s both hold %s %s %s", other, p, k.Table, strings.Join(k.Key, ", "), strings.Join(texts, ", "))
				}
				seen[id] = p
			}
			recs = append(recs, record{kind: k, path: p, vals: vals})
		}
	}
	attachBodies(recs, files)
	return recs, nil
}

// importRecords replaces the store's rows with recs and the fields and deletions of f over them,
// inside the caller's transaction, which it neither begins nor commits, and leaves PRAGMA
// defer_foreign_keys off again. The ProgressTables rows are cleared; f.sessions is not applied
// (see loadRecords).
func importRecords(ctx context.Context, tx querier, recs []record, f folded) (ImportResult, error) {
	var res ImportResult
	if _, err := tx.ExecContext(ctx, "PRAGMA defer_foreign_keys = ON"); err != nil {
		return res, fmt.Errorf("planstore: import: %w", err)
	}

	// A store that still holds the figma_ tables is migrated before anything creates the design_
	// tables, or the copy would collide with their rows.
	if _, err := design.MigrateTx(ctx, tx); err != nil {
		return res, fmt.Errorf("planstore: import: %w", err)
	}

	readable := slices.ContainsFunc(recs, func(r record) bool { return r.kind.File != "" && r.vals[prefixColumn] != nil })
	if err := setReadable(ctx, tx, readable); err != nil {
		return res, err
	}

	columns := map[string][]string{}
	for _, k := range Kinds() {
		cols, err := tableColumns(ctx, tx, k.Table)
		if err != nil {
			return res, fmt.Errorf("planstore: import %s: %w", k.Table, err)
		}
		if len(cols) == 0 && k.Optional && designHasFiles(recs, k) {
			if _, err := tx.ExecContext(ctx, design.Schema()); err != nil {
				return res, fmt.Errorf("planstore: import: design schema: %w", err)
			}
			if cols, err = tableColumns(ctx, tx, k.Table); err != nil {
				return res, fmt.Errorf("planstore: import %s: %w", k.Table, err)
			}
		}
		if len(cols) == 0 && !k.Optional {
			return res, fmt.Errorf("planstore: import: the store has no %s table", k.Table)
		}
		if needsExtra(recs, f, k) {
			if _, err := ensureExtra(ctx, tx, func(o Kind) bool { return o.Table == k.Table }); err != nil {
				return res, err
			}
			if cols, err = tableColumns(ctx, tx, k.Table); err != nil {
				return res, fmt.Errorf("planstore: import %s: %w", k.Table, err)
			}
		}
		columns[k.Table] = cols
	}
	for _, r := range recs {
		for c := range r.vals {
			if !slices.Contains(columns[r.kind.Table], c) {
				if c == r.kind.Readable {
					letters, _, _ := strings.Cut(fmt.Sprint(r.vals[idColumn]), "-")
					return res, fmt.Errorf("planstore: import %s: the record has a readable id, but %s has lost the letters of the plan: put the line \"%s\": %q back in it", r.path, PlanJSON, prefixColumn, letters)
				}
				return res, fmt.Errorf("planstore: import %s: %q is not a column of %s", r.path, c, r.kind.Table)
			}
		}
	}

	for _, k := range Kinds() {
		if len(columns[k.Table]) == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+quote(k.Table)); err != nil {
			return res, fmt.Errorf("planstore: import: clear %s: %w", k.Table, err)
		}
	}
	for _, t := range ProgressTables {
		cols, err := tableColumns(ctx, tx, t)
		if err != nil {
			return res, fmt.Errorf("planstore: import: read %s: %w", t, err)
		}
		if len(cols) == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+quote(t)); err != nil {
			return res, fmt.Errorf("planstore: import: clear %s: %w", t, err)
		}
	}

	var bodies []SetAside
	for _, r := range recs {
		bodies = append(bodies, r.asideBodies...)
	}
	recs, held, err := foldRecords(ctx, tx, recs, f)
	if err != nil {
		return res, err
	}
	recs, aside, err := setAsideDangling(ctx, tx, recs, f)
	if err != nil {
		return res, err
	}
	res.SetAside = slices.Concat(held, aside, bodies)
	raw := func(v any) string { return fmt.Sprint(v) } // String cuts long values, which could tie
	sort.SliceStable(res.SetAside, func(i, j int) bool { return res.SetAside[i].text(raw) < res.SetAside[j].text(raw) })
	if readable {
		sortByCreation(recs)
	}
	for _, r := range recs {
		if err := insertRecord(ctx, tx, r); err != nil {
			return res, err
		}
		res.Records++
	}

	if err := dropUnusedExtra(ctx, tx); err != nil {
		return res, err
	}

	// Every dangling reference was set aside, so this only guards against a mistake there.
	if err := checkForeignKeys(ctx, tx); err != nil {
		return res, err
	}
	if _, err := tx.ExecContext(ctx, "PRAGMA defer_foreign_keys = OFF"); err != nil {
		return res, fmt.Errorf("planstore: import: %w", err)
	}
	return res, nil
}

// insertRecord adds one record to its table.
func insertRecord(ctx context.Context, tx querier, r record) error {
	names := make([]string, 0, len(r.vals))
	for c := range r.vals {
		names = append(names, c)
	}
	sort.Strings(names)
	args := make([]any, len(names))
	marks := make([]string, len(names))
	for i, c := range names {
		args[i] = r.vals[c]
		marks[i] = "?"
	}
	if r.body != nil {
		names, args, marks = append(names, bodyColumn), append(args, *r.body), append(marks, "?")
	}
	query := "INSERT INTO " + quote(r.kind.Table) + " (" + strings.Join(quoteAll(names), ", ") + ") VALUES (" + strings.Join(marks, ", ") + ")"
	if len(names) == 0 {
		query = "INSERT INTO " + quote(r.kind.Table) + " DEFAULT VALUES"
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("planstore: import %s: %w", r.path, err)
	}
	return nil
}

// recordFiles returns the raw bytes of exactly the files LoadRecordDir reads: plan.json at the root (a
// missing one is an error), the *.json files of every other Kind's directory (a missing
// directory holds none) and the body files, keyed by relative path with forward slashes. For a body
// file that is not read it holds the reason instead (bodyUnmerged and the like).
func recordFiles(dir string) (map[string][]byte, error) { return recordFilesIn(dir, true) }

// recordFilesIn is recordFiles; with requirePlan false a missing plan.json is left out instead.
func recordFilesIn(dir string, requirePlan bool) (map[string][]byte, error) {
	files, _, err := recordFilesLegacy(dir, requirePlan)
	return files, err
}

// recordFilesLegacy is recordFilesIn that also returns the files of the legacy directories (a plan
// written before the design_ rename), keyed by their own relative path. In files each of them is
// held under its design_ path; a record held under both names must have identical bytes.
func recordFilesLegacy(dir string, requirePlan bool) (files, legacy map[string][]byte, err error) {
	files = map[string][]byte{}
	legacy = map[string][]byte{}
	readDir := func(sub string) ([]string, error) {
		entries, err := os.ReadDir(filepath.Join(dir, sub))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("planstore: read %s: %w", sub, err)
		}
		var paths []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
				paths = append(paths, sub+"/"+e.Name())
			}
		}
		return paths, nil
	}
	read := func(p string) ([]byte, error) {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil {
			return nil, fmt.Errorf("planstore: read %s: %w", p, err)
		}
		return data, nil
	}
	for _, k := range Kinds() {
		var paths []string
		if k.File != "" {
			if !requirePlan {
				if ok, err := isRegular(filepath.Join(dir, k.File)); err != nil {
					return nil, nil, err
				} else if !ok {
					continue
				}
			}
			paths = []string{k.File}
		} else if paths, err = readDir(k.Table); err != nil {
			return nil, nil, err
		}
		for _, p := range paths {
			data, err := read(p)
			if err != nil {
				return nil, nil, err
			}
			files[p] = data
		}
		if k.Legacy == "" {
			continue
		}
		old, err := readDir(k.Legacy)
		if err != nil {
			return nil, nil, err
		}
		for _, p := range old {
			data, err := read(p)
			if err != nil {
				return nil, nil, err
			}
			legacy[p] = data
			target := k.Table + p[len(k.Legacy):]
			if have, ok := files[target]; ok && !bytes.Equal(have, data) {
				return nil, nil, fmt.Errorf("planstore: import: %s and %s hold the same record with different contents; keep one", p, target)
			}
			files[target] = data
		}
	}
	if err := addBodyFiles(dir, files); err != nil {
		return nil, nil, err
	}
	return files, legacy, nil
}

func designHasFiles(recs []record, k Kind) bool {
	for _, r := range recs {
		if r.kind.Table == k.Table {
			return true
		}
	}
	return false
}

// decodeRecord decodes one file: exactly one JSON object whose values are scalars.
func decodeRecord(data []byte, rel string) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("planstore: import %s: %w", rel, err)
	}
	if raw == nil {
		return nil, fmt.Errorf("planstore: import %s: the file is not a JSON object", rel)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("planstore: import %s: the file holds more than one JSON value", rel)
	}
	out := make(map[string]any, len(raw))
	for c, v := range raw {
		switch x := v.(type) {
		case nil, string:
			out[c] = x
		case json.Number:
			if i, err := strconv.ParseInt(string(x), 10, 64); err == nil {
				out[c] = i
			} else if f, err := strconv.ParseFloat(string(x), 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
				out[c] = f
			} else {
				return nil, fmt.Errorf("planstore: import %s: %s: the number %s is not valid", rel, c, x)
			}
		default:
			return nil, fmt.Errorf("planstore: import %s: %s must be a string, number or null", rel, c)
		}
	}
	return out, nil
}

type progressRow struct {
	key  []any
	vals []any
}

type progressTable struct {
	cols []string // progress columns (Kind) or every column (ProgressTables)
	rows []progressRow
}

type progressSnapshot struct {
	kinds  map[string]progressTable
	tables map[string]progressTable
}

func readAll(ctx context.Context, tx querier, table string, keyCols, cols []string) ([]progressRow, error) {
	sel := append(slices.Clone(keyCols), cols...)
	rows, err := tx.QueryContext(ctx, "SELECT "+strings.Join(quoteAll(sel), ", ")+" FROM "+quote(table))
	if err != nil {
		return nil, fmt.Errorf("planstore: import: read %s: %w", table, err)
	}
	defer rows.Close()
	var out []progressRow
	for rows.Next() {
		vals := make([]any, len(sel))
		ptrs := make([]any, len(sel))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("planstore: import: read %s: %w", table, err)
		}
		out = append(out, progressRow{vals[:len(keyCols)], vals[len(keyCols):]})
	}
	return out, rows.Err()
}

func snapshotProgress(ctx context.Context, tx querier, columns map[string][]string) (progressSnapshot, error) {
	snap := progressSnapshot{kinds: map[string]progressTable{}, tables: map[string]progressTable{}}
	for _, k := range Kinds() {
		if len(k.Progress) == 0 || len(columns[k.Table]) == 0 {
			continue
		}
		var cols []string
		for _, c := range k.Progress {
			if slices.Contains(columns[k.Table], c) {
				cols = append(cols, c)
			}
		}
		rows, err := readAll(ctx, tx, k.Table, k.Key, cols)
		if err != nil {
			return snap, err
		}
		snap.kinds[k.Table] = progressTable{cols, rows}
	}
	for _, t := range ProgressTables {
		cols, err := tableColumns(ctx, tx, t)
		if err != nil {
			return snap, fmt.Errorf("planstore: import: read %s: %w", t, err)
		}
		if len(cols) == 0 {
			continue
		}
		rows, err := readAll(ctx, tx, t, nil, cols)
		if err != nil {
			return snap, err
		}
		snap.tables[t] = progressTable{cols, rows}
	}
	return snap, nil
}

func restoreProgress(ctx context.Context, tx querier, snap progressSnapshot) error {
	for _, k := range Kinds() {
		pt, ok := snap.kinds[k.Table]
		if !ok || len(pt.cols) == 0 {
			continue
		}
		sets := make([]string, len(pt.cols))
		for i, c := range pt.cols {
			sets[i] = quote(c) + " = ?"
		}
		wheres := make([]string, len(k.Key))
		for i, c := range k.Key {
			wheres[i] = quote(c) + " = ?"
		}
		query := "UPDATE " + quote(k.Table) + " SET " + strings.Join(sets, ", ") + " WHERE " + strings.Join(wheres, " AND ")
		for _, r := range pt.rows {
			if _, err := tx.ExecContext(ctx, query, append(slices.Clone(r.vals), r.key...)...); err != nil {
				return fmt.Errorf("planstore: import: restore progress of %s: %w", k.Table, err)
			}
		}
	}
	for _, t := range ProgressTables {
		pt, ok := snap.tables[t]
		if !ok {
			continue
		}
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(pt.cols)), ", ")
		query := "INSERT OR IGNORE INTO " + quote(t) + " (" + strings.Join(quoteAll(pt.cols), ", ") + ") VALUES (" + marks + ")"
		ticketAt := slices.Index(pt.cols, "ticket_id")
		for _, r := range pt.rows {
			if ticketAt >= 0 {
				var has bool
				if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM tickets WHERE id = ?)", r.vals[ticketAt]).Scan(&has); err != nil {
					return fmt.Errorf("planstore: import: restore progress of %s: %w", t, err)
				}
				if !has {
					continue
				}
			}
			if _, err := tx.ExecContext(ctx, query, r.vals...); err != nil {
				return fmt.Errorf("planstore: import: restore progress of %s: %w", t, err)
			}
		}
	}
	return nil
}

func checkForeignKeys(ctx context.Context, tx querier) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("planstore: import: foreign key check: %w", err)
	}
	defer rows.Close()
	var bad []string
	total := 0
	for rows.Next() {
		var table, parent string
		var rowid, fkid any
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return fmt.Errorf("planstore: import: foreign key check: %w", err)
		}
		total++
		if len(bad) < 5 {
			bad = append(bad, fmt.Sprintf("%s row %v references missing %s", table, rowid, parent))
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("planstore: import: foreign key check: %w", err)
	}
	if total > 0 {
		more := ""
		if total > len(bad) {
			more = fmt.Sprintf(" (and %d more)", total-len(bad))
		}
		return fmt.Errorf("planstore: import: the files hold dangling references: %s%s", strings.Join(bad, "; "), more)
	}
	return nil
}
