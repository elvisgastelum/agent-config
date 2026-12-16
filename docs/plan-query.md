# Querying a plan

`agi query` runs one SQL statement on a plan's `plan.sqlite`.

```
agi query [--plan <name>] [--project <dir>] [--json] "<SQL>"
```

- `--plan <name>` is `<slug>` or `<month>/<slug>`; without it the only plan of the checkout is used.
- `--project <dir>` is the project directory (default: the current directory).
- `--json` prints rows as JSON instead of a table.

The SQL is exactly one argument; zero or more than one is a usage error. SQL that starts with
`-` (such as a `--` comment) goes after `--`: `agi query -- "-- note
SELECT 1"`.

## What runs

One statement.

- `SELECT`, `WITH`, `VALUES`, `EXPLAIN` and read `PRAGMA`s return rows.
- `INSERT`, `UPDATE`, `DELETE` and `REPLACE` run in one transaction with foreign keys and CHECK
  constraints on. `PRAGMA foreign_key_check` must be empty before the commit; any error rolls
  the transaction back. `RETURNING` is supported.

Older stores are upgraded first with the `loop.StoreMigration` columns and tables (`pr_url`,
`merged_at`, `ticket_sessions`). The upgrade only adds, so it stays even when the statement then
fails.

## What is refused

- more than one statement;
- `ATTACH`, `DETACH`, `VACUUM` (including `VACUUM INTO`), `load_extension` and the file functions;
- `CREATE`, `DROP`, `ALTER`, `REINDEX`, `ANALYZE`;
- `BEGIN`, `COMMIT`, `SAVEPOINT` and the other transaction statements;
- pragma writes, and pragmas other than the schema-query ones and a few readable settings;
- writes to `sqlite_*` tables or to another database.

A plan stored as JSON records (`plan.json`) is refused until the JSON backend ships. A missing
`plan.sqlite` is never created.

## Output

Table: columns are left-aligned, padded to the widest cell and separated by two spaces, under a
header and a line of dashes. `NULL` prints as `NULL`; newlines, carriage returns and tabs in
text print as `\n`, `\r` and `\t`, other control characters as `\xNN`. A write prints
`changed N rows` (`changed 1 row`), after the table when it has `RETURNING`.

```
$ agi query "SELECT id, status, pr_url FROM tickets"
id   status  pr_url
---  ------  --------
T1   done    http://t
T22  todo    NULL
```

JSON: an array of objects with the keys in column order, indented by two spaces. Integers are
exact (9007199254740993 stays 9007199254740993). A write without `RETURNING` prints
`{"changes": N}` in the same indented form. BLOB values are refused: select `hex(col)` instead.

## Exit codes

- 0: ok.
- 1: the statement failed (a constraint, a missing store).
- 2: usage error or a refused statement.
