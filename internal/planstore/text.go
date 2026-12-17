package planstore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/items/figma"
	"github.com/elvisgastelum/agent-config/internal/items/loop"
)

// CacheStateReason says why agi query will not use a JSON plan's cache as it is.
type CacheStateReason int

const (
	// CacheDiverged: the cache's plan rows no longer render to what agi last wrote.
	CacheDiverged CacheStateReason = iota
	// CacheNoHash: the cache holds rows but no record hashes, so agi did not build it.
	CacheNoHash
)

// CacheStateError means the cache of a JSON plan was changed outside agi, or never built by it.
// agi query does not rebuild such a cache, because that would drop the changes.
type CacheStateError struct {
	Plan, Cache string
	Reason      CacheStateReason
}

func (e *CacheStateError) Error() string {
	why := "was changed outside agi (its plan rows no longer match the records it was built from)"
	if e.Reason == CacheNoHash {
		why = "has no record hash (agi did not build it)"
	}
	return fmt.Sprintf("plan %s: the cache %s %s, so agi query will not rebuild it; run \"agi plan export --plan %s\" to write the cache's rows to the records, or \"agi plan import --plan %s\" to rebuild the cache from the records",
		e.Plan, e.Cache, why, e.Plan, e.Plan)
}

// recordFS is how queryText stages, replaces and removes record files. Tests swap its functions
// to inject faults; it defaults to the os functions.
var recordFS = struct {
	createTemp func(dir, pattern string) (*os.File, error)
	rename     func(oldpath, newpath string) error
	remove     func(string) error
}{os.CreateTemp, os.Rename, os.Remove}

// restoreFS is how restoreFile puts old bytes back; separate from recordFS so a fault injected
// into the first pass cannot break the undo. Tests swap it to fail the undo too.
var restoreFS = struct {
	createTemp func(dir, pattern string) (*os.File, error)
	rename     func(oldpath, newpath string) error
}{os.CreateTemp, os.Rename}

// writeHashes stores the cache hashes before the record files are written; tests swap it.
var writeHashes = writeCacheHashes

// commitHook runs the final commit of a write to a JSON plan; tests swap it.
var commitHook = func(commit func() error) error { return commit() }

// queryText is the JSON backend: it runs the statement on the plan's cache (built from the
// records when missing) and writes what a write changed back to the records.
func queryText(ctx context.Context, p Plan, sqlText string) (Result, error) {
	if res, handled, err := schemaStatement(sqlText); handled {
		return res, err
	}
	st, err := parseStatement(sqlText)
	if err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(filepath.Dir(p.DB), 0o755); err != nil {
		return Result{}, fmt.Errorf("planstore: create %s: %w", filepath.Dir(p.DB), err)
	}
	existed := true
	info, err := os.Lstat(p.DB)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		existed = false
	case err != nil:
		return Result{}, err
	case !info.Mode().IsRegular():
		return Result{}, fmt.Errorf("%s is not a regular file", p.DB)
	}
	db, err := OpenCache(p.DB)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = db.Close() }()
	if !existed {
		plans := filepath.Dir(filepath.Dir(filepath.Dir(p.DB)))
		if filepath.Base(plans) == content.PlansDir {
			if _, err := EnsureGitignore(plans); err != nil {
				return Result{}, err
			}
		}
	}
	return runStatement(ctx, db, st, &textBackend{plan: p})
}

// schemaStatement handles CREATE, ALTER and DROP (also after EXPLAIN [QUERY PLAN]): the schema of
// a JSON plan belongs to agi, so only CREATE TABLE/VIEW IF NOT EXISTS of a known table, which
// changes nothing, is accepted. handled is false for any other statement.
func schemaStatement(sqlText string) (res Result, handled bool, err error) {
	toks, _, terr := tokenize(sqlText)
	if terr != nil || len(toks) == 0 {
		return Result{}, false, nil
	}
	i := 0
	if toks[0].word && strings.EqualFold(toks[0].text, "EXPLAIN") {
		i++
		if i+1 < len(toks) && toks[i].word && strings.EqualFold(toks[i].text, "QUERY") &&
			toks[i+1].word && strings.EqualFold(toks[i+1].text, "PLAN") {
			i += 2
		}
	}
	if i >= len(toks) || !toks[i].word {
		return Result{}, false, nil
	}
	verb := strings.ToUpper(toks[i].text)
	if verb != "CREATE" && verb != "ALTER" && verb != "DROP" {
		return Result{}, false, nil
	}
	refused := &RefusedError{Reason: verb + " is refused on a JSON plan: its schema belongs to agi (only CREATE TABLE/VIEW IF NOT EXISTS of a known plan or figma table is accepted, and changes nothing)"}
	if i != 0 || verb != "CREATE" {
		return Result{}, true, refused
	}
	rest := toks[1:]
	if len(rest) < 5 || !rest[0].word || !rest[1].word || !rest[2].word || !rest[3].word ||
		(!strings.EqualFold(rest[0].text, "TABLE") && !strings.EqualFold(rest[0].text, "VIEW")) ||
		!strings.EqualFold(rest[1].text, "IF") || !strings.EqualFold(rest[2].text, "NOT") || !strings.EqualFold(rest[3].text, "EXISTS") {
		return Result{}, true, refused
	}
	if !knownSchema()[tokenKey(toks)] {
		return Result{}, true, refused
	}
	return Result{}, true, nil
}

// knownSchema is the set of CREATE TABLE/VIEW statements of the plan and figma schemas, as
// normalized token keys.
var knownSchema = sync.OnceValue(func() map[string]bool {
	known := map[string]bool{}
	for _, text := range []string{Schema(), loop.StoreMigration.Sessions, figma.Schema()} {
		for _, toks := range splitStatements(text) {
			if len(toks) < 2 || !toks[0].word || !toks[1].word || !strings.EqualFold(toks[0].text, "CREATE") {
				continue
			}
			if kind := strings.ToUpper(toks[1].text); kind == "TABLE" || kind == "VIEW" {
				known[tokenKey(toks)] = true
			}
		}
	}
	return known
})

// tokenKey joins tokens into a comparable key: words without case, other tokens exact, and the
// words IF NOT EXISTS after CREATE TABLE/VIEW left out.
func tokenKey(toks []token) string {
	var parts []string
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if i == 2 && len(toks) >= 5 && toks[2].word && toks[3].word && toks[4].word &&
			strings.EqualFold(toks[2].text, "IF") && strings.EqualFold(toks[3].text, "NOT") && strings.EqualFold(toks[4].text, "EXISTS") {
			i += 2
			continue
		}
		if t.word {
			parts = append(parts, strings.ToLower(t.text))
		} else {
			parts = append(parts, "\x01"+t.text)
		}
	}
	return strings.Join(parts, "\x00")
}

// splitStatements tokenizes text and splits it at every ; outside strings and comments.
func splitStatements(text string) [][]token {
	var out [][]token
	var cur []token
	i := 0
	for i < len(text) {
		c := text[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case c == '-' && i+1 < len(text) && text[i+1] == '-':
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			j := strings.Index(text[i+2:], "*/")
			if j < 0 {
				i = len(text)
			} else {
				i += j + 4
			}
		case c == ';':
			if len(cur) > 0 {
				out = append(out, cur)
				cur = nil
			}
			i++
		default:
			n, word := scanToken(text[i:])
			cur = append(cur, token{text: text[i : i+n], word: word})
			i += n
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// textBackend keeps a JSON plan's cache in step with its records around one statement.
type textBackend struct {
	plan   Plan
	disk   map[string][]byte    // the record files as read under the lock
	mtimes map[string]time.Time // modification times of the files a write replaces or deletes
	before map[string][]byte    // what the cache renders to once synced, before the statement
}

func (b *textBackend) prepare(ctx context.Context, tx *sql.Tx) (bool, error) {
	p := b.plan
	// The lock is held, so no other agi is mid-write: any staged temp file is a leftover.
	removeTempFiles(p.Dir)
	disk, err := recordFiles(p.Dir)
	if err != nil {
		return false, err
	}
	b.disk = disk
	recordsHash := hashFiles(disk)
	h, ok, err := readCacheHashes(ctx, tx)
	if err != nil {
		return false, err
	}
	dirty := false
	var render map[string][]byte
	switch {
	case !ok:
		fresh, err := cacheIsEmpty(ctx, tx)
		if err != nil {
			return false, err
		}
		if !fresh {
			return false, &CacheStateError{Plan: p.ID, Cache: p.DB, Reason: CacheNoHash}
		}
		if render, err = b.rebuild(ctx, tx, recordsHash); err != nil {
			return false, err
		}
		dirty = true
	default:
		if render, _, err = renderRecords(ctx, tx); err != nil {
			return false, err
		}
		if hashFiles(render) != h.Knowledge {
			return false, &CacheStateError{Plan: p.ID, Cache: p.DB, Reason: CacheDiverged}
		}
		if recordsHash != h.Records {
			if render, err = b.rebuild(ctx, tx, recordsHash); err != nil {
				return false, err
			}
			dirty = true
		}
	}
	// The figma tables are created on demand, so CREATE ... IF NOT EXISTS of one is a no-op and
	// rows can go in. No row changes, so the hashes stay valid.
	made, err := ensureFigma(ctx, tx)
	if err != nil {
		return false, err
	}
	b.before = render
	return dirty || made, nil
}

// removeTempFiles deletes the leftover ".*.agi-tmp-*" files (regular files only) directly in dir
// and in each Kind's directory. Missing directories and failed removals are ignored.
func removeTempFiles(dir string) {
	dirs := []string{dir}
	for _, k := range Kinds() {
		if k.File == "" {
			dirs = append(dirs, filepath.Join(dir, k.Table))
		}
	}
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.Type().IsRegular() && strings.HasPrefix(e.Name(), ".") && strings.Contains(e.Name(), ".agi-tmp-") {
				_ = os.Remove(filepath.Join(d, e.Name()))
			}
		}
	}
}

// rebuild reads the records into the cache (keeping local progress), marks it and stores the
// hashes of the files and of what the rows now render to. It returns that render.
func (b *textBackend) rebuild(ctx context.Context, tx *sql.Tx, recordsHash string) (map[string][]byte, error) {
	recs, err := readRecords(b.plan.Dir)
	if err != nil {
		return nil, err
	}
	if _, err := importRecords(ctx, tx, recs); err != nil {
		return nil, err
	}
	if _, err := ensureFigma(ctx, tx); err != nil {
		return nil, err
	}
	if err := markCache(ctx, tx); err != nil {
		return nil, err
	}
	render, _, err := renderRecords(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err := writeCacheHashes(ctx, tx, cacheHashes{Records: recordsHash, Knowledge: hashFiles(render)}); err != nil {
		return nil, err
	}
	return render, nil
}

// cacheIsEmpty reports whether every plan table (and progress table) that exists holds no row.
func cacheIsEmpty(ctx context.Context, tx *sql.Tx) (bool, error) {
	tables := append([]string{}, ProgressTables...)
	for _, k := range Kinds() {
		tables = append(tables, k.Table)
	}
	for _, t := range tables {
		cols, err := tableColumns(ctx, tx, t)
		if err != nil {
			return false, fmt.Errorf("planstore: cache %s: %w", t, err)
		}
		if len(cols) == 0 {
			continue
		}
		var has bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+quote(t)+")").Scan(&has); err != nil {
			return false, fmt.Errorf("planstore: cache %s: %w", t, err)
		}
		if has {
			return false, nil
		}
	}
	return true, nil
}

// ensureFigma creates the figma tables when the cache has none and reports whether it did.
func ensureFigma(ctx context.Context, tx *sql.Tx) (bool, error) {
	cols, err := tableColumns(ctx, tx, figma.Tables()[0].Name)
	if err != nil {
		return false, fmt.Errorf("planstore: cache figma tables: %w", err)
	}
	if len(cols) > 0 {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, figma.Schema()); err != nil {
		return false, fmt.Errorf("planstore: cache figma schema: %w", err)
	}
	return true, nil
}

type appliedOp struct {
	rel, target string
	kind        int
}

const (
	opReplaced = iota
	opNew
	opDeleted
)

func (b *textBackend) finish(ctx context.Context, tx *sql.Tx, commit func() error) error {
	after, _, err := renderRecords(ctx, tx)
	if err != nil {
		return err
	}
	var write, del []string
	for rel, data := range after {
		if old, ok := b.before[rel]; !ok || !bytes.Equal(old, data) {
			write = append(write, rel)
		}
	}
	for rel := range b.before {
		if _, ok := after[rel]; !ok {
			del = append(del, rel)
		}
	}
	sort.Strings(write)
	sort.Strings(del)
	if len(write) == 0 && len(del) == 0 {
		return commit()
	}
	if err := caseOnlyRenames(write, del); err != nil {
		return err
	}

	if diff := keyDiff(b.disk, b.before); len(diff) > 0 {
		if len(diff) > 5 {
			diff = diff[:5]
		}
		return fmt.Errorf("record files of %s do not match their ids (%s); run \"agi plan export --plan %s\" to rename them", b.plan.ID, strings.Join(diff, ", "), b.plan.ID)
	}
	for _, rel := range append(append([]string{}, write...), del...) {
		if err := checkRel(rel); err != nil {
			return err
		}
	}

	newDisk := make(map[string][]byte, len(b.disk))
	for rel, data := range b.disk {
		newDisk[rel] = data
	}
	for _, rel := range write {
		newDisk[rel] = after[rel]
	}
	for _, rel := range del {
		delete(newDisk, rel)
	}
	if err := writeHashes(ctx, tx, cacheHashes{Records: hashFiles(newDisk), Knowledge: hashFiles(after)}); err != nil {
		return err
	}

	// Stage every new file beside its target, so each replacement is one rename.
	staged := map[string]string{}
	dropStaged := func() {
		for _, tmp := range staged {
			_ = os.Remove(tmp)
		}
	}
	for _, rel := range write {
		target := b.path(rel)
		tmp, err := stage(target, after[rel])
		if err != nil {
			dropStaged()
			return err
		}
		staged[rel] = tmp
	}

	// A failed write must leave the modification times as it found them, not only the bytes.
	b.mtimes = map[string]time.Time{}
	for _, rel := range append(append([]string{}, write...), del...) {
		if _, ok := b.disk[rel]; !ok {
			continue
		}
		info, err := os.Stat(b.path(rel))
		if err != nil {
			dropStaged()
			return fmt.Errorf("planstore: stat %s: %w", rel, err)
		}
		b.mtimes[rel] = info.ModTime()
	}

	var done []appliedOp
	fail := func(err error) error {
		rerr := b.restore(done)
		dropStaged()
		return errors.Join(err, rerr)
	}
	for _, rel := range write {
		target := b.path(rel)
		kind := opNew
		if _, ok := b.disk[rel]; ok {
			kind = opReplaced
		}
		if err := recordFS.rename(staged[rel], target); err != nil {
			return fail(fmt.Errorf("planstore: write %s: %w", rel, err))
		}
		delete(staged, rel)
		done = append(done, appliedOp{rel, target, kind})
	}
	for _, rel := range del {
		target := b.path(rel)
		if err := recordFS.remove(target); err != nil {
			return fail(fmt.Errorf("planstore: remove %s: %w", rel, err))
		}
		done = append(done, appliedOp{rel, target, opDeleted})
	}
	if err := commitHook(commit); err != nil {
		return fail(err)
	}
	return nil
}

// caseOnlyRenames refuses a write that deletes one record file and writes another whose name differs
// only in letter case. On a case-insensitive file system (macOS, Windows) both names are the same
// file, so the rename would replace it and the delete would then remove the new record.
func caseOnlyRenames(write, del []string) error {
	written := make(map[string]string, len(write))
	for _, rel := range write {
		written[strings.ToLower(rel)] = rel
	}
	for _, rel := range del {
		if w, ok := written[strings.ToLower(rel)]; ok {
			return fmt.Errorf("planstore: %s and %s differ only in letter case, so their files collide on Windows and macOS; choose an id that differs by more than case", rel, w)
		}
	}
	return nil
}

func (b *textBackend) path(rel string) string {
	return filepath.Join(b.plan.Dir, filepath.FromSlash(rel))
}

// restore undoes the applied operations in reverse order.
func (b *textBackend) restore(done []appliedOp) error {
	var errs []error
	for i := len(done) - 1; i >= 0; i-- {
		op := done[i]
		switch op.kind {
		case opNew:
			if err := os.Remove(op.target); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, fmt.Errorf("planstore: restore %s: %w", op.rel, err))
			}
		default:
			if err := restoreFile(op.target, b.disk[op.rel]); err != nil {
				errs = append(errs, fmt.Errorf("planstore: restore %s: %w", op.rel, err))
			} else if mt, ok := b.mtimes[op.rel]; ok {
				if err := os.Chtimes(op.target, mt, mt); err != nil {
					errs = append(errs, fmt.Errorf("planstore: restore %s: %w", op.rel, err))
				}
			}
		}
	}
	return errors.Join(errs...)
}

// stage writes data to a hidden temp file beside target (never named *.json).
func stage(target string, data []byte) (string, error) {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("planstore: create %s: %w", dir, err)
	}
	tmp, err := recordFS.createTemp(dir, "."+filepath.Base(target)+".agi-tmp-*")
	if err != nil {
		return "", fmt.Errorf("planstore: write %s: %w", target, err)
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp.Name(), 0o644)); err != nil {
		_ = os.Remove(tmp.Name())
		return "", fmt.Errorf("planstore: write %s: %w", target, err)
	}
	return tmp.Name(), nil
}

// restoreFile puts data back at target through a temp file and a rename, with the os functions
// (not recordFS) so a fault injected into the first pass cannot break the undo.
func restoreFile(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := restoreFS.createTemp(dir, "."+filepath.Base(target)+".agi-tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp.Name(), 0o644)); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := restoreFS.rename(tmp.Name(), target); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}

// keyDiff lists, sorted, the paths held by only one of the two maps.
func keyDiff(a, b map[string][]byte) []string {
	var out []string
	for k := range a {
		if _, ok := b[k]; !ok {
			out = append(out, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// checkRel refuses a record path that could leave the plan dir.
func checkRel(rel string) error {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, `\`) || filepath.IsAbs(rel) {
		return fmt.Errorf("planstore: refusing the record path %q", rel)
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return fmt.Errorf("planstore: refusing the record path %q", rel)
		}
	}
	return nil
}
