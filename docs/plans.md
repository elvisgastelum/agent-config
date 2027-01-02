# Plans

A plan is JSON: `plan.json` plus one file per record, in `.plans/<MM-yyyy>/<slug>/` of a checkout,
so it can be committed. The plan, an epic and a ticket can also have a description in Markdown, in a
file of its own (see [Bodies](#bodies)). Progress is committed too, as events (see [Progress](#progress)).

A team can keep the plans of all its code repos in one [plan repo](plan-repo.md) instead of in `.plans`. The files are the same there.

`plan.sqlite` in the main checkout is the plan's engine. It is gitignored (`.plans/.gitignore`
holds `settings.local.json` and `*.sqlite*`), `agi run query` builds it from the JSON, and every
worktree shares it. Deleting it loses nothing committed. See
[Querying a plan](plan-query.md#json-plans).

`plan.json` holds `state`: `active`, `cancelled` or `archived`. The default is `active`, and a
migration adds it to older stores. A cancelled plan stays listed and agents skip it. An archived
plan is hidden from the hub and the pickers.

## Layout

```
.plans/<MM-yyyy>/<slug>/plan.json          the plan row, without its id
.plans/<MM-yyyy>/<slug>/plan.md            the body of the plan (optional)
.plans/<MM-yyyy>/<slug>/decisions/<id>.json
.plans/<MM-yyyy>/<slug>/facts/<id>.json
.plans/<MM-yyyy>/<slug>/findings/<id>.json
.plans/<MM-yyyy>/<slug>/epics/<id>.json
.plans/<MM-yyyy>/<slug>/epics/<id>.md      the body of the epic (optional)
.plans/<MM-yyyy>/<slug>/tickets/<id>.json
.plans/<MM-yyyy>/<slug>/tickets/<id>.md    the body of the ticket (optional)
.plans/<MM-yyyy>/<slug>/blocks/<blocker>--<blocked>.json
.plans/<MM-yyyy>/<slug>/progress/events/<id>.json
```

The design source-of-truth tables follow the same pattern, one directory per table, one file per
record: `design_tracks/<scope>`, `design_designs/<id>`, `design_elements/<id>`,
`design_states/<screen_id>--<state>`, `design_requirements/<id>`,
`design_trace/<requirement_id>--<element_id>`, `design_gates/<id>` and `design_gaps/<id>`.

A plan written before the rename holds the same records in `figma_*` directories. It is read as
is, and the next export or write rewrites it as `design_*` directories and removes the `figma_*`
JSON files. A record held under both names must have identical contents, or the import fails and
names both files. `agi run query` also migrates an existing `plan.sqlite` that still has `figma_*`
tables: it first copies the store to `plan.sqlite.before-design` (ignored by git through
`*.sqlite*`), then moves the rows to the `design_*` tables.

Characters outside `A-Z a-z 0-9 . _ -` in an id are written as `%XX` in the file name. Empty ids,
`.` and `..` are refused.

## Record ids

Each fact, decision, epic, ticket and finding of a plan has an id such as `RAG-7K2MX`: the three letters of the plan, and five random
characters of `0-9A-Z` without `I`, `L`, `O` and `U`, at least one of them a letter. So an id never looks like a ticket of a
tracker, such as `FEX-2`. [`agi run find`](#agi-run-find-id---project-dir---json) says which plan has an id.

- **The letters** are the `prefix` in `plan.json`. [`agi run plan new`](#agi-run-plan-new-kind-name-request---prefix-letters---project-dir) takes them from the name of
  the plan, or from `--prefix`, and no other plan of the checkout, of its other worktrees or of its plan repo has them. They
  never change. Worktrees of a bare repository do not know of each other, so there two plans can get the same letters. Their ids
  still differ once both plans are in one checkout.
- **agi makes every id** and refuses one that a statement gives (see [New record ids](plan-query.md#new-record-ids)). No other record that this
  machine knows has it, in any plan.
- **`created_at`** is the time that agi made the record, in UTC with milliseconds. It is the order of the records, which their ids do not
  tell. In a query, `ORDER BY rowid` gives that order, also in an older plan without `created_at` whose ids agi made.
- **Two machines that do not see each other** can make the same id. With 150 new tickets on each, that happens in about 1 of
  1,500 plans. Git then reports a conflict in the record file, and the sync of a plan repo says that the file is two
  records: keep the one that is there, and insert the other one again, which gives it a new id.

A plan made by agi v0.37.1 or older has no `prefix`. It keeps its ids, and its files do not change. **agi v0.37.1 and older cannot read a plan
with a `prefix`**: they change none of its records and stop with `"prefix" is not a column of plan`, or name the table `needs agi
0.38.0 or newer`. Only their `agi run plan compact` works, and the plan reads the same after it. So update every machine before
you make a new plan that others work on.

## Format

- Keys are sorted, indent is two spaces, the file ends with a newline, and integers are written
  exactly.
- Writing unchanged records rewrites no file.
- Records removed from the store are removed from the directory.

## Progress

`tickets.status`, `tickets.pr_url`, `epics.pr_url`, `epics.merged_at` and the `ticket_sessions` rows
are a committed event log. Decision 56 (progress only in plan.sqlite) is replaced: progress is now
committed as events.

Each progress change made through `agi run query` writes one new file, `progress/events/<id>.json`, and
rewrites nothing in `progress/`:

```json
{
  "field": "status",
  "key": {
    "id": "T1"
  },
  "table": "tickets",
  "time": "2026-12-17T10:00:00.000Z",
  "value": "done"
}
```

- Ids come from the same generator as new record ids (time plus randomness), so they sort in the
  order they were made: 14 digits and lowercase letters (no `i`, `l`, `o` or `u`). Other `.json`
  names under `progress/events/` are refused. A new event's id sorts after every event already
  known, even one pulled from a machine whose clock is ahead.
- A field's current value is its newest event in id order. A field without events has the value of its
  record file, and its column default when the file does not hold it either.
- `ticket_sessions` rows: field `*` with an object of the other columns creates a row, `*` with
  `null` deletes it, and a column name changes one column.
- Deleting a ticket writes no session events, because another branch that still has the ticket keeps
  them.
- Git never conflicts on events: two branches add different file names. After a merge the newest
  event wins.
- The engine keeps every event it has seen, from any worktree. So all worktrees see a change at
  once, and a rebuild from one checkout's records keeps the events of the others.
- In `.plans` the event files stay for good. In a plan repo a person can
  [compact them](plan-repo.md#compacting-a-plan) into a snapshot.

In a plan repo, events of the table `claims` say who [claimed a ticket](plan-repo.md#claiming-a-ticket). `agi run query` has no such
table; `agi run claim` shows them. The key is the `claim_id` and the `ticket_id`, and the field one of

| Field | Meaning |
| --- | --- |
| `*` | The claim. Its value is `{}`, or for a takeover `takes`, the id of the claim that it replaces, and `seen`, when that one was last seen |
| `released` | The end of the claim: `null` when its owner gave it up, or the id of the claim that it lost to |
| `seen` | The owner still works on it. Its value is `null` |

### Events on other fields

agi reads an event for every field that can change, not only for progress: every field of a record
except its key, `plan.created_at` and all fields of a decision. The record file is the base and the
newest event wins, so a title keeps its text until an event sets it. An event with the field `*` and
the value `null` is a tombstone: it deletes the record while its file stays. `*` with `{}` restores
it. A deleted record stays deleted when a later event changes one of its fields.

Fields merge one by one, so two valid changes can break a rule of the table together, such as a
deferred design element without a reason. One of the fields then keeps the value of the record file
until the next change to the record, which keeps the record as that change leaves it.

`agi run query` does not write these events in the plans of a repository: a changed record rewrites its
file and a deleted one removes it, as before. agi v0.36.0 and older refuse a plan that holds them.

### Who made a change

In a plan repo every event and every decision also says who made it and from where. Plans in a code
repo do not get these keys, because agi v0.36.0 and older refuse them.

| Key | Value |
| --- | --- |
| `actor` | The handle of the person, from `git config agi.actor`, or from git's `user.name` when that is not set. A value that is a handle (letters, digits, `-`, `_` and `.`) stays as it is; another one is converted, so `Ana López` is `ana-lopez` |
| `repo` | The code repo the change was made from, as `host/path` of its remote `origin`, without credentials. Left out when there is none |
| `session` | The id of the agent session (`T3CODE_THREAD_ID`, `CLAUDE_CODE_SESSION_ID` or `CODEX_THREAD_ID`, the first that is set). Left out outside a session |

An email address is never recorded, nor the part before its `@`, and agi does not read git's
`user.email`. A name that is an email address, or has a letter with no plain Latin form, gives no handle. When agi finds no handle it refuses the write and names the command that sets one:
`git config --global agi.actor <handle>`.

agi sets the three values of a new decision itself, whatever the SQL statement gives them, and they
never change afterwards. They are columns of `decisions` there, so an `INSERT` has to name its
columns. A deleted decision that comes back keeps them, and the event that restores it says who did
that. After an import the actor is the person who ran it.

Anyone who can push to a plan repo can write another name, so an actor is a claim and not a proof. An
event without these keys, or with a value agi would not write, reads as made by nobody known. agi
ignores event keys it does not know, so a newer agi can add some.

### Optional fields

Tickets and decisions have fields that a plan holds only once it uses them:

| Field | Value |
| --- | --- |
| `tickets.repo` | The code repo of the ticket, as `host/path` of its remote (`github.com/team/app`): no scheme, user, port or `.git`, the host in lower case. A ticket without one belongs to every repo |
| `tickets.assignee` | A handle, as in `actor` above. Never an email address |
| `tickets.points` | A whole number from 0 to 100 |
| `tickets.due_date` | A date as `YYYY-MM-DD` |
| `tickets.sprint` | `sprint-YYYY-NN`, the name of the [sprint page](sprint.md) without `.md` |
| `decisions.scope` | What the decision is about: `repo:<host/path>`, `epic:<id>` or `ticket:<id>`. Empty covers the whole plan. agi does not check that the epic or ticket exists |
| `decisions.supersedes` | The id of the older decision of the same plan that this one replaces |

A value in another form is refused, and the message names the rule. A record file leaves out a field
without a value.

**Superseding a decision.** In a plan repo a decision never changes: an `UPDATE` of one is refused, and
the message says to add a new decision with `supersedes` instead. Both stay in the plan, and when two
decisions supersede the same one, all three do. agi refuses decisions that supersede each other in a
circle. In a plan of a code repo decisions can still be edited, because planning
rewords them while it drafts.

**Tickets of several repos.** `blocks` joins tickets of one plan whatever their repo. This lists the
open tickets of a repo that nothing blocks, with those that have no repo; `w.wave = 2` lists the ones
after them:

```sql
SELECT t.id, t.title, t.status, t.repo, t.assignee FROM waves w JOIN tickets t ON t.id = w.ticket_id
WHERE w.wave = 1 AND (t.repo = 'github.com/team/app' OR t.repo IS NULL) ORDER BY t.rowid;
```

**agi v0.36.0 and older do not know these fields.** A plan that uses none keeps the files they read, and
naming the fields in a query changes nothing. Once one record of a plan in a code repo has a value in
one, they refuse the whole plan (`"repo" is not a column of tickets`, or `was changed outside agi run
query` on an engine they share) and write nothing. Update every machine before you use them. Clearing
the last value makes the plan readable for them again.

### Bodies

A body is a description in Markdown of the plan, an epic or a ticket: the file beside its record with
`.md` instead of `.json`. In a query it is the column `body` of `plan`, `epics` and `tickets`. No file
reads as NULL, an empty file as `''`.

**Writing one.** Write the file, with any editor or file tool, or set the column. Both give the same
result, and the next `agi run query` picks up a changed file. For a long text the file is simpler: it
needs no quoting, and `/planning` allows file writes under `.plans/`. Create the record first, because
its id names the file. Characters outside `A-Z a-z 0-9 . _ -` in the id are written as `%XX`, as for the
record.

```sql
UPDATE epics SET body = '# Goal

One line for each paragraph''s sentence keeps merges small.
' WHERE id = 'E1';
```

In SQL a single quote is doubled. Inside the double quotes of a shell, `$`, `` ` ``, `\` and `"` need a
`\` before them, and the planning guard may refuse the command: write the file instead. To change a
part of a body, edit the file or use `replace(body, 'old', 'new')`: an `UPDATE` with the whole text
replaces what someone else saved since you read it. When the file changes while agi is writing it, the
write is refused.

**Reading one.** Read the file, or select `body`: a table shows a line break as `\n`, and `--json` gives
the exact text. Name the columns you need, because `SELECT *` prints every body whole.

**Bytes.** agi keeps a body as it is: CRLF line ends, a missing final newline and a byte order mark stay.
A body is UTF-8 text of at most 1 MiB. Clearing it (`SET body = NULL`) removes the file, a new id renames
it, and deleting the record deletes it too. In a plan repo a deleted record keeps its files, the body
among them, and a body changes in its file and not through an event.

**Merges.** Git merges two edits of one body line by line. When both changed the same line, git stops
with a conflict and a person has to settle it. Until then agi leaves that file out:

- the body reads as NULL, and the rest of the plan works;
- a `warning:` line names the file, as for a [dangling reference](#dangling-references);
- a write to that body is refused, and so is one that deletes the record or gives it a new id. Its other
  fields can change;
- `agi run plan publish` refuses the plan.

agi sees a conflict in git's index, until `git add` marks the file as resolved, and in a line that starts
with `<<<<<<<`. A body may show such a line inside a fenced code block that is closed. A line of
`=======` is an ordinary heading.

The same happens to a file that is not UTF-8 text, is too large, or is a link or a folder, and to a `.md`
file in `epics/` or `tickets/` that has the name of no record. agi never changes or deletes such a file.
A new record cannot take its name, unless the file and the record come together with a pull.

When a body changed both in its file and in an engine that was changed outside `agi run query`, `agi run
plan import` refuses, as for any other record.

**agi v0.36.0 and older do not know bodies.** They ignore the files: they neither show, change nor delete
them, so a ticket they delete leaves its body behind. An engine that holds a body they refuse, with `was
changed outside agi run query`, and write nothing. A plan without bodies stays as it was.

### Dangling references

A record can name one that is not there, for example when one branch deletes a ticket and another adds
a block on it. agi then reads the rest of the plan and sets the reference aside:

- A field that may be empty (such as `tickets.epic_id` or `findings.ticket_id`) reads as NULL.
- Otherwise (such as a block) the whole record is left out.

The files are not changed, and the reference is back as soon as the record it names is. Setting such a
field to NULL again changes nothing; set it to another record. A new record cannot take the id of one
that is left out.

`agi run query`, `agi run plan import`, `agi run plan export` and `agi run plan progress` name each
reference that is set aside in a [warning on stderr](plan-query.md#set-aside-warnings), and the plan
page shows how many there are. `agi run plan publish` still refuses a
reference to a record that no file holds.

## `agi run plan`

In a terminal, `agi run plan` opens the hub: the checkout's plans, each with a `[JSON]`, `[SQLite]` or
`[JSON + SQLite]` badge, its state, a progress bar with a percentage, and when it was updated.

- `s` sorts, `r` reverses, `/` filters and `f` filters by state. Archived plans are hidden by
  default.
- `enter` opens the plan page: overall progress, the epics, the waves worked out from the
  dependencies, and the to-do list.
- `a` opens the actions: edit the plan, set a ticket's status, export, cancel, archive or
  reactivate, and delete. Delete asks you to type the slug; committed files come back from git. The
  engine and its `plan.sqlite.before-design` backups go too and do not come back. On a `[SQLite]`
  plan, "Import as JSON" comes first.

Without a terminal, bare `agi run plan` is a usage error (exit 2).

## `agi run plan new <kind> <name> "<request>" [--prefix <letters>] [--project <dir>]`

Starts a JSON plan in `.plans/<MM-yyyy>/<name>/` of the checkout (`MM-yyyy` is the current month).
It writes `plan.json`: the title is `<name>`, the kind, the request, status `interview` and
state `active`.

- `kind` is `fix`, `ticket`, `feat`, `epic` or `project`.
- `name` is a short kebab-case slug. A name that any existing plan already uses, in any month, is
  refused.
- `--prefix` is the three letters that start the [ids](#record-ids) of the plan, in any letter case. Letters that another plan has are
  refused, and so is `PRD`, which starts the ids of PRDs. Without it agi makes them from the name: `rag` gives `RAG`, `team-sync`
  `TES` and `import-csv-files` `ICF`, or others close to them when a plan has those.
- `tracker` is `kaneo` when the tracking resolves to kaneo in the plan settings (global, then repo,
  then personal; see [settings](settings.md)), otherwise `store`.
- It adds the lines `settings.local.json` and `*.sqlite*` to `.plans/.gitignore` when they are
  missing. It also builds the engine, `plan.sqlite`, by which the other worktrees know the name and the
  letters. A second `agi run plan new` in the repository waits until the first has ended.
- An invalid kind, name, prefix or empty request is a usage error (exit 2). A duplicate name exits 1.
- Put a request that starts with `-` after `--`.

```
$ agi run plan new feat import-csv "Import CSV exports from the billing page"
created 12-2026/import-csv in /work/app/.plans/12-2026/import-csv (tracker kaneo, ids IMC-...)
```

## `agi run plan import [--plan <name>] [--project <dir>]`

One step from a legacy SQLite plan to a JSON plan in the current checkout: it writes the records,
writes every progress value as events, and marks the SQLite file as the engine.

Run again on a JSON plan whose engine was changed outside `agi run query` (for example by an SQLite tool),
it brings those changes into the JSON plan: record files are rewritten, and progress
becomes new events, newer than the existing ones.

It refuses, and writes nothing, in two cases:

- the JSON records also changed since the engine was synced;
- a `plan.json` is already there that the engine never synced with and that differs.

It also refuses a repeated id (naming both files), unknown keys, and records that reference missing
rows. Record files whose names do not match their ids are renamed. If a table it does not know holds
rows, it refuses and names those tables. It also refuses two ids of one table that differ only in
letter case (their files would collide on Windows and macOS). Names such as `CON`, `NUL` or `COM1`
and a trailing `.` are percent-escaped in the file name.

An engine made before progress events, by an earlier build, may hold progress the JSON plan has
never seen. If the JSON records changed since that engine last synced (a pull, for example), the
engine's progress becomes events first and the newer JSON records replace the engine's. Those
events are newer than the event files already in the checkout, which stay in the log.

A checkout that does not have the plan's `plan.json` while its SQLite file is already a JSON plan's
engine (the plan was imported in another checkout whose branch is not here) is refused: run agi
from a checkout whose branch has the `plan.json`, or merge that branch.

Output:

```
imported <plan>: <n> records and <n> new progress events to <dir> (<n> written, <n> removed); <plan.sqlite> is its engine
imported <plan>: nothing to import, the JSON plan in <dir> is in sync
```

A legacy store found in a linked worktree's own `.plans` (older planning runs wrote it there instead
of the main checkout) is imported into that worktree, and the SQLite file then moves to the main
checkout, where it is the engine every worktree shares, with its `plan.sqlite.before-design`
backups. It stays in place if the main checkout already has a `plan.sqlite` for the plan or the move
fails.

`agi run plan` (the hub) and the first `agi run query` of a SQLite-only plan run this import on their own;
a plan whose import is refused stays SQLite-only and keeps working.

In a terminal with no flags it opens the import picker. A plan's status there is `not imported`,
`imported · in sync`, `imported · SQLite has newer changes` or `imported · JSON and SQLite both
changed`.

## `agi run plan export [--plan <name>] [--project <dir>] [--out <file>]`

Writes a JSON plan as a standalone SQLite file, by default
`.plans/<MM-yyyy>/<slug>/export.sqlite` (gitignored). It holds the records and the progress its
events fold to.

The file is marked as an export: its own application id, the time, and the hash of the JSON plan it
was made from. The hub and the picker show `exported <date> · up to date` or `outdated`. An export
is never listed as a plan and never used as an engine.

It refuses:

- a plan stored only as SQLite (import it first);
- the engine's path, and any file named `plan.sqlite`;
- an existing file that is not an export;
- an `--out` that is a directory.

Output:

```
exported <plan>: <n> records and <n> progress events to <file>
```

In a terminal with no flags it opens the export picker.

`--plan` takes `<slug>` or `<MM-yyyy>/<slug>`. It may be left out when there is only one plan.

Any flag, or no terminal, gives the scripted behavior. Agents never get a TUI.

## `agi run plan publish [--plan <name>] [--project <dir>] [--to upstream|origin]`

Plain git always works. Plan text is JSON and Markdown under `.plans/<MM-yyyy>/<slug>/`, so commit and push it
like code: `git add .plans/<MM-yyyy>/<slug> && git commit && git push`. `*.sqlite*` and
`settings.local.json` stay ignored.

`agi run plan publish` is optional. It runs the checks below, then makes one commit holding only the
plan directory and pushes it.

The checks run in order. Each refusal names the file and its kind, never prints a secret, and
leaves HEAD, the index and the working tree as they were:

1. Plan: the plan must be JSON. A SQLite-only plan needs `agi run plan import`.
2. Branch: be on a branch, not a detached HEAD, with no merge, rebase, cherry-pick or revert in
   progress. A push target must exist.
3. Clean tree: no changes, staged or untracked, outside the plan directory. The one exception is
   `.plans/.gitignore`, untracked or modified: it is included in the same commit and still
   secret-scanned. It must be a regular file; a symlink, another special file or a deletion
   refuses.
4. Schema: the record and event files load into a fresh plan store, as `agi run plan export` does,
   including its foreign key check. No [body](#bodies) is left out.
5. Foreign keys: when the plan has a SQLite working copy, `PRAGMA foreign_key_check` runs on it.
6. Files: no `*.sqlite*` or `settings.local.json` in the plan directory's committed files.
7. Secrets: the files the commit adds or changes hold none of the tokens stored by `agi` and match
   none of the patterns below.

The secret patterns, defined once in `Patterns` (`internal/secretscan/secretscan.go`) and used for the [plan repo](plan-repo.md#secrets) too:

- GitHub tokens: `ghp_`, `gho_`, `ghu_`, `ghs_`, `ghr_`, `github_pat_`.
- GitLab tokens: `glpat-`.
- AWS access key ids: `AKIA` or `ASIA` followed by 16 characters.
- Slack tokens: `xoxa-`, `xoxb-`, `xoxp-`, `xoxr-`, `xoxs-`, and webhook URLs on `hooks.slack.com/services/`.
- `sk-` API keys (OpenAI, Anthropic `sk-ant-`) that contain a digit.
- PEM and PGP private key blocks (`-----BEGIN ... PRIVATE KEY-----`).
- `Bearer` and `Authorization:` header values of 16 or more characters that contain a digit.

Push target:

- With no upstream, the branch is pushed to `origin` under the same name and set as the upstream.
  With no `origin` remote, it refuses before committing.
- When the upstream is `origin/<same branch>`, it pushes there without asking.
- When the upstream is elsewhere, in a terminal `agi` asks where to push. It explains that origin is
  the repository's default remote and that the upstream is the remote branch this branch tracks,
  which can be on another remote, such as a fork. The options are upstream, origin and cancel;
  cancel changes nothing. The question comes after all the checks and before the commit, so a plan
  with nothing to publish never asks.
- `--to upstream` or `--to origin` answers the question, also in a terminal. With no terminal and no
  `--to`, it refuses. Like the question, that refusal comes after the checks and before the commit,
  so a plan with nothing to publish exits 0 without asking or refusing. `--to upstream` with no
  upstream refuses.
- Pushing to origin does not change the branch's upstream.
- With an upstream but no `origin` remote, it pushes to the upstream, and `--to origin` refuses.

The upstream's remote may be a URL or a path instead of a remote name. Every message prints the
remote with URL credentials redacted.

The first publish in a repository usually meets an untracked `.plans/.gitignore`, which keeps
`plan.sqlite` out of git. It is committed with the plan, in the same commit.

The commit title is `plan: publish <MM-yyyy>/<slug>`. Git hooks and commit signing apply as for any
commit. If a hook changes the files so the commit differs from what the checks scanned, publish
undoes its commit, pushes nothing and refuses on the `hooks` check; commit the plan with plain git,
or let the hook's changes land first and publish again.

With no plan changes, it says so, commits and pushes nothing, and exits 0. When only
`.plans/.gitignore` changed, it is committed and pushed on its own.

If the push fails after the commit, the commit stays on the branch. It prints the retry command
`git push <remote> HEAD:<ref>`, naming the chosen remote, and exits 1. When the branch had no
upstream, the retry is `git push --set-upstream <remote> HEAD:<ref>`, since the push also sets the
upstream.

If the commit is made but syncing the index entries (`git reset -q -- <plan dir>`, plus
`.plans/.gitignore` when the commit included it) fails, publish still pushes, then exits 1 with a
message that says the plan was committed as `<short sha>`, whether it was pushed, and to run that
`git reset` so the index matches the commit; otherwise the next `git commit` would undo the publish.
If the push failed too, the message also gives the `git push <remote> HEAD:<ref>` retry, with
`--set-upstream` when the branch had no upstream.

## `agi run find <id> [--project <dir>] [--json]`

Finds a ticket, an epic, a decision, a fact or a finding by its id, in any letter case, or a ticket or an epic by its number in the
tracker. It looks in every plan of `.plans` and of the plan repo, also in archived and cancelled ones, and writes nothing.

```
$ agi run find rag-7k2mx
RAG-7K2MX  ticket  todo  Read the documents
  plan   12-2026/rag (active), .plans
  epic   RAG-M4T9C  Index
  file   .plans/12-2026/rag/tickets/RAG-7K2MX.json
```

- Plans without [readable ids](#record-ids) can have equal ids, and then it lists every match.
- `--json` prints a list, `[]` for nothing. Each record has `id`, `kind` (`ticket`, `epic`, `decision`, `fact` or `finding`), `title`,
  `status` (of a ticket or a finding), `plan`, `state` (of the plan), `repo` (the plan repo, or `""` for `.plans`), `epic` (of a ticket) and `file`.
- It exits 1 when no plan has the id. The message says where it looked, and which plan has the letters of the id: it can be on another branch.
- A plan that it cannot read gets a `warning:` line, and the others are still searched.

## Writes and `agi run query`

`agi run query` on a JSON plan writes the record files and the progress events itself. The `/planning`,
`/brief` and `/continue` actions and their agents read and write a plan only through `agi run query` (and
`agi run plan`), never the engine (since epic RIG-149). Anything else that writes the engine directly
(for example a person running an SQLite tool on `plan.sqlite`) is divergence: `agi run query` then stops
until `agi run plan import` brings it into the JSON plan, or the engine is deleted. After pulling someone else's records or events, `agi run query` rebuilds the engine
by itself.

## Exit codes

- `0`: ok
- `1`: failure
- `2`: usage error
