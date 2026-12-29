package planstore

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/elvisgastelum/agent-config/internal/content"
)

// ExportApplicationID is the PRAGMA application_id of a standalone export ("AGIX"), so an export
// is never taken for a plan or an engine.
const ExportApplicationID uint32 = 0x41474958

// ExportFile is the default export file name, in the plan directory; .plans/.gitignore keeps it
// out of git (*.sqlite*).
const ExportFile = "export.sqlite"

// exportMetaTable is created only in an export: the plan id, when it was made and the hash of the
// JSON plan it was made from.
const exportMetaTable = "agi_export"

// ExportReport says what ExportPlan wrote.
type ExportReport struct {
	Path    string
	Records int // records written
	Events  int // events folded into it
	// SetAside lists the dangling references the export was made without.
	SetAside []SetAside
}

// ExportPlan writes a JSON plan as a standalone SQLite file at out (default
// <plan dir>/export.sqlite, and beside the engine for a plan of a plan repo) for other SQLite tools or to share without git: the plan schema, every
// record and the progress its events fold to (this checkout's event files and the engine's).
// The file is built beside its target and renamed into place, marked as an export with the time
// and the hash of the JSON plan, so a listing can tell when it is outdated. The plan stays JSON;
// the export is never listed as a plan or used as an engine. It refuses a plan that is not JSON
// yet, the plan's engine as out, and an out that exists and is not an export.
func ExportPlan(ctx context.Context, p Plan, out string) (ExportReport, error) {
	rep := ExportReport{}
	if p.Format != FormatText {
		return rep, fmt.Errorf("plan %s is stored only as SQLite; run \"agi run plan import --plan %s\" to make it a JSON plan first", p.ID, p.ID)
	}
	ctx, leave, err := p.enter(ctx)
	if err != nil {
		return rep, err
	}
	defer leave()
	if out == "" {
		out = p.ExportPath()
	}
	out, err = filepath.Abs(out)
	if err != nil {
		return rep, err
	}
	if p.Repo != nil {
		if _, inside := relInside(p.Repo.Root, filepath.Dir(out)); inside || samePath(filepath.Dir(out), p.Repo.Root) {
			return rep, p.errInRepo("an export cannot go into its clone; choose another --out")
		}
	}
	rep.Path = out
	if samePath(out, p.DB) || filepath.Base(out) == content.PlanDB {
		return rep, fmt.Errorf("refusing to export %s to %s: a plan.sqlite is a plan or an engine; choose another --out", p.ID, out)
	}
	if st, err := os.Lstat(out); err == nil {
		if !st.Mode().IsRegular() {
			return rep, fmt.Errorf("%s exists and is not a regular file; choose another --out", out)
		}
		ok, err := IsExport(out)
		if err != nil {
			return rep, err
		}
		if !ok {
			return rep, fmt.Errorf("%s exists and is not an agi export, so it is not replaced; choose another --out", out)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return rep, err
	}

	// One read of the files feeds both the export and its source mark, so the mark never
	// describes files newer than the export holds.
	files, err := recordFiles(p.Dir)
	if err != nil {
		return rep, err
	}
	recs, err := parseRecords(files)
	if err != nil {
		return rep, err
	}
	fileEvents, err := eventFiles(p.Dir)
	if err != nil {
		return rep, err
	}
	engine, err := readEngineEvents(ctx, p.DB)
	if err != nil {
		return rep, err
	}
	bodies := unionBodies(engine, fileEvents)
	evs, err := mergedEvents(engine, fileEvents)
	if err != nil {
		return rep, err
	}
	rep.Events = len(evs)

	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return rep, fmt.Errorf("planstore: create %s: %w", filepath.Dir(out), err)
	}
	// Not ".agi-tmp-": agi run query removes those leftovers from the plan directory under the
	// engine's lock, which an export does not take.
	tmpFile, err := os.CreateTemp(filepath.Dir(out), "."+filepath.Base(out)+".agi-export-*")
	if err != nil {
		return rep, fmt.Errorf("planstore: export: %w", err)
	}
	tmp := tmpFile.Name()
	_ = tmpFile.Close()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmp)
			_ = os.Remove(tmp + "-journal")
		}
	}()
	res, err := buildExport(ctx, tmp, p.ID, recs, evs, planSource(files, bodies))
	if err != nil {
		return rep, err
	}
	rep.Records, rep.SetAside = res.Records, res.SetAside
	if err := os.Rename(tmp, out); err != nil {
		return rep, fmt.Errorf("planstore: export: %w", err)
	}
	keep = true
	if plans := filepath.Dir(filepath.Dir(p.Dir)); filepath.Base(plans) == content.PlansDir {
		if _, err := EnsureGitignore(plans); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

// buildExport fills the empty sqlite file at path and closes it.
func buildExport(ctx context.Context, path, id string, recs []record, evs []Event, source string) (ImportResult, error) {
	db, err := Open(path)
	if err != nil {
		return ImportResult{}, err
	}
	defer func() { _ = db.Close() }()
	if err := Apply(ctx, db); err != nil {
		return ImportResult{}, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ImportResult{}, fmt.Errorf("planstore: export: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := loadRecords(ctx, tx, recs, evs)
	if err != nil {
		return ImportResult{}, err
	}
	if _, err := tx.ExecContext(ctx, "PRAGMA application_id = "+strconv.FormatInt(int64(int32(ExportApplicationID)), 10)); err != nil {
		return ImportResult{}, fmt.Errorf("planstore: export: mark: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "CREATE TABLE "+exportMetaTable+" (key TEXT PRIMARY KEY, value TEXT NOT NULL)"); err != nil {
		return ImportResult{}, fmt.Errorf("planstore: export: %w", err)
	}
	for _, kv := range [][2]string{
		{"plan", id},
		{"exported_at", time.Now().UTC().Format(time.RFC3339)},
		{"source", source},
	} {
		if _, err := tx.ExecContext(ctx, "INSERT INTO "+exportMetaTable+" (key, value) VALUES (?, ?)", kv[0], kv[1]); err != nil {
			return ImportResult{}, fmt.Errorf("planstore: export: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return ImportResult{}, fmt.Errorf("planstore: export: commit: %w", err)
	}
	if err := db.Close(); err != nil {
		return ImportResult{}, fmt.Errorf("planstore: export: close: %w", err)
	}
	return res, nil
}

// readEngineEvents returns the events of the engine at path, read without the write lock; none
// when it does not exist or is not a JSON plan's engine.
func readEngineEvents(ctx context.Context, path string) (map[string][]byte, error) {
	cache, err := IsCache(path)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !cache) {
		return map[string][]byte{}, nil
	}
	if err != nil {
		return nil, err
	}
	db, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	return engineEventBodies(ctx, db)
}

// IsExport reports whether the sqlite file at path carries the export mark (ExportApplicationID).
func IsExport(path string) (bool, error) {
	return hasApplicationID(path, ExportApplicationID)
}

func hasApplicationID(path string, id uint32) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	hdr := make([]byte, sqliteHeaderLen)
	if _, err := io.ReadFull(f, hdr); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return false, nil
		}
		return false, err
	}
	if string(hdr[:len(sqliteMagic)]) != sqliteMagic {
		return false, nil
	}
	return binary.BigEndian.Uint32(hdr[applicationIDAt:applicationIDAt+applicationIDSize]) == id, nil
}

// ExportMark is what an export file says about itself.
type ExportMark struct {
	Plan       string
	ExportedAt time.Time
	Source     string // planSource of the JSON plan it was made from
}

// readExportMark reads the mark of the export at path; false when it is missing or no export.
func readExportMark(ctx context.Context, path string) (ExportMark, bool, error) {
	var m ExportMark
	ok, err := IsExport(path)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !ok) {
		return m, false, nil
	}
	if err != nil {
		return m, false, err
	}
	db, err := Open(path)
	if err != nil {
		return m, false, err
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, "SELECT key, value FROM "+exportMetaTable)
	if err != nil {
		return m, false, nil // marked but without its table: not a usable export
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return m, false, err
		}
		switch k {
		case "plan":
			m.Plan = v
		case "exported_at":
			m.ExportedAt, _ = time.Parse(time.RFC3339, v)
		case "source":
			m.Source = v
		}
	}
	return m, true, rows.Err()
}

// samePath reports whether a and b name the same file, after resolving symlinks where they exist.
func samePath(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ra == rb
}
