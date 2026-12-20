package design

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
)

// MigrationCheck returns `table` exactly when a store still holds the figma_ tables and needs
// Migrate (ACG-28).
const MigrationCheck = `SELECT type FROM sqlite_master WHERE name = 'figma_tracks';`

// BackupSuffix is appended to the store path to name the copy Migrate makes before it changes
// anything.
const BackupSuffix = ".before-design"

// MigrationBody moves every figma_ table to its design_ name: it creates the design_ tables,
// copies each table's rows with explicit columns, drops the figma_ tables (children first) and
// adds the read-only views under the old names. It holds statements only; the caller owns the
// transaction.
func MigrationBody() string {
	tables := Tables()
	var b strings.Builder
	b.WriteString("PRAGMA defer_foreign_keys = ON;\n")
	b.WriteString("DROP VIEW IF EXISTS " + LegacyCoverageView + ";\n")
	b.WriteString(tablesSQL() + "\n")
	for _, t := range tables {
		cols := strings.Join(t.Columns, ", ")
		b.WriteString("INSERT INTO " + t.Name + " (" + cols + ") SELECT " + cols + " FROM " + t.Legacy + ";\n")
	}
	for i := len(tables) - 1; i >= 0; i-- {
		b.WriteString("DROP TABLE " + tables[i].Legacy + ";\n")
	}
	b.WriteString(viewsSQL())
	return b.String()
}

// MigrationSQL is MigrationBody in one transaction, as an agent runs it by hand.
func MigrationSQL() string {
	return "PRAGMA busy_timeout = 5000;\nBEGIN IMMEDIATE;\n" + MigrationBody() + "\nCOMMIT;"
}

// OriginRebuildBody rebuilds design_requirements and its child design_trace with the current
// CHECK, which takes OriginNotInDesign (ACG-76); CREATE TABLE IF NOT EXISTS leaves an older
// table's CHECK as it was. The trace is set aside and dropped first, so dropping the
// requirements cascades into nothing; every row is copied back with explicit columns. It holds
// statements only; the caller owns the transaction.
func OriginRebuildBody() string {
	req, trace := table("design_requirements"), table("design_trace")
	reqCols, traceCols := strings.Join(req.Columns, ", "), strings.Join(trace.Columns, ", ")
	const suffix = "_before_acg76"
	return "PRAGMA defer_foreign_keys = ON;\n" +
		"CREATE TABLE " + trace.Name + suffix + " AS SELECT " + traceCols + " FROM " + trace.Name + ";\n" +
		"CREATE TABLE " + req.Name + suffix + " AS SELECT " + reqCols + " FROM " + req.Name + ";\n" +
		"DROP TABLE " + trace.Name + ";\n" +
		"DROP TABLE " + req.Name + ";\n" +
		tablesSQL() + "\n" +
		"INSERT INTO " + req.Name + " (" + reqCols + ") SELECT " + reqCols + " FROM " + req.Name + suffix + ";\n" +
		"INSERT INTO " + trace.Name + " (" + traceCols + ") SELECT " + traceCols + " FROM " + trace.Name + suffix + ";\n" +
		"DROP TABLE " + req.Name + suffix + ";\n" +
		"DROP TABLE " + trace.Name + suffix + ";"
}

// table is the item table of that name; it panics on a name Tables does not list.
func table(name string) RecordTable {
	for _, t := range Tables() {
		if t.Name == name {
			return t
		}
	}
	panic("design: no table " + name)
}

// Execer is what MigrateTx needs; *sql.Tx and *sql.Conn satisfy it.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// pendingBody is the migration a store needs, or "": the figma_ move (whose new tables already
// take both origins), else the ACG-76 rebuild of an old design_requirements.
func pendingBody(ctx context.Context, q Execer) (string, error) {
	need, err := needsMigration(ctx, q)
	if err != nil {
		return "", err
	}
	if need {
		return MigrationBody(), nil
	}
	var n sql.NullInt64
	err = q.QueryRowContext(ctx, OriginCheck).Scan(&n)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if n.Valid && n.Int64 == 0 {
		return OriginRebuildBody(), nil
	}
	return "", nil
}

func needsMigration(ctx context.Context, q Execer) (bool, error) {
	var typ string
	err := q.QueryRowContext(ctx, MigrationCheck).Scan(&typ)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return typ == "table", nil
}

// MigrateTx migrates inside the caller's transaction and reports whether it did. It makes no
// backup: the caller owns that.
func MigrateTx(ctx context.Context, q Execer) (bool, error) {
	body, err := pendingBody(ctx, q)
	if err != nil || body == "" {
		return false, err
	}
	if _, err := q.ExecContext(ctx, body); err != nil {
		return false, migrateError(ctx, q, err)
	}
	return true, nil
}

// violationLimit is how many offending rows an error lists.
const violationLimit = 5

// migrateError wraps a failed migration; when the figma_ tables hold rows that break a foreign
// key it lists the first few (table, rowid and parent table) so the data can be fixed.
func migrateError(ctx context.Context, q Execer, err error) error {
	var found []string
	for _, t := range Tables() {
		var list sql.NullString
		row := q.QueryRowContext(ctx, `SELECT group_concat(rowid || ' -> ' || parent, ', ') FROM (SELECT rowid, parent FROM pragma_foreign_key_check(?) LIMIT ?)`, t.Legacy, violationLimit)
		if row.Scan(&list) == nil && list.Valid && list.String != "" {
			found = append(found, t.Legacy+" (rowid -> parent: "+list.String+")")
		}
		if len(found) >= violationLimit {
			break
		}
	}
	if len(found) == 0 {
		return fmt.Errorf("design: migrate store: %w", err)
	}
	return fmt.Errorf("design: migrate store: %w; the legacy tables break foreign keys, fix these rows first: %s", err, strings.Join(found, "; "))
}

// Migrate moves a store from the figma_ tables to the design_ tables, or rebuilds a
// design_requirements made before ACG-76, in one transaction. It
// first writes a backup beside the store (storePath + BackupSuffix, then .1, .2, ...) and
// returns its path; a store that needs nothing gets "" and no backup. The backup is taken
// before the migration's transaction begins, so a write another process commits in between is
// in the store but not in the backup; the migration itself stays atomic.
func Migrate(ctx context.Context, db *sql.DB, storePath string) (backup string, err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return "", fmt.Errorf("design: migrate store: %w", err)
	}
	defer conn.Close()
	body, err := pendingBody(ctx, conn)
	if err != nil {
		return "", fmt.Errorf("design: migrate store: %w", err)
	}
	if body == "" {
		return "", nil
	}
	// Two processes can pick the same free name; the one whose VACUUM INTO then finds the file
	// taken moves to the next name, a bounded number of times.
	for attempt := 0; ; attempt++ {
		backup, err = freeBackupName(storePath)
		if err != nil {
			return "", err
		}
		_, err = conn.ExecContext(ctx, "VACUUM INTO ?", backup)
		if err == nil {
			break
		}
		// Another process may have migrated the store since the check.
		if still, cerr := pendingBody(ctx, conn); cerr == nil && still == "" {
			return "", nil
		}
		if _, statErr := os.Lstat(backup); statErr != nil || attempt >= 4 {
			return "", fmt.Errorf("design: back up store: %w", err)
		}
	}
	if _, err := os.Stat(backup); err != nil {
		return "", fmt.Errorf("design: back up store: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout = 5000;\nBEGIN IMMEDIATE;\n"+body+"\nCOMMIT;"); err != nil {
		_, _ = conn.ExecContext(ctx, "ROLLBACK")
		if still, cerr := pendingBody(ctx, conn); cerr == nil && still == "" {
			// Another process migrated first and holds the real backup; drop this run's copy.
			_ = os.Remove(backup)
			return "", nil
		}
		return backup, migrateError(ctx, conn, err)
	}
	return backup, nil
}

// freeBackupName is the first of storePath+BackupSuffix, then .1, .2, ... that does not exist.
func freeBackupName(storePath string) (string, error) {
	name := storePath + BackupSuffix
	for i := 1; ; i++ {
		_, err := os.Lstat(name)
		if os.IsNotExist(err) {
			return name, nil
		}
		if err != nil {
			return "", fmt.Errorf("design: back up store: %w", err)
		}
		name = fmt.Sprintf("%s%s.%d", storePath, BackupSuffix, i)
	}
}
