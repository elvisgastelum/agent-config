# Querying a plan

`agi run query` runs one SQL statement on a plan: on the engine (`plan.sqlite`) of a JSON plan, or on
the `plan.sqlite` of a plan stored only as SQLite.

```
agi run query [--plan <name>] [--project <dir>] [--json] "<SQL>"
```

- `--plan <name>` is `<slug>` or `<month>/<slug>`; without it the only plan of the checkout is used.
- `--project <dir>` is the project directory (default: the current directory).
- `--json` prints rows as JSON instead of a table.

The SQL is exactly one argument; zero or more than one is a usage error. SQL that starts with
`-` (such as a `--` comment) goes after `--`: `agi run query -- "-- note
SELECT 1"`.

## What runs

One statement.

- `SELECT`, `WITH`, `VALUES`, `EXPLAIN` and read `PRAGMA`s return rows.
- `INSERT`, `UPDATE`, `DELETE` and `REPLACE` run in one transaction with foreign keys and CHECK
  constraints on. `PRAGMA foreign_key_check` must be empty before the commit; any error rolls
  the transaction back. `RETURNING` is supported.

## New record ids

agi gives a row inserted without an id, or with a `NULL` id, a new one. The facts, decisions, epics, tickets and
findings of a plan get [readable ids](plans.md#record-ids), such as `RAG-7K2MX`. An id given in the statement is refused, so
write the rows that others point to first, and read their ids with `RETURNING`:

```
$ agi run query "INSERT INTO epics (title, goal, done_when, position) VALUES ('Index', 'g', 'd', 1), ('Search', 'g', 'd', 2) RETURNING id, title"
id         title
---------  ------
RAG-M4T9C  Index
RAG-YKPVS  Search
changed 2 rows
$ agi run query "INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches) VALUES ('RAG-M4T9C', 'Read the documents', 'o', 'd', 'P2', 'reader') RETURNING id"
id
---------
RAG-7K2MX
changed 1 row
```

These ids are text, so they need quotes (`WHERE id = 'RAG-7K2MX'`), in upper case. They do not sort in the order they were made:
`ORDER BY rowid` does that. It also works in an older plan whose ids agi made.

A plan made by agi v0.37.1 or older keeps its ids (`E1`, `T1`, `56`) and goes on without readable ones. There a new id
is made from the time and randomness and sorts in the order it was made, and an id given in the statement is kept. The
`design_*` rows of every plan have such ids too:

- `facts`, `decisions`, `findings`, `design_gates` and `design_gaps`: a positive 63-bit integer, the Unix time in milliseconds in the high 44 bits over 19 random bits, such as
  `942389067899233545`. The schema does not change.
- `epics`, `tickets`, `design_designs`, `design_elements` and `design_requirements`: 14
  lowercase base32 characters (`0-9a-z` without `i`, `l`, `o`, `u`), 9 for the time and 5 random,
  such as `1ma0kqa0cah824`.
- `plan`, `blocks`, `ticket_sessions`, `design_tracks`, `design_states` and `design_trace` keep the keys
  the statement gives them.

The old `figma_*` table names remain as read-only views over the `design_*` tables.

This works for `VALUES` and `SELECT` sources, a leading `WITH`, an `INSERT` without a column list,
`DEFAULT VALUES`, upserts and `INSERT OR ...`/`REPLACE`.

Ids above 2^53 are exact everywhere: in `--json` output, in the record files and through
`agi run plan export`, `agi run plan import` and an engine rebuild.

Older stores are upgraded first with the `loop.StoreMigration` columns and tables (`pr_url`,
`merged_at`, `ticket_sessions`) and the plan's `state` column. The upgrade only adds, so it stays
even when the statement then fails.

A SQLite-format store that still has the pre-rename `figma_*` tables is migrated to the `design_*`
tables on the first query, after a backup at `<store>.before-design`. When the store file or its
folder is not writable, the query skips the migration and runs against the tables as they are: the
`figma_*` names read fine, and a `design_*` name fails with a message saying the store is in a
read-only location. Copy it somewhere writable, or run `agi run query` where it can be written.

## What is refused

- more than one statement;
- `ATTACH`, `DETACH`, `VACUUM` (including `VACUUM INTO`), `load_extension` and the file functions;
- `CREATE`, `DROP`, `ALTER`, `REINDEX`, `ANALYZE` (on a JSON plan, see the schema rule below);
- `BEGIN`, `COMMIT`, `SAVEPOINT` and the other transaction statements;
- pragma writes, and pragmas other than the schema-query ones and a few readable settings;
- writes to `sqlite_*` tables or to another database.

A missing `plan.sqlite` of a plan stored as SQLite is never created. A JSON plan's engine is built
from its records (see JSON plans).

## SQLite-only plans

The first `agi run query` of a plan stored only as SQLite migrates it: it runs `agi run plan import` on the
plan, answers from the new JSON plan and prints one note on stderr:

```
note: migrated plan <id> from SQLite to a JSON plan in <dir> (<n> records); <plan.sqlite> is its engine
```

If the import refuses (see `agi run plan import`), nothing is written and the query runs on the SQLite
store with a hint that says why:

```
hint: plan <id> is stored only as SQLite and could not be migrated (<reason>); run "agi run plan import --plan <id>" to make it a JSON plan
```

Legacy stores are found in the main checkout's `.plans` and, from a linked worktree, in that
worktree's own `.plans` (older planning runs wrote them there). A worktree's store is moved to the
main checkout once it is imported; the main checkout's store wins when both hold the same plan.

## JSON plans

A plan stored as JSON has its records (`plan.json` and one file per record, with the
[body](plans.md#bodies) beside it) and its progress events in the current checkout's `.plans/<MM-yyyy>/<slug>/`. Its `plan.sqlite` is the plan's engine. The
code and some messages call it the cache; engine and cache are the same file. It always lives in the
main checkout, so every worktree shares it. It is gitignored and marked as an engine.

Every `agi run query` on a JSON plan takes the engine's write lock first (`BEGIN IMMEDIATE`, waiting up
to 5 seconds), so one writer runs at a time across checkouts.

The engine's `agi_cache` table stores the hash of the record files it was built from (records), the
hash of what its rows and progress render to (knowledge), the format of that hash, and the checkout
it was synced with. It also lists the [dangling references](plans.md#dangling-references) that were
set aside.

- A missing engine is built from the records and events, marked and hashed.
- When the record files changed (a pull, a branch switch, an edit by hand) and the engine did not
  diverge, the engine is rebuilt silently from the records. Its progress is kept, because every
  event it has seen stays in its `agi_events` table and the events in git join them.
- The knowledge hash covers the record rows and the progress. An engine whose rows or progress no
  longer match it was changed outside agi run query (it diverged). A progress change made outside
  `agi run query` is divergence too. An engine with no stored hash is never rebuilt either. In both
  cases `agi run query` stops. Run `agi run plan import --plan <name>` to bring the engine's changes into
  the JSON plan, or delete the engine to rebuild it from the JSON plan without them.
- An engine made before progress events that holds progress stops with a message to run
  `agi run plan import --plan <name>`, which writes that progress as events.

Writes run with the same refusals, transaction and foreign key check as on a SQLite plan. Then only
the record files whose rows changed, were added or were deleted are written, each through a temp
file and a rename. The other record files keep their bytes and modification time. Each progress
change writes one new event file in `progress/events/` and the event also goes into the engine's
`agi_events` table. Writes to `agi_events` and `agi_cache` are refused.

If anything fails (the statement, the foreign key check, a temp write, a rename, the hash update or
the commit), no record or event file changes and the engine stays as it was: a failed write leaves
`progress/` and the engine as they were. A write is refused when a record file's name does not match
its id; `agi run plan import` renames them.

Schema belongs to agi on a JSON plan. `CREATE TABLE IF NOT EXISTS` and `CREATE VIEW IF NOT EXISTS`
equal to a table or view of the plan or design schema are accepted and change nothing. Every other
`CREATE`, `ALTER` or `DROP` is refused.

A table has the columns of its [optional fields](plans.md#optional-fields) while a row holds a value in
one, and for the time of a statement that names one. So `SELECT *` may or may not show them, and an
`INSERT` should always name its columns. A SQLite store in a read-only location does not get them, so
naming one there fails when the plan does not use it.

`agi run plan import` takes the same write lock and does its work in one transaction, so a concurrent
`agi run query` cannot interleave. `agi run plan export` only reads the JSON plan and the engine's events.

Recovery: if the process crashes between the file renames and the engine commit, some record files
can be new and others old. The next query sees the changed records and rebuilds the engine from
that set. A reference in that set to a record that is not there is
[set aside](plans.md#dangling-references) until the files are fixed (or `git checkout` restores
them). Leftover `.*.agi-tmp-*` files in the plan directory, its table
directories and `progress/events` are removed by the next query.

Limitation: if a commit reports a failure after it actually committed, the record and event files
are put back while the engine keeps the change. Record changes are rebuilt away by the next query,
but a progress-only event stays in the engine only.

## Output

Table: columns are left-aligned, padded to the widest cell and separated by two spaces, under a
header and a line of dashes. `NULL` prints as `NULL`; newlines, carriage returns and tabs in
text print as `\n`, `\r` and `\t`, other control characters as `\xNN`. A write prints
`changed N rows` (`changed 1 row`), after the table when it has `RETURNING`.

```
$ agi run query "SELECT id, status, pr_url FROM tickets"
id   status  pr_url
---  ------  --------
T1   done    http://t
T22  todo    NULL
```

JSON: an array of objects with the keys in column order, indented by two spaces. Integers are
exact (9007199254740993 stays 9007199254740993). A write without `RETURNING` prints
`{"changes": N}` in the same indented form. BLOB values are refused: select `hex(col)` instead.

### Set-aside warnings

When a JSON plan has a [dangling reference](plans.md#dangling-references), or changes from two branches
that break a rule of the table together, or a [body file](plans.md#bodies) that cannot be used, the
statement still runs and stderr names what was left out:

```
warning: plan 12-2026/demo: blocks T3, T22: blocker names the deleted tickets T3; the record is left out
warning: plan 12-2026/demo: tickets T1: epic_id names the missing epics E9; the field reads empty
warning: plan 12-2026/demo: the body file tickets/T3.md is left out: git has a merge conflict on it; resolve it and run git add on it
```

Stdout, also with `--json`, and the exit code stay the same. After five lines the rest is only counted
(`and 3 more`). A key or value prints on one line: characters that do not print are escaped, such as
`\x1b` and `\n`, and more than 60 characters are cut with `...`. `agi run plan import`,
`agi run plan export` and `agi run plan progress` print the same lines.

## Exit codes

- 0: ok.
- 1: the statement failed (a constraint, a missing store).
- 2: usage error or a refused statement.
