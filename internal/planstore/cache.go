package planstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
)

// CacheApplicationID is the PRAGMA application_id that marks a plan.sqlite as a JSON plan's
// cache ("AGIC"). It lives in the sqlite file header (big-endian uint32 at byte offset 68),
// so it survives VACUUM and VACUUM INTO, is independent of the schema text (Schema() and
// StoreGlob are unchanged), and can be read without opening the database.
const CacheApplicationID uint32 = 0x41474943

const (
	sqliteHeaderLen   = 100
	sqliteMagic       = "SQLite format 3\x00"
	applicationIDAt   = 68
	applicationIDSize = 4
)

// cacheMetaTable is created only in a JSON plan's cache. It is never part of Schema(), holds the
// record hashes (see ImportJSONPlan), and agi run query refuses writes to it.
const cacheMetaTable = "agi_cache"

// OpenCache opens a JSON plan's cache like Open, and starts every transaction with BEGIN
// IMMEDIATE (_txlock=immediate), so only one writer at a time works on the cache across checkouts.
func OpenCache(path string) (*sql.DB, error) {
	if strings.ContainsRune(path, '?') {
		return nil, fmt.Errorf("planstore: open %s: the path holds a ?, which the driver reads as the start of its options", path)
	}
	dsn := path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("planstore: open %s: %w", path, err)
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("planstore: open %s: %w", path, err)
	}
	return db, nil
}

// MarkCache marks db as a JSON plan's cache.
func MarkCache(ctx context.Context, db *sql.DB) error {
	if err := markCache(ctx, db); err != nil {
		return err
	}
	// Harmless in rollback mode; makes the header current on disk if a WAL is ever used.
	if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return fmt.Errorf("planstore: mark cache: %w", err)
	}
	return nil
}

// markCache sets the application_id; it can run inside a transaction.
func markCache(ctx context.Context, ex interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}) error {
	// application_id is a signed 32-bit int; 0x41474943 fits as a positive value.
	if _, err := ex.ExecContext(ctx, "PRAGMA application_id = "+strconv.FormatInt(int64(int32(CacheApplicationID)), 10)); err != nil {
		return fmt.Errorf("planstore: mark cache: %w", err)
	}
	return nil
}

// cacheHashes are what a cache keeps in cacheMetaTable: Records, the hash of the plan's record
// files it was built from; Knowledge, the hash of what its rows and progress render to (see
// knowledgeHash); Format, how Knowledge was made (knowledgeFormat, or "" for a cache made before
// progress events, whose Knowledge covers the record rows only); and Checkout, the root of the
// checkout whose records it was last synced with.
type cacheHashes struct {
	Records, Knowledge, Format, Checkout string
	// SetAside is what the engine was loaded without. Folded is set by readCacheHashes: this
	// release (or a later one) made the rows, from the record files Records covers. An engine that
	// v0.36.0 or older loaded or changed since is not Folded: its rows are right only for that
	// release's rules, so it is loaded again.
	SetAside []SetAside
	Folded   bool
}

// foldKey is the cacheMetaTable row that holds SetAside with the Records and Knowledge hashes it
// goes with, as JSON. Older releases leave the row alone, so the hashes tell when it is out of date.
const foldKey = "fold"

type foldMark struct {
	Records   string          `json:"records"`
	Knowledge string          `json:"knowledge"`
	SetAside  json.RawMessage `json:"set_aside"`
}

// asidePrefix starts the stored Records hash of an engine that was loaded without something. It
// matches no files for v0.36.0 and older, which would otherwise take the engine as complete and
// drop what was set aside from the record files; they load the files again and refuse them. It also
// starts the hash of an engine with extra columns (see extra.go): their "agi run plan import" would
// write each of those columns as null to the file of every row, and refuses such an engine instead.
// The Knowledge hash of that engine starts with it too: when every row has a value in every extra
// column, nothing else tells them that the engine is not theirs.
const asidePrefix = "set-aside:"

// knowledgeFormat is the Format of a Knowledge hash that covers the record rows and the progress.
const knowledgeFormat = "2"

// readCacheHashes reads the hashes; false means the table or the records or knowledge row is
// missing.
func readCacheHashes(ctx context.Context, q querier) (cacheHashes, bool, error) {
	var h cacheHashes
	cols, err := tableColumns(ctx, q, cacheMetaTable)
	if err != nil {
		return h, false, fmt.Errorf("planstore: read cache hashes: %w", err)
	}
	if len(cols) == 0 {
		return h, false, nil
	}
	rows, err := q.QueryContext(ctx, "SELECT key, value FROM "+cacheMetaTable+" WHERE key IN ('records', 'knowledge', 'format', 'checkout', '"+foldKey+"')")
	if err != nil {
		return h, false, fmt.Errorf("planstore: read cache hashes: %w", err)
	}
	defer rows.Close()
	var hasRecords, hasKnowledge bool
	var mark foldMark
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return h, false, fmt.Errorf("planstore: read cache hashes: %w", err)
		}
		switch k {
		case "records":
			h.Records, hasRecords = strings.TrimPrefix(v, asidePrefix), true
		case "knowledge":
			h.Knowledge, hasKnowledge = strings.TrimPrefix(v, asidePrefix), true
		case "format":
			h.Format = v
		case "checkout":
			h.Checkout = v
		case foldKey:
			if err := json.Unmarshal([]byte(v), &mark); err != nil {
				return h, false, fmt.Errorf("planstore: read cache hashes: %s: %w", foldKey, err)
			}
			if h.SetAside, err = decodeSetAside(mark.SetAside); err != nil {
				return h, false, fmt.Errorf("planstore: read cache hashes: %s: %w", foldKey, err)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return h, false, fmt.Errorf("planstore: read cache hashes: %w", err)
	}
	if h.Folded = hasRecords && hasKnowledge && mark.Records == h.Records && mark.Knowledge == h.Knowledge; !h.Folded {
		h.SetAside = nil
	}
	return h, hasRecords && hasKnowledge, nil
}

// writeCacheHashes creates cacheMetaTable when missing and stores Records and Knowledge with the
// current knowledgeFormat, SetAside, and Checkout when it is set.
func writeCacheHashes(ctx context.Context, q querier, h cacheHashes) error {
	if _, err := q.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS "+cacheMetaTable+" (key TEXT PRIMARY KEY, value TEXT NOT NULL)"); err != nil {
		return fmt.Errorf("planstore: write cache hashes: %w", err)
	}
	aside, err := json.Marshal(h.SetAside)
	if err != nil {
		return fmt.Errorf("planstore: write cache hashes: %w", err)
	}
	mark, err := json.Marshal(foldMark{Records: h.Records, Knowledge: h.Knowledge, SetAside: aside})
	if err != nil {
		return fmt.Errorf("planstore: write cache hashes: %w", err)
	}
	records, knowledge := h.Records, h.Knowledge
	extra, err := hasExtra(ctx, q)
	if err != nil {
		return err
	}
	if len(h.SetAside) > 0 || extra {
		records = asidePrefix + records
	}
	if extra {
		knowledge = asidePrefix + knowledge
	}
	kvs := [][2]string{{"records", records}, {"knowledge", knowledge}, {"format", knowledgeFormat}, {foldKey, string(mark)}}
	if h.Checkout != "" {
		kvs = append(kvs, [2]string{"checkout", h.Checkout})
	}
	for _, kv := range kvs {
		if _, err := q.ExecContext(ctx, "INSERT OR REPLACE INTO "+cacheMetaTable+" (key, value) VALUES (?, ?)", kv[0], kv[1]); err != nil {
			return fmt.Errorf("planstore: write cache hashes: %w", err)
		}
	}
	return nil
}

// knowledgeHash is the Knowledge hash of a store whose record rows render to records: the hash of
// those files together with its rendered progress (renderProgress), so a change made outside agi
// to a record row or to progress shows.
func knowledgeHash(ctx context.Context, q querier, records map[string][]byte) (string, error) {
	progress, err := renderProgress(ctx, q)
	if err != nil {
		return "", err
	}
	all := make(map[string][]byte, len(records)+len(progress))
	for k, v := range records {
		all[k] = v
	}
	for k, v := range progress {
		all[k] = v
	}
	return hashFiles(all), nil
}

// legacyRecords is records as a cache made before the plan's state column rendered them: plan.json
// without "state" when it is "active" (the default the migration gave every plan).
func legacyRecords(records map[string][]byte) (map[string][]byte, error) {
	data, ok := records[PlanJSON]
	if !ok {
		return records, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return nil, fmt.Errorf("planstore: render %s: %w", PlanJSON, err)
	}
	if obj["state"] != "active" {
		return records, nil
	}
	delete(obj, "state")
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(obj); err != nil {
		return nil, fmt.Errorf("planstore: render %s: %w", PlanJSON, err)
	}
	out := make(map[string][]byte, len(records))
	for k, v := range records {
		out[k] = v
	}
	out[PlanJSON] = buf.Bytes()
	return out, nil
}

// checkKnowledge returns a *CacheStateError when the cache was changed outside agi: its record rows
// or progress no longer match its Knowledge hash. A cache made before progress events passes only
// when its record rows match and it holds no progress, which would otherwise be lost: that
// progress is not in the JSON plan yet.
func checkKnowledge(ctx context.Context, q querier, p Plan, h cacheHashes) error {
	_, err := checkKnowledgeLegacy(ctx, q, p, h)
	return err
}

// checkKnowledgeLegacy is checkKnowledge that also reports whether the stored Knowledge hash was
// made over the figma_ paths of a release before the design_ rename: the cache is valid, and the
// caller stores the hash in the new form.
func checkKnowledgeLegacy(ctx context.Context, q querier, p Plan, h cacheHashes) (renamed bool, err error) {
	render, _, err := renderRecords(ctx, q)
	if err != nil {
		return false, err
	}
	old, hasDesign := legacyNamed(render)
	if h.Format == knowledgeFormat {
		k, err := knowledgeHash(ctx, q, render)
		if err != nil {
			return false, err
		}
		if k == h.Knowledge {
			return false, nil
		}
		if hasDesign {
			if k, err = knowledgeHash(ctx, q, old); err != nil {
				return false, err
			}
			if k == h.Knowledge {
				return true, nil
			}
		}
		return false, &CacheStateError{Plan: p.ID, Cache: p.DB, Reason: CacheDiverged}
	}
	legacy, err := legacyRecords(render)
	if err != nil {
		return false, err
	}
	matched := hashFiles(legacy) == h.Knowledge
	if !matched && hasDesign {
		oldLegacy, err := legacyRecords(old)
		if err != nil {
			return false, err
		}
		matched = hashFiles(oldLegacy) == h.Knowledge
		renamed = matched
	}
	if !matched {
		return false, &CacheStateError{Plan: p.ID, Cache: p.DB, Reason: CacheDiverged}
	}
	none, err := progressIsDefault(ctx, q, render)
	if err != nil {
		return false, err
	}
	if !none {
		return false, &CacheStateError{Plan: p.ID, Cache: p.DB, Reason: CacheLegacyProgress}
	}
	return renamed, nil
}

// legacyNamed returns files with each design_ directory renamed to the figma_ one a release before
// the rename wrote and hashed, and whether any file was renamed.
func legacyNamed(files map[string][]byte) (map[string][]byte, bool) {
	out := make(map[string][]byte, len(files))
	renamed := false
	for rel, data := range files {
		for _, k := range Kinds() {
			if k.Legacy != "" && strings.HasPrefix(rel, k.Table+"/") {
				rel = k.Legacy + rel[len(k.Table):]
				renamed = true
				break
			}
		}
		out[rel] = data
	}
	return out, renamed
}

// recordsHashMatches reports whether stored is the Records hash of files, in the current layout
// or in the figma_ layout of a release before the design_ rename. legacy is true for the latter.
func recordsHashMatches(files map[string][]byte, stored string) (match, legacy bool) {
	if hashFiles(files) == stored {
		return true, false
	}
	if old, renamed := legacyNamed(files); renamed && hashFiles(old) == stored {
		return true, true
	}
	return false, false
}

// hashFiles is the sha256 hex of the files: the names sorted bytewise, each written as name, 0x00,
// the decimal length of the content, 0x00, then the content.
func hashFiles(files map[string][]byte) string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write([]byte(strconv.Itoa(len(files[name]))))
		h.Write([]byte{0})
		h.Write(files[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// OrphanCaches lists the caches of JSON plans whose plan.json this checkout does not have.
func OrphanCaches(info gitroot.Info) ([]Plan, error) {
	_, orphans, err := listPlans(info)
	return orphans, err
}

// IsCache reports whether the sqlite file at path carries the cache mark. It reads only the
// 100-byte file header; a short or non-sqlite file is not a cache.
func IsCache(path string) (bool, error) {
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
	return binary.BigEndian.Uint32(hdr[applicationIDAt:applicationIDAt+applicationIDSize]) == CacheApplicationID, nil
}

// CacheWithoutPlanError means a plan name matches only a JSON plan's cache: the current
// checkout has no plan.json for it.
type CacheWithoutPlanError struct {
	ID       string // plan id, "<MM-yyyy>/<slug>"
	Cache    string // the plan.sqlite path
	Checkout string // the current checkout root
	RunFrom  string // the checkout to run from; "" when unknown
}

// Error says where the plan.json is and where to run agi from.
func (e *CacheWithoutPlanError) Error() string {
	head := fmt.Sprintf("plan %q: %s is the cache of a JSON plan, but this checkout (%s) has no .plans/%s/plan.json; ",
		e.ID, e.Cache, e.Checkout, e.ID)
	if e.RunFrom != "" {
		return head + fmt.Sprintf("run agi from %s", e.RunFrom)
	}
	return head + fmt.Sprintf("run agi from a checkout whose branch has .plans/%s/plan.json", e.ID)
}
