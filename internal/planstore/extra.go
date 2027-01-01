package planstore

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The columns of Kind.Extra are not in the plan schema, because agi v0.36.0 and older refuse a record
// that holds one and share the engine of a plan in a code repo, whose every column they write to the
// record files. So a table has its extra columns only while a record of it holds a value in one, or
// while a statement that names one runs, and a NULL is left out of the file. A plan that uses none keeps
// the files and the engine v0.36.0 reads. A plan with Plan.FieldEvents always has them, as nothing
// that old may open it.

// repoRule is the SQL that holds when expr is a repo as products.RemoteKey returns it ("host/path"),
// of a host with only ASCII letters, digits, ".", "_" and "-".
func repoRule(expr string) string {
	return strings.ReplaceAll(`(length(REPO) <= 512 AND instr(REPO, char(0)) = 0 AND instr(REPO, '/') > 2`+
		` AND substr(REPO, 1, instr(REPO, '/') - 1) NOT GLOB '*[^a-z0-9._-]*'`+
		` AND REPO NOT GLOB '*[?#\@]*' AND REPO NOT GLOB '*[' || char(1) || '-' || char(32) || char(127) || ']*'`+
		` AND '/' || REPO || '/' NOT GLOB '*//*' AND '/' || REPO || '/' NOT GLOB '*/./*' AND '/' || REPO || '/' NOT GLOB '*/../*'`+
		` AND REPO NOT GLOB '*.git')`, "REPO", expr)
}

// extraColumns are the definitions of the Kind.Extra columns by "table.column". The name of a
// constraint is what SQLite reports when a value breaks it. An engine is shared with other releases,
// so a rule may use only what SQLite itself has.
var extraColumns = map[string]string{
	"plan.body":         "TEXT",
	"epics.body":        "TEXT",
	"tickets.body":      "TEXT",
	"decisions.actor":   "TEXT",
	"decisions.repo":    "TEXT",
	"decisions.session": "TEXT",
	"decisions.scope": `TEXT CONSTRAINT "decisions.scope is repo:<host/path>, epic:<id> or ticket:<id>, or NULL for the whole plan" CHECK (` +
		`instr(scope, char(0)) = 0 AND (scope GLOB 'epic:?*' OR scope GLOB 'ticket:?*' OR (scope GLOB 'repo:*' AND ` + repoRule("substr(scope, 6)") + `)))`,
	// An id grows with time, so a chain of decisions can never close into a cycle.
	"decisions.supersedes": `INTEGER REFERENCES decisions(id) CONSTRAINT "decisions.supersedes is the id of an older decision" CHECK (supersedes < id)`,
	"tickets.repo":         `TEXT CONSTRAINT "tickets.repo is host/path, such as github.com/team/app" CHECK (` + repoRule("repo") + `)`,
	"tickets.assignee": `TEXT CONSTRAINT "tickets.assignee is a handle (letters, digits, -, _ and .), never an email address" CHECK (` +
		`length(assignee) BETWEEN 1 AND 64 AND instr(assignee, char(0)) = 0 AND assignee NOT GLOB '*[^A-Za-z0-9_.-]*' AND assignee NOT GLOB '[.-]*' AND assignee NOT GLOB '*[.-]')`,
	"tickets.points": `INTEGER CONSTRAINT "tickets.points is a whole number from 0 to 100" CHECK (points IS NULL OR (typeof(points) = 'integer' AND points BETWEEN 0 AND 100))`,
	"tickets.due_date": `TEXT CONSTRAINT "tickets.due_date is a date as YYYY-MM-DD" CHECK (` +
		`due_date GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]' AND date(due_date) IS due_date)`,
	"tickets.sprint": `TEXT CONSTRAINT "tickets.sprint is sprint-YYYY-NN, as its page is named" CHECK (` +
		`sprint GLOB 'sprint-[0-9][0-9][0-9][0-9]-[0-9][0-9]' AND sprint NOT GLOB '*-00')`,
}

// needsExtra reports whether the records or the fields of f hold an extra column of the Kind, also as
// NULL, or a record has a body.
func needsExtra(recs []record, f folded, k Kind) bool {
	holds := func(vals map[string]any) bool {
		return slices.ContainsFunc(k.Extra, func(c string) bool { _, ok := vals[c]; return ok })
	}
	return slices.ContainsFunc(recs, func(r record) bool { return r.kind.Table == k.Table && (r.body != nil || holds(r.vals)) }) ||
		slices.ContainsFunc(slices.Collect(maps.Values(f.fields[k.Table])), func(ff foldedField) bool { return holds(ff.values) })
}

// namesExtra reports whether the statement names an extra column of the Kind, quoted or not.
func namesExtra(k Kind, toks []token) bool {
	return slices.ContainsFunc(toks, func(t token) bool {
		return t.text[0] != '\'' && slices.Contains(k.Extra, strings.ToLower(identName(t)))
	})
}

// ensureExtra adds the missing extra columns to the table of every Kind that want accepts, and
// reports whether it added any.
func ensureExtra(ctx context.Context, q querier, want func(Kind) bool) (added bool, err error) {
	for _, k := range Kinds() {
		if len(k.Extra) == 0 || !want(k) {
			continue
		}
		cols, err := tableColumns(ctx, q, k.Table)
		if err != nil {
			return false, fmt.Errorf("planstore: read %s: %w", k.Table, err)
		}
		if len(cols) == 0 {
			continue // no such table: what uses it reports that
		}
		for _, c := range k.Extra {
			if slices.Contains(cols, c) {
				continue
			}
			if _, err := q.ExecContext(ctx, "ALTER TABLE "+quote(k.Table)+" ADD COLUMN "+quote(c)+" "+extraColumns[k.Table+"."+c]); err != nil {
				return false, fmt.Errorf("planstore: add %s.%s: %w", k.Table, c, err)
			}
			added = true
		}
	}
	return added, nil
}

// everyKind is ensureExtra's want for a plan with Plan.FieldEvents.
func everyKind(Kind) bool { return true }

// dropUnusedExtra drops the extra columns of every table where no row holds a value in one. A plan with readable ids
// keeps them: an agi that does not know them cannot use its engine anyway.
func dropUnusedExtra(ctx context.Context, q querier) error {
	if readable, err := isReadable(ctx, q); err != nil || readable {
		return err
	}
	for _, k := range Kinds() {
		if len(k.Extra) == 0 {
			continue
		}
		cols, err := tableColumns(ctx, q, k.Table)
		if err != nil {
			return fmt.Errorf("planstore: read %s: %w", k.Table, err)
		}
		cols = slices.DeleteFunc(cols, func(c string) bool { return !slices.Contains(k.Extra, c) })
		if len(cols) == 0 {
			continue
		}
		var used bool
		if err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+quote(k.Table)+" WHERE coalesce("+strings.Join(quoteAll(cols), ", ")+", NULL) IS NOT NULL)").Scan(&used); err != nil {
			return fmt.Errorf("planstore: read %s: %w", k.Table, err)
		}
		if used {
			continue
		}
		for _, c := range cols {
			if _, err := q.ExecContext(ctx, "ALTER TABLE "+quote(k.Table)+" DROP COLUMN "+quote(c)); err != nil {
				return fmt.Errorf("planstore: drop %s.%s: %w", k.Table, c, err)
			}
		}
	}
	return nil
}

// hasExtra reports whether a table has an extra column.
func hasExtra(ctx context.Context, q querier) (bool, error) {
	for _, k := range Kinds() {
		if len(k.Extra) == 0 {
			continue
		}
		cols, err := tableColumns(ctx, q, k.Table)
		if err != nil {
			return false, fmt.Errorf("planstore: read %s: %w", k.Table, err)
		}
		if slices.ContainsFunc(cols, func(c string) bool { return slices.Contains(k.Extra, c) }) {
			return true, nil
		}
	}
	return false, nil
}

// extra reports whether a file of the Kind leaves the column out when it is NULL.
func (k Kind) extra(c string) bool { return c == k.Readable || slices.Contains(k.Extra, c) }

// showExtra returns the values of a rendered row of the Kind with the extra columns its file leaves out.
func (k Kind) showExtra(vals map[string]any) map[string]any {
	for _, c := range k.Extra {
		if _, ok := vals[c]; !ok {
			vals[c] = nil
		}
	}
	return vals
}

// hideExtra is the opposite of showExtra.
func (k Kind) hideExtra(vals map[string]any) map[string]any {
	for c, v := range vals {
		if v == nil && k.extra(c) {
			delete(vals, c)
		}
	}
	return vals
}
