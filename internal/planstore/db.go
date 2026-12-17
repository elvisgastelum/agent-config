// Package planstore opens the plan store (.plans/**/*.sqlite) through the pure-Go
// modernc.org/sqlite driver, so release builds stay CGO_ENABLED=0.
package planstore

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/items/loop"
	"github.com/elvisgastelum/agent-config/internal/items/planning"
)

// Open opens the plan store at path and checks the connection. The path is a plain file name,
// not a URI: the driver takes everything before the first ? as the file name when the DSN does
// not start with "file:", so backslashes, spaces, # and % need no escaping. A ? is refused
// because the driver reads everything after it as the start of its options. Every connection
// turns foreign keys on and waits up to 5 seconds on a busy store, the same as
// content.StoreWritePrefix; the driver applies each _pragma per connection.
func Open(path string) (*sql.DB, error) {
	if strings.ContainsRune(path, '?') {
		return nil, fmt.Errorf("planstore: open %s: the path holds a ?, which the driver reads as the start of its options", path)
	}
	dsn := path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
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

// Schema returns the plan store's schema without its leading pragmas: PRAGMA foreign_keys does
// nothing inside a transaction, and Open already sets both pragmas on every connection.
func Schema() string {
	return strings.TrimSpace(strings.TrimPrefix(planning.PlanSchema(), content.StoreWritePrefix))
}

// PlanStates are the values of plan.state: an active plan is worked, a cancelled one stays listed
// and agents skip it, an archived one is hidden from the hub and the pickers.
var PlanStates = []string{"active", "cancelled", "archived"}

// planStateCheck and addPlanState add plan.state to a store made before it existed; every plan
// starts active. The column is added by migration, so the planning schema text stays as it is.
const (
	planStateCheck = "SELECT 1 FROM pragma_table_info('plan') WHERE name = 'state';"
	addPlanState   = "ALTER TABLE plan ADD COLUMN state TEXT NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'cancelled', 'archived'));"
)

// Apply creates the schema and migrates an older store in one transaction: it adds
// tickets.pr_url, epics.pr_url, epics.merged_at and plan.state when missing and creates
// ticket_sessions. It is idempotent; any error rolls the whole change back.
func Apply(ctx context.Context, db *sql.DB) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("planstore: begin: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err = tx.ExecContext(ctx, Schema()); err != nil {
		return fmt.Errorf("planstore: schema: %w", err)
	}
	m := loop.StoreMigration
	for _, step := range [][2]string{
		{m.Check, m.AddPRURL},
		{m.EpicsCheck, m.AddEpicPRURL},
		{m.EpicsMergedCheck, m.AddEpicMergedAt},
		{planStateCheck, addPlanState},
	} {
		var has bool
		if has, err = rowExists(ctx, tx, step[0]); err != nil {
			return fmt.Errorf("planstore: migration check: %w", err)
		}
		if has {
			continue
		}
		if _, err = tx.ExecContext(ctx, step[1]); err != nil {
			return fmt.Errorf("planstore: migration %q: %w", step[1], err)
		}
	}
	if _, err = tx.ExecContext(ctx, m.Sessions); err != nil {
		return fmt.Errorf("planstore: sessions: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("planstore: commit: %w", err)
	}
	return nil
}

// rowExists reports whether the query returns at least one row.
func rowExists(ctx context.Context, tx *sql.Tx, query string) (bool, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	has := rows.Next()
	return has, rows.Err()
}
