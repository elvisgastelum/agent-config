package planstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/items/design"
)

// ImportReport says what ImportPlan did.
type ImportReport struct {
	Dir     string // the plan directory of the checkout it wrote to
	Records int    // records of the plan
	Written int    // record files written (new or changed)
	Removed int    // record files removed
	Events  int    // new progress event files
	InSync  bool   // the JSON plan already held everything: nothing was written
	// SetAside lists the dangling references the plan was read without; their files stay.
	SetAside []SetAside
	Engine   string // where the plan's engine is now: p.DB, or p.Engine once a legacy store moved there
}

// ImportConflictError means both sides changed: the JSON records of the checkout changed since
// the engine was last synced, and the engine was changed outside agi run query. Importing would
// overwrite the JSON changes, so ImportPlan writes nothing.
type ImportConflictError struct {
	Plan, Dir, Engine string
	Checkout          string // the checkout the engine was last synced with; "" when unknown
}

func (e *ImportConflictError) Error() string {
	from := ""
	if e.Checkout != "" {
		from = " with " + e.Checkout
	}
	return fmt.Sprintf("plan %s: the JSON records in %s changed since the engine %s was last synced%s (a pull, a branch switch or an edit), and the engine was changed outside agi run query; importing would overwrite those JSON changes, so nothing was written. Run agi run plan import from the checkout the engine was synced with, or delete the engine to keep the JSON plan and drop the engine's changes",
		e.Plan, e.Dir, e.Engine, from)
}

// ImportPlan brings a plan's SQLite store into the checkout at root as a JSON plan, in one step:
// it writes plan.json and one file per record, writes every progress value the JSON plan does not
// hold yet as a new event file, and marks the SQLite file as the plan's engine. Run again on a JSON
// plan whose engine was changed outside agi run query (for example by an agent with sqlite3), it
// brings those changes into the JSON plan. It never overwrites JSON records silently: when the
// records changed since the engine was synced as well, or when a plan.json the engine never synced
// with differs from the engine, it refuses and writes nothing. An engine from before progress
// events keeps its progress as new events while the JSON records it fell behind replace its rows.
// The engine of a JSON plan this checkout lacks is refused (CacheWithoutPlanError). Everything
// runs under the engine's write lock; the files are staged, renamed into place and the engine
// commits last, so a failure leaves the files and the engine as they were.
//
// A legacy store found in a linked worktree's own .plans (p.Engine set) is moved, after a
// successful import, to p.Engine in the main checkout, where every checkout finds the engine; it
// stays where it is when p.Engine already exists or the move fails.
func ImportPlan(ctx context.Context, root string, p Plan) (ImportReport, error) {
	ctx, leave, err := p.enter(ctx)
	if err != nil {
		return ImportReport{}, err
	}
	defer leave()
	rep, err := importPlan(ctx, root, p)
	rep.Engine = p.DB
	if err != nil || p.Engine == "" || p.Engine == p.DB {
		return rep, err
	}
	if moved, merr := moveEngine(p.DB, p.Engine); merr == nil && moved {
		rep.Engine = p.Engine
	}
	return rep, nil
}

// moveEngine moves the closed sqlite file from (and any -wal or -shm beside it) to to, unless
// to already exists. It reports whether it moved the database.
func moveEngine(from, to string) (bool, error) {
	if _, err := os.Lstat(to); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return false, err
	}
	// Sidecars first: a database without its -wal would lose committed pages. Any failure puts
	// back what already moved.
	var moved []string
	undo := func() {
		for _, suffix := range moved {
			_ = os.Rename(to+suffix, from+suffix)
		}
	}
	for _, suffix := range []string{"-wal", "-shm", ""} {
		if _, err := os.Lstat(from + suffix); err != nil && suffix != "" {
			continue
		}
		if err := os.Rename(from+suffix, to+suffix); err != nil {
			undo()
			return false, err
		}
		moved = append(moved, suffix)
	}
	moveBackups(from, to)
	// The engine moved; a .gitignore that cannot be written is not worth failing the import for.
	_, _ = EnsureGitignore(filepath.Dir(filepath.Dir(filepath.Dir(to))))
	return true, nil
}

// moveBackups moves the copies design.Migrate made beside the engine from to beside to, each to a
// free name. One that cannot move stays where it is.
func moveBackups(from, to string) {
	for _, b := range engineBackups(from) {
		base := to + design.BackupSuffix
		// Link fails on a name that is taken, where Rename would replace the file.
		err := os.Link(b, base)
		for i := 1; errors.Is(err, fs.ErrExist); i++ {
			err = os.Link(b, fmt.Sprintf("%s.%d", base, i))
		}
		if err == nil {
			_ = os.Remove(b)
		}
	}
}

// engineBackups is the copies design.Migrate made beside the engine at path: path plus
// design.BackupSuffix, then .1, .2, ...
func engineBackups(path string) []string {
	entries, _ := os.ReadDir(filepath.Dir(path))
	var out []string
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.Name(), filepath.Base(path)+design.BackupSuffix)
		if !ok || !e.Type().IsRegular() {
			continue
		}
		if n, numbered := strings.CutPrefix(rest, "."); rest != "" {
			if i, err := strconv.Atoi(n); !numbered || err != nil || i < 1 || strconv.Itoa(i) != n {
				continue
			}
		}
		out = append(out, filepath.Join(filepath.Dir(path), e.Name()))
	}
	return out
}

// asideOfFiles is what the JSON plan in dir is read without, for an import that has nothing to
// bring in and so does not load the plan. engine holds the engine's events. A plan that cannot be
// read gives none: the import has no need to read it, and the next query reports the error.
func asideOfFiles(ctx context.Context, dir string, engine map[string][]byte) []SetAside {
	files, err := recordFiles(dir)
	if err != nil {
		return nil
	}
	fileEvents, err := eventFiles(dir)
	if err != nil {
		return nil
	}
	mem, err := openMemory()
	if err != nil {
		return nil
	}
	defer func() { _ = mem.Close() }()
	aside, err := loadJSON(ctx, mem, files, engine, fileEvents)
	if err != nil {
		return nil
	}
	return aside
}

func importPlan(ctx context.Context, root string, p Plan) (ImportReport, error) {
	dir := p.jsonDir(root)
	rep := ImportReport{Dir: dir}
	hasJSON, err := isRegular(filepath.Join(dir, PlanJSON))
	if err != nil {
		return rep, err
	}
	st, err := os.Lstat(p.DB)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if hasJSON {
			rep.InSync = true // a JSON plan without an engine yet: agi run query builds it
			rep.SetAside = asideOfFiles(ctx, dir, nil)
			return rep, nil
		}
		return rep, fmt.Errorf("no %s for %s at %s", content.PlanDB, p.ID, p.DB)
	case err != nil:
		return rep, err
	case !st.Mode().IsRegular():
		return rep, fmt.Errorf("%s is not a regular file", p.DB)
	}
	db, err := OpenCache(p.DB)
	if err != nil {
		return rep, err
	}
	defer func() { _ = db.Close() }()
	// A store made before the design_ rename moves to the new tables, after a backup, before
	// anything reads it.
	if _, err := design.Migrate(ctx, db, p.DB); err != nil {
		return rep, err
	}
	if err := Apply(ctx, db); err != nil {
		return rep, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return rep, fmt.Errorf("planstore: import: begin: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	// The lock is held, so no other agi is mid-write: any staged temp file is a leftover.
	removeTempFiles(dir)
	disk, legacyFiles, err := recordFilesLegacy(dir, false)
	if err != nil {
		return rep, err
	}
	fileEvents, err := eventFiles(dir)
	if err != nil {
		return rep, err
	}
	h, hashed, err := readCacheHashes(ctx, tx)
	if err != nil {
		return rep, err
	}
	// The engine of a JSON plan this checkout does not have (p was resolved before another
	// checkout imported it): writing that plan here would leave out its events, so it is refused,
	// as Resolve refuses it.
	if !hasJSON && hashed {
		runFrom := ""
		if h.Checkout != "" && h.Checkout != root {
			if ok, err := isRegular(filepath.Join(h.Checkout, content.PlansDir, filepath.FromSlash(p.ID), PlanJSON)); err == nil && ok {
				runFrom = h.Checkout
			}
		}
		return rep, &CacheWithoutPlanError{ID: p.ID, Cache: p.DB, Checkout: root, RunFrom: runFrom}
	}
	if hasJSON && !hashed {
		empty, err := cacheIsEmpty(ctx, tx)
		if err != nil {
			return rep, err
		}
		if empty {
			rep.InSync, rep.SetAside = true, asideOfFiles(ctx, dir, nil)
			return rep, nil
		}
	}
	render, n, err := renderRecords(ctx, tx)
	if err != nil {
		return rep, err
	}
	rep.Records = n
	// stale: the engine predates progress events and only its progress is newer than the JSON
	// records, which changed since it synced; its records are replaced by the JSON ones below,
	// after its progress became events.
	stale := false
	// unchanged: the engine is as agi left it, so it has nothing to bring in.
	unchanged := false
	if hasJSON {
		if hashed {
			kerr := checkKnowledge(ctx, tx, p, h)
			var state *CacheStateError
			if kerr != nil && !errors.As(kerr, &state) {
				return rep, kerr
			}
			if same, _ := recordsHashMatches(disk, h.Records); !same {
				switch {
				case kerr == nil:
					// The records changed and the engine did not: the engine is only behind, and
					// agi run query rebuilds it from the JSON plan. Nothing to bring in.
					// h.SetAside is about the records the engine was built from, not these.
					bodies, err := engineEventBodies(ctx, tx)
					if err != nil {
						return rep, err
					}
					rep.InSync, rep.SetAside = true, asideOfFiles(ctx, dir, bodies)
					return rep, nil
				case state.Reason != CacheLegacyProgress:
					return rep, &ImportConflictError{Plan: p.ID, Dir: dir, Engine: p.DB, Checkout: h.Checkout}
				}
				// CacheLegacyProgress: the engine's records still match the files it last synced
				// with (checkKnowledge compared them first), so only its progress is its own.
				stale = true
			}
			unchanged = kerr == nil
			if unchanged && !h.Folded {
				// An older release loaded the engine by its own rules: load it by this one's before
				// comparing, or the difference would look like a change.
				res, err := loadFiles(ctx, tx, disk)
				if err != nil {
					return rep, err
				}
				h.SetAside, h.Folded = res.SetAside, true
				if render, rep.Records, err = renderRecords(ctx, tx); err != nil {
					return rep, err
				}
			}
			// The files are the ones the engine was synced with, so writing what the engine
			// renders loses nothing: it brings in the engine's changes, if any, and renames
			// record files that do not match their ids.
		} else {
			legacy, err := legacyRecords(render)
			if err != nil {
				return rep, err
			}
			if !sameFiles(render, disk) && !sameFiles(legacy, disk) {
				return rep, fmt.Errorf("plan %s: %s already holds a JSON plan that differs from %s, which agi never synced with it; importing would overwrite it, so nothing was written. Move one of them away first", p.ID, dir, p.DB)
			}
		}
	}

	// The engine's values that the records and its own events do not fold to were changed outside
	// `agi run query`; each change that is an event becomes a new one, newer than every event so far.
	// Then this checkout's event files join the engine's events, and the engine is loaded again from
	// the records and all of them.
	bodies, err := engineEventBodies(ctx, tx)
	if err != nil {
		return rep, err
	}
	known, err := decodeEvents(bodies, engineWhere)
	if err != nil {
		return rep, err
	}
	if !unchanged && !stale && p.FieldEvents {
		if err := signRows(ctx, tx, p, disk, fold(known)); err != nil {
			return rep, err
		}
		if render, _, err = renderRecords(ctx, tx); err != nil {
			return rep, err
		}
	}
	// next is the record files after the import. A stale engine only adds its progress, so its
	// changes are worked out over its own records.
	next, base := disk, render
	var written []string
	if !stale {
		if _, next, err = nextFiles(disk, nil, render, fold(known), h.SetAside, p.FieldEvents); err != nil {
			return rep, err
		}
		base = next
		written, _ = fileChanges(disk, next)
	}
	var changes []Event
	if !unchanged {
		recs, err := parseRecords(base)
		if err != nil {
			return rep, err
		}
		if !h.Folded {
			// Such an engine holds no progress of the record files, so progress is compared with the
			// column defaults, as the release that made it does.
			for i, r := range recs {
				recs[i] = r.without(record{}, r.kind.Progress...)
			}
		}
		news := map[string][]byte{}
		for id, body := range fileEvents {
			if _, ok := bodies[id]; !ok {
				news[id] = body
			}
		}
		evs, err := decodeEvents(news, fileWhere)
		if err != nil {
			return rep, err
		}
		pulled := fold(evs)
		if changes, err = storeChanges(ctx, tx, recs, known, h.SetAside, written, pulled, p.FieldEvents); err != nil {
			return rep, err
		}
		if hasJSON && !stale && !p.FieldEvents && len(evs) > 0 {
			was, err := parseRecords(disk)
			if err != nil {
				return rep, err
			}
			is, err := parseRecords(render)
			if err != nil {
				return rep, err
			}
			more, err := pulledChanges(ctx, tx, was, is, fold(known), pulled, h.SetAside)
			if err != nil {
				return rep, err
			}
			changes = append(changes, more...)
		}
	}
	if len(changes) > 0 || len(written) > 0 {
		if err := signEvents(p, changes); err != nil {
			return rep, err
		}
	}
	if err := stampEvents(changes, eventClock(), newestEventID(bodies, fileEvents)); err != nil {
		return rep, err
	}
	newEvents, err := addEvents(ctx, tx, changes)
	if err != nil {
		return rep, err
	}
	if _, err := unionEvents(ctx, tx, fileEvents); err != nil {
		return rep, err
	}
	loaded, err := loadFiles(ctx, tx, next)
	if err != nil {
		return rep, err
	}
	rep.SetAside = loaded.SetAside
	if render, rep.Records, err = renderRecords(ctx, tx); err != nil {
		return rep, err
	}
	if stale {
		if bodies, err = engineEventBodies(ctx, tx); err != nil {
			return rep, err
		}
		if known, err = decodeEvents(bodies, engineWhere); err != nil {
			return rep, err
		}
		if _, next, err = nextFiles(disk, nil, render, fold(known), rep.SetAside, p.FieldEvents); err != nil {
			return rep, err
		}
	}

	write, del := fileChanges(disk, next)
	if err := caseOnlyRenames(write, del); err != nil {
		return rep, err
	}
	if err := markCache(ctx, tx); err != nil {
		return rep, err
	}
	knowledge, err := knowledgeHash(ctx, tx, render)
	if err != nil {
		return rep, err
	}
	if err := writeHashes(ctx, tx, cacheHashes{Records: hashFiles(next), Knowledge: knowledge, Checkout: root, SetAside: rep.SetAside}); err != nil {
		return rep, err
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
	// Legacy figma_ files move to their design_ names: they are not "existing" files under the
	// design_ path, and a successful import removes them.
	onDisk, write, del := moveLegacy(dir, disk, legacyFiles, next, files, write, del)
	rep.Written, rep.Removed = len(write), len(del)
	commit := func() error {
		cerr := tx.Commit()
		committed = true // a failed commit ends the transaction too
		if cerr != nil {
			return fmt.Errorf("planstore: import: commit: %w", cerr)
		}
		return nil
	}
	ft := &fileTx{dir: dir, disk: onDisk}
	if err := ft.apply(files, append(write, eventRels...), del, commit); err != nil {
		return rep, err
	}
	rep.Events = len(newEvents)
	rep.InSync = len(write) == 0 && len(del) == 0 && len(newEvents) == 0
	if _, err := EnsureGitignore(filepath.Join(root, content.PlansDir)); err != nil {
		return rep, err
	}
	return rep, nil
}

// isRegular reports whether path is a regular file (not a symlink); a missing path is not.
func isRegular(path string) (bool, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return st.Mode().IsRegular(), nil
}

// sameFiles reports whether a and b hold the same paths with the same bytes.
func sameFiles(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
			return false
		}
	}
	return true
}

// planSource is the hash of what a JSON plan is made of: its record files and the events it
// folds (by id, under EventsDir). An export stores it to tell when it is outdated.
func planSource(records map[string][]byte, events map[string][]byte) string {
	all := make(map[string][]byte, len(records)+len(events))
	for k, v := range records {
		all[k] = v
	}
	for id, v := range events {
		all[eventRel(id)] = v
	}
	return hashFiles(all)
}

// unionBodies is the union of engine and file events by id; a file wins over an engine copy.
func unionBodies(engine, files map[string][]byte) map[string][]byte {
	out := make(map[string][]byte, len(engine)+len(files))
	for id, b := range engine {
		out[id] = b
	}
	for id, b := range files {
		out[id] = b
	}
	return out
}

// checkSlug refuses a month or slug that could leave .plans.
func checkSegment(s string) error {
	if s == "" || s == "." || s == ".." || strings.ContainsAny(s, `/\:`) || strings.ContainsRune(s, 0) {
		return fmt.Errorf("planstore: %q cannot name a plan folder", s)
	}
	return nil
}
