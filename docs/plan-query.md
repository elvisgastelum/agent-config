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

## New record ids

A row inserted without an id, or with a `NULL` id, gets a new id made from the time and
randomness, so two branches that each add records never create the same record file. Ids are
short and sort in the order they were made. An id given in the statement is kept, and rows that
already exist keep theirs (`E1`, `T1`, `56`).

- `facts`, `decisions`, `findings`, `figma_gates` and `figma_gaps` (`INTEGER` ids): a positive
  63-bit integer, the Unix time in milliseconds in the high 44 bits over 19 random bits, such as
  `942389067899233545`. The schema does not change.
- `epics`, `tickets`, `figma_designs`, `figma_elements` and `figma_requirements` (`TEXT` ids): 14
  lowercase base32 characters (`0-9a-z` without `i`, `l`, `o`, `u`), 9 for the time and 5 random,
  such as `1ma0kqa0cah824`.
- `plan`, `blocks`, `ticket_sessions`, `figma_tracks`, `figma_states` and `figma_trace` keep the keys
  the statement gives them.

This works for `VALUES` and `SELECT` sources, a leading `WITH`, an `INSERT` without a column list,
`DEFAULT VALUES`, upserts and `INSERT OR ...`/`REPLACE`. `RETURNING id` prints the id the row got:

```
$ agi query "INSERT INTO decisions (topic, question, answer, decided_by) VALUES ('t', 'q', 'a', 'user') RETURNING id"
id
------------------
942389067899233545
changed 1 row
```

Ids above 2^53 are exact everywhere: in `--json` output, in the record files and through
`agi plan export`, `agi plan import` and a cache rebuild.

Older stores are upgraded first with the `loop.StoreMigration` columns and tables (`pr_url`,
`merged_at`, `ticket_sessions`). The upgrade only adds, so it stays even when the statement then
fails.

## What is refused

- more than one statement;
- `ATTACH`, `DETACH`, `VACUUM` (including `VACUUM INTO`), `load_extension` and the file functions;
- `CREATE`, `DROP`, `ALTER`, `REINDEX`, `ANALYZE` (on a JSON plan, see the schema rule below);
- `BEGIN`, `COMMIT`, `SAVEPOINT` and the other transaction statements;
- pragma writes, and pragmas other than the schema-query ones and a few readable settings;
- writes to `sqlite_*` tables or to another database.

A missing `plan.sqlite` of a plan stored as SQLite is never created. A JSON plan's cache is built
from its records (see JSON plans).

## JSON plans

A plan stored as JSON records has its records (`plan.json` and one file per record) in the current
checkout's `.plans/<MM-yyyy>/<slug>/`. Its `plan.sqlite` is a cache. The cache always lives in the
main checkout, so every worktree shares it. It is gitignored and marked as a cache.

Every `agi query` on a JSON plan takes the cache's write lock first (`BEGIN IMMEDIATE`, waiting up
to 5 seconds), so one writer runs at a time across checkouts.

The cache stores two hashes in its own `agi_cache` table: the hash of the record files it was built
from, and the hash of its plan rows rendered as records.

- A missing cache is built from the records, marked and hashed.
- When the record files changed (a pull, a branch switch, an edit by hand) and the cache did not
  diverge, the cache is rebuilt silently from the records. Its local progress is kept:
  `tickets.status`, `tickets.pr_url`, `epics.pr_url`, `epics.merged_at` and `ticket_sessions`.
- A cache whose plan rows no longer match its stored hash was changed outside agi (it diverged).
  A cache with no stored hash is never rebuilt either. In both cases `agi query` stops. Run
  `agi plan export --plan <name>` to keep the cache's rows (it writes them to the records), or
  `agi plan import --plan <name>` to rebuild the cache from the records. Both commands mark the
  cache and store its hashes.

Writes run with the same refusals, transaction and foreign key check as on a SQLite plan. Then only
the record files whose rows changed, were added or were deleted are written, each through a temp
file and a rename. The other record files keep their bytes and modification time. Progress columns
and `ticket_sessions` are written to the cache only, never to a JSON file.

If anything fails (the statement, the foreign key check, a temp write, a rename, the hash update or
the commit), no record file changes and the cache stays as it was. A write is refused when a record
file's name does not match its id; `agi plan export` renames them.

Schema belongs to agi on a JSON plan. `CREATE TABLE IF NOT EXISTS` and `CREATE VIEW IF NOT EXISTS`
equal to a table or view of the plan or figma schema are accepted and change nothing. Every other
`CREATE`, `ALTER` or `DROP` is refused. The `agi_cache` table cannot be written.

`agi plan export` and `agi plan import` on a JSON plan take the same write lock and do their work in
one transaction, so a concurrent `agi query` cannot interleave.

Recovery: if the process crashes between the file renames and the cache commit, some record files
can be new and others old. The next query sees the changed records and rebuilds the cache from
that set. If the set breaks a foreign key, the query fails on the import until the files are fixed
(or `git checkout` restores them). Leftover `.*.agi-tmp-*` files in the plan directory and its
table directories are removed by the next query.

Limitation: the cache is shared by every worktree. A rebuild from a branch that lacks some tickets
or epics drops their local progress (`status`, `pr_url`, `merged_at`, `ticket_sessions`) from the
cache.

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
