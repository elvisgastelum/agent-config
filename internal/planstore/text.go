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
	"github.com/elvisgastelum/agent-config/internal/items/design"
	"github.com/elvisgastelum/agent-config/internal/items/loop"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// CacheStateReason says why agi run query will not use a JSON plan's cache as it is.
type CacheStateReason int

const (
	// CacheDiverged: the cache's plan rows or progress no longer render to what agi last wrote.
	CacheDiverged CacheStateReason = iota
	// CacheNoHash: the cache holds rows but no record hashes, so agi did not build it.
	CacheNoHash
	// CacheLegacyProgress: the cache was made before progress events and holds progress that is
	// not in the JSON plan yet.
	CacheLegacyProgress
)

// CacheStateError means the engine (cache) of a JSON plan was changed outside agi, never built by
// it, or holds progress from before progress events. agi run query does not rebuild such an engine
// from the JSON plan, because that would drop what only the engine holds.
type CacheStateError struct {
	Plan, Cache string
	Reason      CacheStateReason
}

func (e *CacheStateError) Error() string {
	switch e.Reason {
	case CacheNoHash:
		return fmt.Sprintf("plan %s: the engine %s holds rows that agi did not build, so agi run query will not use it; run \"agi run plan import --plan %s\" to bring them into the JSON plan, or delete it to rebuild it from the JSON plan",
			e.Plan, e.Cache, e.Plan)
	case CacheLegacyProgress:
		return fmt.Sprintf("plan %s: the engine %s holds ticket progress from before progress events, which the JSON plan does not have yet, so agi run query will not use it; run \"agi run plan import --plan %s\" to write that progress to the JSON plan as events",
			e.Plan, e.Cache, e.Plan)
	}
	return fmt.Sprintf("plan %s: the engine %s was changed outside agi run query (its rows or progress no longer match the JSON plan), so agi run query will not use it; run \"agi run plan import --plan %s\" to bring those changes into the JSON plan, or delete it to rebuild it from the JSON plan without them",
		e.Plan, e.Cache, e.Plan)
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

// eventClock is the time new progress events record; tests swap it.
var eventClock = time.Now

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
	if existed {
		// A cache made before the design_ rename moves to the new tables, after a backup.
		if _, err := design.Migrate(ctx, db, p.DB); err != nil {
			return Result{}, err
		}
	}
	if !existed {
		plans := filepath.Dir(filepath.Dir(filepath.Dir(p.DB)))
		if filepath.Base(plans) == content.PlansDir {
			if _, err := EnsureGitignore(plans); err != nil {
				return Result{}, err
			}
		}
	}
	b := &textBackend{plan: p}
	res, err := runStatement(ctx, db, st, b)
	if err == nil {
		res.SetAside = b.aside
	}
	return res, err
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
	refused := &RefusedError{Reason: verb + " is refused on a JSON plan: its schema belongs to agi (only CREATE TABLE/VIEW IF NOT EXISTS of a known plan or design table is accepted, and changes nothing)"}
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

// knownSchema is the set of CREATE TABLE/VIEW statements of the plan and design schemas, as
// normalized token keys.
var knownSchema = sync.OnceValue(func() map[string]bool {
	known := map[string]bool{}
	for _, text := range []string{Schema(), loop.StoreMigration.Sessions, design.Schema()} {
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
	disk   map[string][]byte // the record files as read under the lock (legacy ones under their design_ path)
	legacy map[string][]byte // the files of legacy figma_ directories, which a write removes
	before map[string][]byte // what the cache renders to once synced, before the statement
	aside  []SetAside        // the dangling references the cache is loaded without
}

// checkout is the root of the checkout whose plan directory the backend reads.
func (b *textBackend) checkout() string {
	return filepath.Dir(filepath.Dir(filepath.Dir(b.plan.Dir)))
}

// prepare syncs the engine with the JSON plan under the write lock: it builds a missing engine,
// refuses one changed outside agi, rebuilds one whose records changed (a pull, a branch switch,
// another checkout) and adds the progress events of this checkout that the engine lacks. The
// engine keeps every event it holds, so the progress of other checkouts survives.
func (b *textBackend) prepare(ctx context.Context, tx *sql.Tx) (bool, error) {
	p := b.plan
	// The lock is held, so no other agi is mid-write: any staged temp file is a leftover.
	removeTempFiles(p.Dir)
	disk, legacy, err := recordFilesLegacy(p.Dir, true)
	if err != nil {
		return false, err
	}
	events, err := eventFiles(p.Dir)
	if err != nil {
		return false, err
	}
	b.disk, b.legacy = disk, legacy
	recordsHash := hashFiles(disk)
	h, ok, err := readCacheHashes(ctx, tx)
	if err != nil {
		return false, err
	}
	dirty := false
	switch {
	case !ok:
		fresh, err := cacheIsEmpty(ctx, tx)
		if err != nil {
			return false, err
		}
		if !fresh {
			return false, &CacheStateError{Plan: p.ID, Cache: p.DB, Reason: CacheNoHash}
		}
		if err := b.rebuild(ctx, tx, events); err != nil {
			return false, err
		}
		dirty = true
	default:
		renamed, err := checkKnowledgeLegacy(ctx, tx, p, h)
		if err != nil {
			return false, err
		}
		// A cache made before progress events passed the check: store the new hashes. So does
		// one whose hashes cover the figma_ paths of a release before the design_ rename.
		dirty = h.Format != knowledgeFormat || renamed
		match, oldHash := recordsHashMatches(disk, h.Records)
		if oldHash {
			dirty = true
		}
		b.aside = h.SetAside
		reload := !match || !h.Folded
		if !reload {
			// A new event can change any row, so the records are loaded again under it.
			if reload, err = unionEvents(ctx, tx, events); err != nil {
				return false, err
			}
		}
		if reload {
			if err := b.rebuild(ctx, tx, events); err != nil {
				return false, err
			}
			dirty = true
		}
	}
	// The design tables are created on demand, so CREATE ... IF NOT EXISTS of one is a no-op and
	// rows can go in. No row changes, so the hashes stay valid.
	made, err := ensureDesign(ctx, tx)
	if err != nil {
		return false, err
	}
	if p.FieldEvents {
		added, err := ensureExtra(ctx, tx, everyKind)
		if err != nil {
			return false, err
		}
		made = made || added
	}
	render, _, err := renderRecords(ctx, tx)
	if err != nil {
		return false, err
	}
	if dirty {
		knowledge, err := knowledgeHash(ctx, tx, render)
		if err != nil {
			return false, err
		}
		if err := writeCacheHashes(ctx, tx, cacheHashes{Records: recordsHash, Knowledge: knowledge, Checkout: b.checkout(), SetAside: b.aside}); err != nil {
			return false, err
		}
	}
	b.before = render
	return dirty || made, nil
}

// removeTempFiles deletes the leftover ".*.agi-tmp-*" files (regular files only) directly in dir,
// in each Kind's directory and in the directories of events and snapshots. Missing directories and failed removals
// are ignored.
func removeTempFiles(dir string) {
	dirs := []string{dir, filepath.Join(dir, filepath.FromSlash(EventsDir)), filepath.Join(dir, filepath.FromSlash(planrepo.SnapshotsDir))}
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

// rebuild adds this checkout's event files to the engine's events, sets the cache's rows to what the
// records and all of those events fold to, and marks it. The caller stores the hashes.
func (b *textBackend) rebuild(ctx context.Context, tx *sql.Tx, events map[string][]byte) error {
	if _, err := unionEvents(ctx, tx, events); err != nil {
		return err
	}
	res, err := loadFiles(ctx, tx, b.disk)
	if err != nil {
		return err
	}
	b.aside = res.SetAside
	return markCache(ctx, tx)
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

// ensureDesign creates the design tables when the cache has none and reports whether it did.
func ensureDesign(ctx context.Context, tx *sql.Tx) (bool, error) {
	// Migrate before creating: the new tables would otherwise get rows the copy collides with.
	if _, err := design.MigrateTx(ctx, tx); err != nil {
		return false, fmt.Errorf("planstore: cache design tables: %w", err)
	}
	cols, err := tableColumns(ctx, tx, design.Tables()[0].Name)
	if err != nil {
		return false, fmt.Errorf("planstore: cache design tables: %w", err)
	}
	if len(cols) > 0 {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, design.Schema()); err != nil {
		return false, fmt.Errorf("planstore: cache design schema: %w", err)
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

// finish writes back what the statement changed: the record files of the rows that changed, were
// added or were deleted (with Plan.FieldEvents only those of new rows; see nextFiles), and one new
// event file per change that is an event (see storeChanges), which also goes into the engine's
// events. It stores the new hashes, renames the staged files into place and commits last; any
// failure puts every file back.
func (b *textBackend) finish(ctx context.Context, tx *sql.Tx, commit func() error) error {
	bodies, err := engineEventBodies(ctx, tx)
	if err != nil {
		return err
	}
	known, err := decodeEvents(bodies, engineWhere)
	if err != nil {
		return err
	}
	if err := signRows(ctx, tx, b.plan, b.disk, fold(known)); err != nil {
		return err
	}
	after, _, err := renderRecords(ctx, tx)
	if err != nil {
		return err
	}
	canon, next, err := nextFiles(b.disk, b.before, after, fold(known), b.aside, b.plan.FieldEvents)
	if err != nil {
		return err
	}
	write, del := fileChanges(canon, next)
	recs, err := parseRecords(next)
	if err != nil {
		return err
	}
	changes, err := storeChanges(ctx, tx, recs, known, b.aside, write, folded{}, b.plan.FieldEvents)
	if err != nil {
		return err
	}
	// Not before storeChanges, which compares a cleared field with the event that set it.
	if !b.plan.FieldEvents {
		if err := dropUnusedExtra(ctx, tx); err != nil {
			return err
		}
	}
	if len(write) == 0 && len(del) == 0 && len(changes) == 0 {
		return commit()
	}
	if err := signEvents(b.plan, changes); err != nil {
		return err
	}
	if len(write) > 0 || len(del) > 0 {
		if err := caseOnlyRenames(write, del); err != nil {
			return err
		}
		if diff := keyDiff(b.disk, canon); len(diff) > 0 {
			if len(diff) > 5 {
				diff = diff[:5]
			}
			return fmt.Errorf("record files of %s do not match their ids (%s); run \"agi run plan import --plan %s\" to rename them", b.plan.ID, strings.Join(diff, ", "), b.plan.ID)
		}
	}
	// The engine's events include this checkout's files, which prepare added.
	if err := stampEvents(changes, eventClock(), newestEventID(bodies)); err != nil {
		return err
	}
	newEvents, err := addEvents(ctx, tx, changes)
	if err != nil {
		return err
	}

	newDisk := make(map[string][]byte, len(b.disk))
	for rel, data := range b.disk {
		newDisk[rel] = data
	}
	for _, rel := range write {
		newDisk[rel] = next[rel]
	}
	for _, rel := range del {
		delete(newDisk, rel)
	}
	if len(b.aside) > 0 {
		// The write may have brought back a record that a set aside reference names.
		res, err := loadFiles(ctx, tx, newDisk)
		if err != nil {
			return err
		}
		b.aside = res.SetAside
		if after, _, err = renderRecords(ctx, tx); err != nil {
			return err
		}
	}
	knowledge, err := knowledgeHash(ctx, tx, after)
	if err != nil {
		return err
	}
	if err := writeHashes(ctx, tx, cacheHashes{Records: hashFiles(newDisk), Knowledge: knowledge, Checkout: b.checkout(), SetAside: b.aside}); err != nil {
		return err
	}

	files := make(map[string][]byte, len(write)+len(newEvents))
	for _, rel := range write {
		files[rel] = next[rel]
	}
	eventRels := make([]string, 0, len(newEvents))
	for rel, data := range newEvents {
		files[rel] = data
		eventRels = append(eventRels, rel)
	}
	sort.Strings(eventRels)
	onDisk, write, del := moveLegacy(b.plan.Dir, b.disk, b.legacy, next, files, write, del)
	if b.plan.Repo != nil {
		if err := b.plan.Repo.CheckWrite(b.plan.Dir, files, onDisk); err != nil {
			return err
		}
	}
	ft := &fileTx{dir: b.plan.Dir, disk: onDisk}
	return ft.apply(files, append(write, eventRels...), del, commit)
}

// fileChanges lists, sorted, the files to write and to remove to get from disk to next.
func fileChanges(disk, next map[string][]byte) (write, del []string) {
	for rel, data := range next {
		if old, ok := disk[rel]; !ok || !bytes.Equal(old, data) {
			write = append(write, rel)
		}
	}
	for rel := range disk {
		if _, ok := next[rel]; !ok {
			del = append(del, rel)
		}
	}
	sort.Strings(write)
	sort.Strings(del)
	return write, del
}

// moveLegacy plans the move of the legacy figma_ records of a plan directory in a write: each is
// written under its design_ name (when no file of that name is on disk yet) and the legacy file is
// removed, so the plan is read back in the new layout and no record is lost. disk holds the files
// as read (a legacy one under its design_ path), legacy the legacy files under their own path,
// after the rendered records and files the bytes already staged for write; a design_ path that
// only a legacy file held is added to write (and to files) when it is still rendered. It returns
// the files the fileTx treats as on disk, and the write and delete lists, the latter sorted.
func moveLegacy(dir string, disk, legacy, after, files map[string][]byte, write, del []string) (map[string][]byte, []string, []string) {
	onDisk := make(map[string][]byte, len(disk)+len(legacy))
	for rel, data := range disk {
		onDisk[rel] = data
	}
	inWrite := map[string]bool{}
	for _, rel := range write {
		inWrite[rel] = true
	}
	virtual := map[string]bool{} // design_ paths read from a legacy file, with no file of their own
	for rel, data := range legacy {
		target := legacyTarget(rel)
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(target))); errors.Is(err, fs.ErrNotExist) {
			delete(onDisk, target)
			virtual[target] = true
			if !inWrite[target] {
				if _, ok := after[target]; ok {
					write = append(write, target)
					inWrite[target] = true
				}
			}
		}
		onDisk[rel] = data
		del = append(del, rel)
	}
	for _, rel := range write {
		if _, ok := files[rel]; !ok {
			files[rel] = after[rel]
		}
	}
	kept := del[:0:0]
	for _, rel := range del {
		if !virtual[rel] {
			kept = append(kept, rel)
		}
	}
	sort.Strings(kept)
	return onDisk, write, kept
}

// legacyTarget is the design_ path of a record file held in a legacy figma_ directory.
func legacyTarget(rel string) string {
	for _, k := range Kinds() {
		if k.Legacy != "" && strings.HasPrefix(rel, k.Legacy+"/") {
			return k.Table + rel[len(k.Legacy):]
		}
	}
	return rel
}

// fileTx writes and removes files of a plan directory around a store commit: every new file is
// staged beside its target first, then each is one rename, the deletions follow, and the commit
// runs last. If any step fails, the files are put back as they were, bytes and modification
// times.
type fileTx struct {
	dir    string
	disk   map[string][]byte    // the files as read under the lock (the ones a write may replace)
	mtimes map[string]time.Time // modification times of the files the write replaces or deletes
}

func (t *fileTx) path(rel string) string {
	return filepath.Join(t.dir, filepath.FromSlash(rel))
}

// apply writes files[rel] for each rel of write, removes each rel of del and then runs commit.
func (t *fileTx) apply(files map[string][]byte, write, del []string, commit func() error) error {
	for _, rel := range append(append([]string{}, write...), del...) {
		if err := checkRel(rel); err != nil {
			return err
		}
	}
	// A new file never replaces one that was not read under the lock: an event is never rewritten.
	for _, rel := range write {
		if _, ok := t.disk[rel]; ok {
			continue
		}
		if _, err := os.Lstat(t.path(rel)); err == nil {
			return fmt.Errorf("planstore: %s already exists", rel)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("planstore: stat %s: %w", rel, err)
		}
	}

	// Stage every new file beside its target, so each replacement is one rename.
	staged := map[string]string{}
	dropStaged := func() {
		for _, tmp := range staged {
			_ = os.Remove(tmp)
		}
	}
	for _, rel := range write {
		tmp, err := stage(t.path(rel), files[rel])
		if err != nil {
			dropStaged()
			return err
		}
		staged[rel] = tmp
	}

	// People edit body files by hand: one saved since it was read is not replaced.
	for _, rel := range append(append([]string{}, write...), del...) {
		old, ok := t.disk[rel]
		if !ok || !isBody(rel) {
			continue
		}
		if now, err := readBody(t.path(rel)); err != nil || !bytes.Equal(now, old) {
			dropStaged()
			return errors.Join(fmt.Errorf("planstore: %s changed while agi was writing; nothing was written, so run the command again", rel), err)
		}
	}

	// A failed write must leave the modification times as it found them, not only the bytes.
	t.mtimes = map[string]time.Time{}
	for _, rel := range append(append([]string{}, write...), del...) {
		if _, ok := t.disk[rel]; !ok {
			continue
		}
		info, err := os.Stat(t.path(rel))
		if err != nil {
			dropStaged()
			return fmt.Errorf("planstore: stat %s: %w", rel, err)
		}
		t.mtimes[rel] = info.ModTime()
	}

	var done []appliedOp
	fail := func(err error) error {
		rerr := t.restore(done)
		dropStaged()
		return errors.Join(err, rerr)
	}
	for _, rel := range write {
		target := t.path(rel)
		kind := opNew
		if _, ok := t.disk[rel]; ok {
			kind = opReplaced
		}
		if err := recordFS.rename(staged[rel], target); err != nil {
			return fail(fmt.Errorf("planstore: write %s: %w", rel, err))
		}
		delete(staged, rel)
		done = append(done, appliedOp{rel, target, kind})
	}
	for _, rel := range del {
		target := t.path(rel)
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

// restore undoes the applied operations in reverse order.
func (t *fileTx) restore(done []appliedOp) error {
	var errs []error
	for i := len(done) - 1; i >= 0; i-- {
		op := done[i]
		switch op.kind {
		case opNew:
			if err := os.Remove(op.target); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, fmt.Errorf("planstore: restore %s: %w", op.rel, err))
			}
		default:
			if err := restoreFile(op.target, t.disk[op.rel]); err != nil {
				errs = append(errs, fmt.Errorf("planstore: restore %s: %w", op.rel, err))
			} else if mt, ok := t.mtimes[op.rel]; ok {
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
