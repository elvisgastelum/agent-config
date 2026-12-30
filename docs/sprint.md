# The sprint commands

`agi run sprint next` and `agi run sprint tally` are the mechanical half of the `/sprint` action: `next` names the next sprint page and says where its capacity comes from, `tally` adds up the points of a sprint from the tracker's data. The `/sprint` action does the rest (asking, writing the page, publishing).

The sprint catalog item (the `/sprint` action) is stable: `agi catalog` lists it on every channel, and `agi install sprint` and `agi uninstall sprint` add and remove it like any other item. The `agi run sprint` commands need the sprint item installed. Uninstalling sprint keeps `products.json`, the sprint pages and the roadmap: they are your data.

These commands are Go-only. TypeScript agent-config 0.26 has no counterpart, so no golden recorded from it covers them; their goldens are Go's own output, reviewed by hand (see [Goldens](#goldens)).

## Sprint pages

The sprint pages and the roadmap live in `company.path` of `products.json` (see [products.md](products.md)), directly in that folder: one file per sprint, and one `roadmap.md`. The layout is flat: there are no year folders and no config keys that move the pages or the roadmap elsewhere.

`/sprint` still uses `products.json` and the company folder, but agi no longer writes that file: `agi run company set` and
`agi run products add|set|remove` are [gone](products.md#commands). Where a message of `/sprint` names one of them, edit
the file [by hand](products.md#productsjson). In a repository that is connected to a plan repo, `agi run products list`
prints the products of the plan repo, while `agi run sprint` and the sprint guard still read `products.json`.

```
<company.path>/sprint-YYYY-NN.md
<company.path>/roadmap.md
```

`YYYY` is the four-digit year and `NN` the two-digit number of the sprint in that year, from `01` to `99`. Numbering restarts at `01` every year.

On Claude, writes of a `/sprint` run are held to these files by the sprint guard: see [sprint-guard.md](sprint-guard.md).

Only a file whose name matches `sprint-YYYY-NN.md` exactly is a numbered page. Any other file is ignored by both rules below: a pilot page (`sprint-pilot.md`, `sprint-2026-pilot.md`), the roadmap, sub-folders.

### Velocity frontmatter

A sprint page records its velocity in its YAML frontmatter, the block between a first line `---` and the next line `---`. agent-config reads two keys, written by `/sprint` when it closes a sprint from the output of `agi run sprint tally`:

| key | value | meaning |
| --- | --- | --- |
| `velocity_done` | whole number ≥ 0 | Points done when the sprint closed (`points.done` of `agi run sprint tally --json`). |
| `velocity_in_progress` | whole number ≥ 0 | Points still in progress when the sprint closed (`points.in_progress`). Informational; `next` does not use it. |

```markdown
---
velocity_done: 13
velocity_in_progress: 5
---
```

A page *has velocity* when `velocity_done` is present. Other frontmatter keys are ignored. A page without frontmatter, or whose first `---` is never closed, has no velocity; a leading UTF-8 byte order mark is ignored. A `velocity_done` or `velocity_in_progress` that is not a whole number ≥ 0 is an error (see [agi run sprint next](#agi-run-sprint-next)).

## Without company.remote

This rule belongs to the `/sprint` action, not to these commands. Its step 1.2 runs `agi run company show --json`. When `company.remote` is not set, `plan` and `close` cannot push the company pages, so the action stops them and tells the user to run `agi run company set --remote <url>`; `status` still runs, since it writes nothing. On Claude the sprint guard denies the push too: see [Push rule](sprint-guard.md#push-rule).

## agi run sprint next

```
agi run sprint next [--json]
```

Prints the label of the next sprint page and the source of its capacity.

**Label.** The year is the current local year. The number is the largest `NN` among the numbered pages of that year plus one, or `01` when that year has none: pages of earlier years never continue the numbering, so the first sprint of a new year is `01`.

**Capacity.** The numbered pages with velocity whose label sorts before the new label, oldest first:

- fewer than 3: the source is `estimate`, and `/sprint` asks for an estimate;
- 3 or more: the source is `mean_of_last_3`, the mean of `velocity_done` of the last three, rounded to one decimal.

Text output:

```
sprint-2026-04
capacity: mean of last 3: 11.7 points (sprint-2026-01: 13, sprint-2026-02: 10, sprint-2026-03: 12)
```

```
sprint-2026-01
capacity: estimate (1 of 3 sprint pages with velocity)
```

`--json`:

```json
{
  "label": "sprint-2026-04",
  "company_path": "/home/me/company",
  "capacity": {
    "source": "mean_of_last_3",
    "points": 11.7,
    "pages": [
      {"label": "sprint-2026-01", "velocity_done": 13},
      {"label": "sprint-2026-02", "velocity_done": 10},
      {"label": "sprint-2026-03", "velocity_done": 12}
    ]
  }
}
```

With `estimate`, `points` is `null` and `pages` lists every page with velocity (fewer than three, possibly none, then `[]`).

Errors, exit 1:

- `products.json` cannot be read or is invalid (the message of [products.md](products.md#validation));
- no `company` block: `error: no company location; set one with: agent-config run company set --path <dir>`;
- `company.path` cannot be read: `error: <the read error>`;
- a bad velocity value: `error: <file>: velocity_done must be a whole number of points, got "<value>"` (or `velocity_in_progress`);
- the current year already has `sprint-YYYY-99`: `error: sprint-YYYY-99 is the last sprint number of YYYY`.

## agi run sprint tally

```
agi run sprint tally [--json] < tally.json
```

Reads one JSON document on stdin and prints the points done and in progress of one sprint. It refuses to run with a terminal on stdin (exit 2): `error: run sprint tally reads its JSON from stdin; pipe it in`.

### Input

The input is built from what the Kaneo MCP server returns: `list_project_columns` for `columns`, the tasks of `list_tasks` (every column, all pages) for `tasks`, and `list_task_activity` of each task for its `activity`. Objects may be passed through as Kaneo returns them: unknown keys are ignored.

```json
{
  "sprint": "sprint-2026-01",
  "project": "ACG",
  "until": "2026-01-14T23:59:59Z",
  "columns": [
    {"slug": "to-do", "isFinal": false},
    {"slug": "in-progress", "isFinal": false},
    {"slug": "in-review", "isFinal": false},
    {"slug": "done", "isFinal": true}
  ],
  "tasks": [
    {
      "number": 3,
      "title": "Add the thing",
      "status": "done",
      "labels": [{"name": "sprint-2026-01"}, {"name": "P3"}],
      "activity": [
        {"type": "status_changed", "createdAt": "2026-01-08T10:00:00Z", "eventData": {"oldStatus": "to-do", "newStatus": "in-progress"}},
        {"type": "status_changed", "createdAt": "2026-01-10T10:00:00Z", "eventData": {"oldStatus": "in-progress", "newStatus": "done"}}
      ]
    }
  ]
}
```

| key | required | meaning |
| --- | --- | --- |
| `sprint` | yes | The sprint label; a task belongs to the sprint when one of its labels has exactly this name. |
| `project` | no | Project slug; a task is named `<project>-<number>` (`ACG-3`), or `#<number>` without it. |
| `until` | no | RFC 3339 time. When set, each task's status is the one it had at that time, replayed from its `status_changed` events; when unset, its current `status`. |
| `columns` | yes | The board's columns in board order, each with `slug` and `isFinal`. |
| `tasks[]` | yes | `number`, `title`, `status` (a column slug), `labels[].name`, and optionally `activity[]` (Kaneo activity entries; only `type: "status_changed"` with `createdAt`, `eventData.oldStatus` and `eventData.newStatus` is read). |

### Rules

1. **Sprint.** Only tasks with a label whose name equals the input's `sprint` value (`sprint-2026-01`) are counted; every other task is ignored.
2. **Epic.** A sprint task with a label named `epic` (any case) or a title starting with `Epic:` (any case) is excluded and listed as excluded.
3. **Points.** A label `P<n>` (`P1`, `P2`, `P3`, `P5`, `P8`, …) gives `n` points. With two or more different `P` labels, the task is flagged `two_p` and counted at the largest. With none, it is flagged `no_p` and counted at 0.
4. **Status.** Without `until`, the task's `status`. With `until`, the `newStatus` of its latest `status_changed` event at or before `until`; when all its events are later, the `oldStatus` of the earliest; with no events, its `status`.
5. **State.** The status names a column (an unknown slug is an error). The task is `done` when that column is final and its slug is `done`; `in_progress` when that column is neither final nor the first column; `to_do` in the first column; `other` in a final column whose slug is not `done` (for example a cancelled column). Only `done` and `in_progress` add points.

### Output

Tasks are listed by `number`. Text output:

```
sprint-2026-01: 8 points done, 5 points in progress
done         ACG-3    3  Add the thing
in progress  ACG-5    5  Wire the other thing
to do        ACG-7    2  Later
flag: ACG-9 has two P labels (P2, P3); counted at 3
flag: ACG-10 has no P label; counted at 0
excluded: ACG-1 is an epic
```

`--json`:

```json
{
  "sprint": "sprint-2026-01",
  "points": {"done": 8, "in_progress": 5},
  "tasks": [
    {"id": "ACG-3", "title": "Add the thing", "status": "done", "state": "done", "points": 3}
  ],
  "flags": [
    {"id": "ACG-9", "flag": "two_p", "labels": ["P2", "P3"], "points": 3},
    {"id": "ACG-10", "flag": "no_p", "labels": [], "points": 0}
  ],
  "excluded": [{"id": "ACG-1", "reason": "epic"}]
}
```

`tasks` holds every sprint task that is not excluded, with its effective status (the replayed one when `until` is set) and its state; `flags` and `excluded` are `[]` when empty; `labels` of a flag are sorted by points.

Errors, exit 1, with nothing on stdout:

- stdin is not valid JSON, or holds anything after the document: `error: run sprint tally: stdin is not valid JSON: <detail>`;
- `sprint` is missing or empty: `error: run sprint tally: "sprint" is missing or empty`;
- `columns` is empty: `error: run sprint tally: "columns" is empty`;
- `tasks` is missing or `null` (an empty array is valid): `error: run sprint tally: "tasks" is missing`;
- a `P<n>` label whose number is too large: `error: run sprint tally: task <id>: label "<name>" is not a valid point count`;
- `until` is not an RFC 3339 time: `error: run sprint tally: until "<value>" is not an RFC 3339 time` (with `until` set, a `status_changed` event whose `createdAt` is not one is an error too);
- a task's status is not a column: `error: run sprint tally: task <id>: status "<slug>" is not a column`.

## Exit codes

| code | when |
| --- | --- |
| 0 | Success. |
| 1 | An error listed above. |
| 2 | Usage: no or an unknown `sprint` subcommand, an argument, a flag other than `--json`, a terminal on stdin for `tally`. |

## Goldens

`testdata/golden/sprint/tally/` holds `input.json` and the expected `stdout` of `agi run sprint tally --json` on it. `TestSprintTallyGolden` in `internal/cli` compares them; `go test ./internal/cli -run TestSprintTallyGolden -update` rewrites `stdout`, and the reviewer reads the rewritten file.
