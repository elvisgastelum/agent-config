package planstore

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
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

// MarkCache marks db as a JSON plan's cache.
func MarkCache(ctx context.Context, db *sql.DB) error {
	// application_id is a signed 32-bit int; 0x41474943 fits as a positive value.
	if _, err := db.ExecContext(ctx, "PRAGMA application_id = "+strconv.FormatInt(int64(int32(CacheApplicationID)), 10)); err != nil {
		return fmt.Errorf("planstore: mark cache: %w", err)
	}
	// Harmless in rollback mode; makes the header current on disk if a WAL is ever used.
	if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return fmt.Errorf("planstore: mark cache: %w", err)
	}
	return nil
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
