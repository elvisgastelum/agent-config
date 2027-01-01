package planstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"modernc.org/sqlite"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/items/design"
	"github.com/elvisgastelum/agent-config/internal/items/loop"
)

// Options configures one Query call. It is empty today; backends add their options here.
type Options struct{}

// Result is what one statement returned: its columns and rows (each value nil, int64, float64
// or string), and for a write whether it ran as one and how many rows it changed.
type Result struct {
	Columns []string
	Rows    [][]any
	Write   bool  // the statement inserted, updated or deleted rows of the plan (and was committed)
	Changes int64 // rows the write changed, as SQLite's changes() counts them
	// SetAside lists the dangling references the plan was read without (JSON plans only).
	SetAside []SetAside
}

// RefusedError means agi run query refuses the statement before or while compiling it: it is not
// one allowed statement, or it would reach outside the plan or weaken its checks.
type RefusedError struct{ Reason string }

func (e *RefusedError) Error() string { return e.Reason }

// Query runs one SQL statement on the plan p. Reads return their rows; INSERT, UPDATE, DELETE
// and REPLACE run in one transaction with foreign keys and CHECK constraints on, an empty
// PRAGMA foreign_key_check before the commit, and a rollback on any error. Statements that
// would reach outside the plan (ATTACH, VACUUM INTO, load_extension, PRAGMA writes) or change
// its schema are refused with a *RefusedError. Each plan format has its own backend: a sqlite
// plan runs on its plan.sqlite, a JSON plan on its cache, which a write then writes back to
// the plan's JSON records.
func Query(ctx context.Context, p Plan, sqlText string, _ Options) (Result, error) {
	ctx, leave, err := p.enter(ctx)
	if err != nil {
		return Result{}, err
	}
	defer leave()
	switch p.Format {
	case FormatSQLite:
		return querySQLite(ctx, p, sqlText)
	case FormatText:
		return queryText(ctx, p, sqlText)
	}
	return Result{}, fmt.Errorf("planstore: plan %s has an unknown format %q", p.ID, p.Format)
}

// querySQLite is the sqlite backend: it never creates a store that does not exist.
func querySQLite(ctx context.Context, p Plan, sqlText string) (Result, error) {
	st, err := parseStatement(sqlText)
	if err != nil {
		return Result{}, err
	}
	info, err := os.Stat(p.DB)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Result{}, fmt.Errorf("no %s for %s at %s", content.PlanDB, p.ID, p.DB)
		}
		return Result{}, err
	}
	if !info.Mode().IsRegular() {
		return Result{}, fmt.Errorf("%s is not a regular file", p.DB)
	}
	db, err := Open(p.DB)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = db.Close() }()
	// A store made before the design_ rename moves to the new tables, after a backup. A store
	// in a read-only place is read as it is: the migration would need to write the backup and
	// the store.
	if !storeWritable(p.DB) {
		st.readOnly = true
		res, err := runStatement(ctx, db, st, nil)
		if err != nil && strings.Contains(err.Error(), "no such table: design_") {
			return Result{}, fmt.Errorf("%s still has the pre-rename figma_* tables and is in a read-only location, so it was not migrated: copy it somewhere writable or run `agi run query` where it can be written, which backs it up to %s%s and migrates it; the figma_* names still work for reads: %w", p.DB, p.DB, design.BackupSuffix, err)
		}
		return res, err
	}
	if _, err := design.Migrate(ctx, db, p.DB); err != nil {
		return Result{}, err
	}
	return runStatement(ctx, db, st, nil)
}

// storeWritable reports whether a migration could write the store and its backup: the file opens
// for writing and a temp file can be made and removed beside it. It probes, because mode bits
// miss read-only mounts and ACLs.
func storeWritable(path string) bool {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	probe, err := os.CreateTemp(filepath.Dir(path), ".agi-write-probe-*")
	if err != nil {
		return false
	}
	_ = probe.Close()
	return os.Remove(probe.Name()) == nil
}

// queryDB parses and runs one statement on an open store; tests call it directly.
func queryDB(ctx context.Context, db *sql.DB, sqlText string) (Result, error) {
	st, err := parseStatement(sqlText)
	if err != nil {
		return Result{}, err
	}
	return runStatement(ctx, db, st, nil)
}

// txHooks are a backend's steps inside the statement's transaction.
type txHooks interface {
	// prepare runs after BEGIN, before the statement, with the authorizer inactive. dirty means
	// it changed the store, so the transaction commits even when the statement only reads.
	prepare(ctx context.Context, tx *sql.Tx) (dirty bool, err error)
	// finish runs after a write passed the foreign key check, instead of the plain commit; it
	// must call commit exactly once as its last store step, and on any error leave the files
	// as they were (the caller rolls back when commit was not called or failed).
	finish(ctx context.Context, tx *sql.Tx, commit func() error) error
}

// runStatement upgrades an older store (its own transaction; the upgrade only adds columns and
// tables, so it stays even when the statement then fails), then runs st on one connection
// under the authorizer.
func runStatement(ctx context.Context, db *sql.DB, st statement, hooks txHooks) (res Result, err error) {
	if err := upgrade(ctx, db); err != nil {
		return Result{}, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("planstore: connect: %w", err)
	}
	defer func() { _ = conn.Close() }()
	var fk int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		return Result{}, fmt.Errorf("planstore: foreign keys: %w", err)
	}
	if fk != 1 {
		return Result{}, errors.New("planstore: foreign keys are off on the plan store connection")
	}
	g := &guard{}
	if err := setAuthorizer(conn, g.authorize); err != nil {
		return Result{}, err
	}
	// Take the authorizer off before the connection goes back to the pool.
	defer func() {
		if rerr := setAuthorizer(conn, nil); rerr != nil && err == nil {
			err = rerr
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, fmt.Errorf("planstore: begin: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	dirty := false
	if hooks != nil {
		if dirty, err = hooks.prepare(ctx, tx); err != nil {
			return Result{}, err
		}
	}
	commit := func() error {
		cerr := tx.Commit()
		committed = true // a failed commit ends the transaction too
		if cerr != nil {
			return fmt.Errorf("planstore: commit: %w", cerr)
		}
		return nil
	}

	text := st.text
	toks, _, err := tokenize(text)
	if err != nil {
		return Result{}, err
	}
	extra, err := ensureExtra(ctx, tx, func(k Kind) bool { return !st.readOnly && namesExtra(k, toks) })
	if err != nil {
		return Result{}, err
	}
	prefix, err := storePrefix(ctx, tx)
	if err != nil {
		return Result{}, err
	}
	g.readable = prefix != ""
	var loops []string
	if g.readable && !st.readOnly {
		if loops, err = decisionLoops(ctx, tx); err != nil {
			return Result{}, err
		}
	}
	var insert *readableInsert
	if g.readable && st.inserts() {
		files, _ := hooks.(*textBackend)
		if insert, err = startReadable(ctx, tx, prefix, files); err != nil {
			return Result{}, err
		}
	}
	if st.inserts() {
		// New rows get collision-free ids here, so both backends assign them alike.
		if text, err = withNewIDs(ctx, tx, text, prefix); err != nil {
			return Result{}, err
		}
	}
	g.active.Store(true)
	res, err = collect(ctx, tx, text)
	g.active.Store(false)
	if err != nil {
		if reason := g.reason(); reason != "" {
			return Result{}, &RefusedError{Reason: reason}
		}
		// SQLite itself rejects writes to sqlite_master and sqlite_schema before the
		// authorizer sees them; they are refusals all the same.
		if schemaWrite.MatchString(err.Error()) {
			return Result{}, &RefusedError{Reason: err.Error() + ": agi run query reads and changes only the plan's own rows"}
		}
		return Result{}, err
	}
	// EXPLAIN compiles a write without running it; reads change nothing. Both roll back, unless
	// the backend's prepare changed the store.
	if !g.wrote.Load() || st.explain {
		if dirty {
			if extra {
				if err := dropUnusedExtra(ctx, tx); err != nil {
					return Result{}, err
				}
			}
			if err := commit(); err != nil {
				return Result{}, err
			}
		}
		return res, nil
	}
	if err := tx.QueryRowContext(ctx, "SELECT changes()").Scan(&res.Changes); err != nil {
		return Result{}, fmt.Errorf("planstore: changes: %w", err)
	}
	if g.readable {
		if err := checkReadable(ctx, tx, prefix, loops); err != nil {
			return Result{}, err
		}
	}
	if insert != nil {
		if err := insert.finish(ctx, tx); err != nil {
			return Result{}, err
		}
	}
	if err := foreignKeyCheck(ctx, tx); err != nil {
		return Result{}, err
	}
	if hooks != nil {
		if err := hooks.finish(ctx, tx, commit); err != nil {
			return Result{}, err
		}
	} else {
		if err := dropUnusedExtra(ctx, tx); err != nil {
			return Result{}, err
		}
		if err := commit(); err != nil {
			return Result{}, err
		}
	}
	res.Write = true
	return res, nil
}

// schemaWrite matches the whole driver error for a write to SQLite's schema tables, so user
// text quoted in another error (no such column: ...) cannot match.
var schemaWrite = regexp.MustCompile(`^SQL logic error: table sqlite_\w+ may not be modified \(1\)$`)

// upgrade runs Apply only when the store misses a column or table of loop.StoreMigration or the
// plan's state column, so a read of an up-to-date store takes no write lock.
func upgrade(ctx context.Context, db *sql.DB) error {
	m := loop.StoreMigration
	for _, check := range []string{
		m.Check, m.EpicsCheck, m.EpicsMergedCheck, planStateCheck,
		"SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = '" + loop.SessionsTable + "';",
	} {
		var one int
		err := db.QueryRowContext(ctx, check).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			if err := Apply(ctx, db); err != nil {
				return fmt.Errorf("planstore: upgrade the store: %w", err)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("planstore: upgrade check: %w", err)
		}
	}
	return nil
}

// setAuthorizer installs fn (nil removes it) on the physical connection behind conn.
func setAuthorizer(conn *sql.Conn, fn sqlite.AuthorizerFn) error {
	return conn.Raw(func(dc any) error {
		r, ok := dc.(sqlite.AuthorizerRegisterer)
		if !ok {
			return errors.New("planstore: the sqlite driver has no authorizer")
		}
		if err := r.RegisterAuthorizer(fn); err != nil {
			return fmt.Errorf("planstore: authorizer: %w", err)
		}
		return nil
	})
}

// collect runs the statement and reads every row it returns.
func collect(ctx context.Context, tx *sql.Tx, text string) (Result, error) {
	rows, err := tx.QueryContext(ctx, text)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return Result{}, err
	}
	res := Result{Columns: cols, Rows: [][]any{}}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return Result{}, err
		}
		for i, v := range vals {
			n, err := normalize(cols[i], v)
			if err != nil {
				return Result{}, err
			}
			vals[i] = n
		}
		res.Rows = append(res.Rows, vals)
	}
	if err := rows.Err(); err != nil {
		return Result{}, err
	}
	return res, rows.Close()
}

// normalize turns a driver value into nil, int64, float64 or string. BLOBs are refused: the
// plan store holds none, and printing raw bytes as text would hide what they are.
func normalize(col string, v any) (any, error) {
	switch v := v.(type) {
	case nil, int64, float64, string:
		return v, nil
	case bool:
		if v {
			return int64(1), nil
		}
		return int64(0), nil
	case []byte:
		return nil, &RefusedError{Reason: fmt.Sprintf("column %q is a BLOB; agi run query prints only text, numbers and NULL (select hex(...) instead)", col)}
	case time.Time:
		return v.Format("2006-01-02 15:04:05.999999999-07:00"), nil
	}
	return fmt.Sprint(v), nil
}

// foreignKeyCheck fails when PRAGMA foreign_key_check reports any row.
func foreignKeyCheck(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("planstore: foreign key check: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var problems []string
	for rows.Next() {
		var table, parent string
		var rowid sql.NullInt64
		var fkid int64
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return fmt.Errorf("planstore: foreign key check: %w", err)
		}
		row := "a row"
		if rowid.Valid {
			row = fmt.Sprintf("rowid %d", rowid.Int64)
		}
		problems = append(problems, fmt.Sprintf("%s %s references a missing %s", table, row, parent))
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("planstore: foreign key check: %w", err)
	}
	if len(problems) > 0 {
		return fmt.Errorf("foreign key check failed, nothing written: %s", strings.Join(problems, "; "))
	}
	return nil
}

// guard is the authorizer of one query: while active it allows reads of the main database,
// writes to its plan tables and the read-only pragmas, and denies everything else.
type guard struct {
	active atomic.Bool
	wrote  atomic.Bool
	denied atomic.Value // string: the first denied operation
	// readable: the plan has readable ids, and what agi sets in it is not for a statement to change.
	readable bool
}

func (g *guard) reason() string {
	s, _ := g.denied.Load().(string)
	return s
}

func (g *guard) deny(what string) sqlite.AuthorizerReturnCode {
	g.denied.CompareAndSwap(nil, what+" is refused: agi run query reads and changes only the plan's own rows")
	return sqlite.AuthorizerDeny
}

// authorize is the sqlite authorizer callback. Outside the user's statement (BEGIN, COMMIT,
// the foreign key check) it allows everything.
func (g *guard) authorize(action sqlite.AuthorizerActionCode, arg1, arg2, dbName, _ string) sqlite.AuthorizerReturnCode {
	if !g.active.Load() {
		return sqlite.AuthorizerOK
	}
	switch action {
	case sqlite.AuthSelect, sqlite.AuthRecursive, sqlite.AuthRead:
		// Reads are free: ATTACH and CREATE TEMP are denied, so only the plan's own tables
		// exist to read. (SQLite passes no database name for a count(*) or rowid read.)
		return sqlite.AuthorizerOK
	case sqlite.AuthFunction:
		name := strings.ToLower(arg2)
		if deniedFunctions[name] {
			return g.deny(name + "()")
		}
		return sqlite.AuthorizerOK
	case sqlite.AuthInsert, sqlite.AuthUpdate, sqlite.AuthDelete:
		if dbName != "main" {
			return g.deny("writing to the database " + dbName)
		}
		if strings.HasPrefix(strings.ToLower(arg1), "sqlite_") || strings.EqualFold(arg1, newerTable) {
			return g.deny("writing to " + arg1)
		}
		if strings.EqualFold(arg1, cacheMetaTable) {
			g.denied.CompareAndSwap(nil, "writing to "+cacheMetaTable+" is refused: it holds the cache's record hashes")
			return sqlite.AuthorizerDeny
		}
		if strings.EqualFold(arg1, eventsTable) {
			g.denied.CompareAndSwap(nil, "writing to "+eventsTable+" is refused: it holds the plan's progress events, which agi writes when progress changes")
			return sqlite.AuthorizerDeny
		}
		if k, _ := kindOf(strings.ToLower(arg1)); g.readable && action == sqlite.AuthUpdate && k.Readable != "" && slices.Contains([]string{idColumn, k.Readable}, strings.ToLower(arg2)) {
			g.denied.CompareAndSwap(nil, "changing "+k.Table+"."+strings.ToLower(arg2)+" is refused: agi sets it once, when it makes the record")
			return sqlite.AuthorizerDeny
		}
		g.wrote.Store(true)
		return sqlite.AuthorizerOK
	case sqlite.AuthPragma:
		name := strings.ToLower(arg1)
		if dbName != "" && dbName != "main" {
			return g.deny("PRAGMA " + dbName + "." + name)
		}
		if queryPragmas[name] || (readPragmas[name] && arg2 == "") {
			return sqlite.AuthorizerOK
		}
		return g.deny("PRAGMA " + name)
	}
	return g.deny(actionNames[action])
}

// deniedFunctions are SQL functions that load code or reach files; load_extension is also off
// at the C level, this denies it by name too.
var deniedFunctions = map[string]bool{
	"load_extension": true, "fts3_tokenizer": true, "readfile": true, "writefile": true,
	"edit": true, "fsdir": true, "zipfile": true, "sqlar_compress": true, "sqlar_uncompress": true,
}

// queryPragmas only report on the schema or the data; their argument names a table or index.
var queryPragmas = map[string]bool{
	"table_info": true, "table_xinfo": true, "table_list": true, "index_list": true,
	"index_info": true, "index_xinfo": true, "foreign_key_list": true, "foreign_key_check": true,
	"integrity_check": true, "quick_check": true, "collation_list": true, "function_list": true,
	"module_list": true, "pragma_list": true, "compile_options": true, "database_list": true,
}

// readPragmas are settings that may be read but never set.
var readPragmas = map[string]bool{
	"foreign_keys": true, "user_version": true, "schema_version": true, "application_id": true,
	"data_version": true, "page_count": true, "page_size": true, "freelist_count": true,
	"encoding": true, "journal_mode": true,
}

// actionNames name the denied authorizer actions in refusals.
var actionNames = map[sqlite.AuthorizerActionCode]string{
	sqlite.AuthAttach: "ATTACH", sqlite.AuthDetach: "DETACH",
	sqlite.AuthCreateIndex: "CREATE INDEX", sqlite.AuthCreateTable: "CREATE TABLE",
	sqlite.AuthCreateTempIndex: "CREATE TEMP INDEX", sqlite.AuthCreateTempTable: "CREATE TEMP TABLE",
	sqlite.AuthCreateTempTrigger: "CREATE TEMP TRIGGER", sqlite.AuthCreateTempView: "CREATE TEMP VIEW",
	sqlite.AuthCreateTrigger: "CREATE TRIGGER", sqlite.AuthCreateView: "CREATE VIEW",
	sqlite.AuthDropIndex: "DROP INDEX", sqlite.AuthDropTable: "DROP TABLE",
	sqlite.AuthDropTempIndex: "DROP TEMP INDEX", sqlite.AuthDropTempTable: "DROP TEMP TABLE",
	sqlite.AuthDropTempTrigger: "DROP TEMP TRIGGER", sqlite.AuthDropTempView: "DROP TEMP VIEW",
	sqlite.AuthDropTrigger: "DROP TRIGGER", sqlite.AuthDropView: "DROP VIEW",
	sqlite.AuthAlterTable: "ALTER TABLE", sqlite.AuthReindex: "REINDEX", sqlite.AuthAnalyze: "ANALYZE",
	sqlite.AuthCreateVTable: "CREATE VIRTUAL TABLE", sqlite.AuthDropVTable: "DROP VIRTUAL TABLE",
	sqlite.AuthTransaction: "a transaction statement", sqlite.AuthSavepoint: "SAVEPOINT",
}

// statement is one SQL statement checked by parseStatement.
type statement struct {
	text    string // the statement without its trailing ; and anything after it
	verb    string // its first keyword after EXPLAIN [QUERY PLAN], upper case
	explain bool
	// readOnly: the store cannot be written, so it does not get the extra columns that st names.
	readOnly bool
}

// inserts reports whether the statement can be an INSERT, also one after a WITH.
func (st statement) inserts() bool {
	return !st.explain && (st.verb == "INSERT" || st.verb == "REPLACE" || st.verb == "WITH")
}

// allowedVerbs are the statements agi run query runs; the authorizer still checks what they touch.
var allowedVerbs = map[string]bool{
	"SELECT": true, "WITH": true, "VALUES": true, "PRAGMA": true,
	"INSERT": true, "UPDATE": true, "DELETE": true, "REPLACE": true,
}

// parseStatement checks that text is exactly one statement with an allowed verb. It tokenizes
// like SQLite: '...' strings, "...", `...` and [...] identifiers, -- and /* */ comments, so a ;
// inside any of them does not end the statement. After the first ; outside them only blanks,
// comments and more ; may follow. A PRAGMA statement may give a value only to a query pragma.
func parseStatement(text string) (statement, error) {
	toks, end, err := tokenize(text)
	if err != nil {
		return statement{}, err
	}
	if len(toks) == 0 {
		return statement{}, &RefusedError{Reason: "no SQL statement given"}
	}
	for _, t := range toks {
		if fn := strings.ToLower(identName(t)); isIdent(t) && slices.Contains(idFuncs, fn) {
			return statement{}, &RefusedError{Reason: fn + "() is refused: agi gives an id to every record that is inserted without one"}
		}
	}
	st := statement{text: strings.TrimSpace(text[:end])}
	i := 0
	if toks[0].word && strings.EqualFold(toks[0].text, "EXPLAIN") {
		st.explain = true
		i++
		if i+1 < len(toks) && toks[i].word && strings.EqualFold(toks[i].text, "QUERY") &&
			toks[i+1].word && strings.EqualFold(toks[i+1].text, "PLAN") {
			i += 2
		}
	}
	if i >= len(toks) || !toks[i].word {
		return statement{}, &RefusedError{Reason: "agi run query runs SELECT, WITH, VALUES, EXPLAIN, PRAGMA, INSERT, UPDATE, DELETE or REPLACE statements only"}
	}
	st.verb = strings.ToUpper(toks[i].text)
	if !allowedVerbs[st.verb] {
		return statement{}, &RefusedError{Reason: st.verb + " is refused: agi run query runs SELECT, WITH, VALUES, EXPLAIN, PRAGMA, INSERT, UPDATE, DELETE or REPLACE statements only"}
	}
	if st.verb == "PRAGMA" {
		if err := checkPragma(toks[i+1:]); err != nil {
			return statement{}, err
		}
	}
	return st, nil
}

// checkPragma checks the tokens after PRAGMA: [main.]name, then a value only for a query pragma.
func checkPragma(toks []token) error {
	if len(toks) == 0 || !toks[0].word {
		return &RefusedError{Reason: "PRAGMA needs a pragma name"}
	}
	name := toks[0].text
	rest := toks[1:]
	if len(rest) >= 2 && rest[0].text == "." && rest[1].word {
		if !strings.EqualFold(name, "main") {
			return &RefusedError{Reason: "PRAGMA " + name + "." + rest[1].text + " is refused: agi run query reads and changes only the plan's own rows"}
		}
		name, rest = rest[1].text, rest[2:]
	}
	lower := strings.ToLower(name)
	switch {
	case queryPragmas[lower]:
		return nil
	case readPragmas[lower] && len(rest) == 0:
		return nil
	case readPragmas[lower]:
		return &RefusedError{Reason: "PRAGMA " + lower + " may be read but not set"}
	}
	return &RefusedError{Reason: "PRAGMA " + lower + " is refused: agi run query reads only the schema pragmas (table_info, foreign_key_list, foreign_key_check, ...) and a few settings"}
}

// token is one SQL token: a bare word (keyword or identifier) or any other token.
type token struct {
	text string
	word bool
	pos  int // byte offset in the tokenized text
}

// tokenize returns the tokens of the first statement in s and the offset where it ends (its ;
// or the end of s). It refuses anything but blanks, comments and ; after that.
func tokenize(s string) ([]token, int, error) {
	var toks []token
	i, end := 0, -1
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			j := strings.Index(s[i+2:], "*/")
			if j < 0 {
				i = len(s) // SQLite ends an unterminated comment at the end of the input
			} else {
				i += j + 4
			}
		case c == ';':
			if end < 0 {
				end = i
			}
			i++
		default:
			if end >= 0 {
				return nil, 0, &RefusedError{Reason: "agi run query runs one statement per call; remove everything after the first ;"}
			}
			n, word := scanToken(s[i:])
			toks = append(toks, token{text: s[i : i+n], word: word, pos: i})
			i += n
		}
	}
	if end < 0 {
		end = len(s)
	}
	return toks, end, nil
}

// scanToken returns the length of the token at the start of s and whether it is a bare word.
// An unterminated quote runs to the end of s; SQLite then reports the error.
func scanToken(s string) (int, bool) {
	switch c := s[0]; {
	case c == '\'' || c == '"' || c == '`':
		for i := 1; i < len(s); i++ {
			if s[i] == c {
				if i+1 < len(s) && s[i+1] == c { // doubled quote
					i++
					continue
				}
				return i + 1, false
			}
		}
		return len(s), false
	case c == '[':
		if j := strings.IndexByte(s, ']'); j >= 0 {
			return j + 1, false
		}
		return len(s), false
	case isWordByte(c):
		i := 1
		for i < len(s) && isWordByte(s[i]) {
			i++
		}
		return i, !(c >= '0' && c <= '9')
	}
	return 1, false
}

// isWordByte reports whether c can be part of a bare word; bytes of UTF-8 sequences count, as
// in SQLite.
func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}
