# The sprint commands

`agi run sprint` is the mechanical half of the `/sprint` action. It works on the sprint pages and the tickets of the team's [plan repo](plan-repo.md): it names the next sprint, makes its page, puts tickets into it and adds up its points. The `/sprint` action does the rest (asking, choosing PRDs, writing the text of the pages).

The sprint catalog item (the `/sprint` action) is stable: `agi catalog` lists it on every channel, and `agi install sprint` and `agi uninstall sprint` add and remove it like any other item. The `agi run sprint` commands need the sprint item installed. Uninstalling sprint keeps the sprint pages, the roadmap and `products.json`: they are your data.

These commands are Go-only. TypeScript agent-config 0.26 has no counterpart, so no golden recorded from it covers them; their goldens are Go's own output, reviewed by hand (see [Goldens](#goldens)).

```
agi run sprint next [--json]
agi run sprint new [<first day>]
agi run sprint roadmap
agi run sprint backlog [--json]
agi run sprint take <label> <ticket>...
agi run sprint drop <ticket>...
agi run sprint tally [<label>] [--json]
agi run sprint remove <label|roadmap|page>
```

## Sprint pages

The sprint pages and the roadmap live in `sprints/` of the plan repo, in agi's [clone](plan-repo-reference.md#the-clone-on-a-machine) of it: one file per sprint, and one `roadmap.md`. The layout is flat: there are no year folders.

```
sprints/sprint-YYYY-NN.md
sprints/roadmap.md
```

`YYYY` is the four-digit year and `NN` the two-digit number of the sprint in that year, from `01` to `99`. Numbering restarts at `01` every year.

Only a file whose name matches `sprint-YYYY-NN.md` exactly is a numbered page. The commands ignore every other file there: a pilot page (`sprint-pilot.md`, `sprint-2026-pilot.md`), the roadmap, sub-folders.

`new` and `roadmap` make the files, and `remove` removes them. You change their text with your editor. agi [shares them](plan-repo.md#sync): every `agi` command commits and pushes what changed, so nobody runs git. When two people changed the same page, the file holds both versions between marker lines until one of them edits it to the right text. A command that reads such a page stops and names it. Every other rejected push is retried by agi.

On Claude, writes of a `/sprint` run are held to these files and to the PRDs by the sprint guard: see [sprint-guard.md](sprint-guard.md).

### Repositories without a plan repo

Sprints live only in a plan repo. In a repository that is not [connected](plan-repo.md#start) to one, every `agi run sprint` command exits 2:

```
error: the repository <folder> is not connected to a plan repo; connect it with `agi run plan repo connect <remote> --product <id>`
```

When `products.json` has a [company folder](products.md#company), a second line names it:

```
agi run sprint no longer reads the sprint pages in <company.path>; in a connected repository, agi run plan move --pages copies them into the plan repo
```

agi never changes that folder or its pages. `agi run company show` still prints it. [Moving old PRDs and sprint pages](plan-repo-moving.md#moving-old-prds-and-sprint-pages) explains the copy.

### Sprint length

A sprint has `sprintDays` days, set in [`plan-repo.json`](plan-repo-reference.md#settings-file): 1 to 366, and 14 when it is not set.

### Page frontmatter

A sprint page records its dates and its velocity in its YAML frontmatter, the block between a first line `---` and the next line `---`. agi reads four keys:

| key | value | meaning |
| --- | --- | --- |
| `start` | date as `YYYY-MM-DD` | First day of the sprint. |
| `end` | date as `YYYY-MM-DD` | Last day of the sprint. `next` starts the following sprint after it, and `tally` marks what was done later as late. |
| `velocity_done` | whole number ≥ 0 | Points done when the sprint closed (`points.done` of `agi run sprint tally --json`). |
| `velocity_in_progress` | whole number ≥ 0 | Points still in progress when the sprint closed (`points.in_progress`). Informational; `next` does not use it. |

```markdown
---
start: 2026-03-01
end: 2026-03-14
velocity_done: 13
velocity_in_progress: 5
---
```

A page *has velocity* when `velocity_done` is present. A sprint is *open* while its page has no `velocity_done`. Other frontmatter keys are ignored. A page without frontmatter, or whose first `---` is never closed, has none of the four; a leading UTF-8 byte order mark is ignored. A bad value of one of the four is an error.

## agi run sprint next

```
agi run sprint next [--json]
```

Prints the next sprint: its label, its first and last day and the source of its capacity.

**First day.** The day after the latest `end` of the numbered pages. It is today when no page has an `end`, or when a sprint from that day on would be over already.

**Label.** The year is the one of the first day. The number is the largest `NN` among the numbered pages of that year plus one, or `01` when that year has none.

**Capacity.** The numbered pages with velocity whose label sorts before the new label, oldest first:

- fewer than 3: the source is `estimate`, and `/sprint` asks for an estimate;
- 3 or more: the source is `mean_of_last_3`, the mean of `velocity_done` of the last three, rounded to one decimal.

Text output:

```
sprint-2026-04
2026-02-12 to 2026-02-25
capacity: mean of last 3: 11.7 points (sprint-2026-01: 13, sprint-2026-02: 10, sprint-2026-03: 12)
```

```
sprint-2026-01
2026-03-01 to 2026-03-14
capacity: estimate (1 of 3 sprint pages with velocity)
```

`--json`, where `folder` is the folder of the pages and the roadmap:

```json
{
  "label": "sprint-2026-04",
  "start": "2026-02-12",
  "end": "2026-02-25",
  "folder": "/home/me/.local/share/agent-config/plan-repos/<name>/clone/sprints",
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

With `estimate`, `points` is `null` and `pages` lists every earlier page with velocity (fewer than three, possibly none, then `[]`).

## agi run sprint new and roadmap

```
agi run sprint new [<first day>]
agi run sprint roadmap
```

`new` makes the page of the next sprint from the template. The first day is the one of `next`, or the date you give as `YYYY-MM-DD`. The page has its title, `sprint`, `start`, `end` and `capacity_source`, and `capacity` when the source is `mean_of_last_3`. It has no `velocity_done`, `velocity_in_progress` or `closed`, which `/sprint close` writes. It prints the label and the file:

```
sprint-2026-01
/home/me/.local/share/agent-config/plan-repos/<name>/clone/sprints/sprint-2026-01.md
```

`roadmap` makes `roadmap.md` from the template, with today's date, and prints the file.

Neither changes a file that is there already: `error: the plan repo has sprints/roadmap.md already; choose another name`.

## agi run sprint backlog

```
agi run sprint backlog [--json]
```

Lists the tickets of the active plans of the plan repo that are not done. Each line has the sprint of the ticket (`-` when it is in none), its number in the tracker or else its id, its points and its title. It prints `no open tickets` when there are none.

```
sprint-2026-01  SHOP-1  3  First
-               T4      8  Fourth
```

`--json` prints `tickets`, each as in [`tally`](#agi-run-sprint-tally), and `incomplete`.

## agi run sprint take and drop

```
agi run sprint take <label> <ticket> <ticket>...
agi run sprint drop <ticket>...
```

`take` puts tickets into a sprint, which must have a page. `drop` takes tickets out of the sprint they are in. Both set `tickets.sprint` (see [Optional fields](plans.md#optional-fields)).

A ticket is named by its id or its number in the tracker, in any letter case for the number. When more than one plan has it, name it as `<plan>/<ticket>`, such as `12-2026/shop/T3`. All tickets are looked up before any is changed, so one unknown ticket changes none.

Each ticket prints one line:

```
SHOP-1: First is in sprint-2026-01 now
T2: Second is in sprint-2026-01 already
T3: Third moved from sprint-2026-01 to sprint-2026-02
T4: Fourth left sprint-2026-01
T5: Fifth is in no sprint
```

## agi run sprint tally

```
agi run sprint tally [<label>] [--json]
```

Adds up the points of one sprint from the tickets of the plan repo. Without a label it takes the open sprint: the newest page without `velocity_done`.

The tally reads only the plans and the pages of the plan repo. It does not read `.plans` of a code repo or a tracker, and it reads nothing from stdin. It uses no clock, so the same records give the same bytes.

### Rules

1. **Sprint.** Only tickets whose `sprint` is the label count.
2. **Points.** `tickets.points`, or when it is not set the number in `tickets.size` (`P3` is 3). A ticket with neither has 0.
3. **State.** The status `done` is `done`, `in_progress` is `in_progress`, and every other status is `to_do`.
4. **Late.** A ticket done after the `end` of the page has the state `late`, and its points count as in progress. The last day lasts until it is over everywhere on earth: 12:00 UTC of the next day. Only the newest status change of a ticket is used, so [compacting a plan](plan-repo.md#compacting-a-plan) does not change a tally. A done ticket whose status change agi does not know is `done`, and so is every done ticket when the page has no `end`.
5. **Cancelled plans.** A ticket that is not done in a cancelled plan is excluded, and listed with the reason.
6. **PRDs and rules.** `prds` and `rules` are the ids (`PRD-APP-001`, `R3`) that the title, outcome and done-when of a ticket name. A ticket that names no PRD has the ones of its epic.

### Output

Tickets are listed by plan, then in the order they were made. Text output:

```
sprint-2026-01: 2 points done, 8 points in progress
in progress  SHOP-1   3  First
late         T2       5  Second PRD-APP-001 R2
done         T3       2  Third
late: T2 was done after the sprint ended on 2026-03-10; its points count as in progress
```

An excluded ticket adds a line `excluded: <ticket> of <plan>: its plan is cancelled`. A plan that agi could not read whole adds `incomplete: plan <plan>: <reason>`, so the numbers can be wrong. The reason is `agi cannot read it`, or `agi left out <n> of its records or values`. A plan that cannot be read at all also has a `warning:` line on stderr.

`--json`:

```json
{
  "sprint": "sprint-2026-01",
  "start": "2026-03-01",
  "end": "2026-03-10",
  "points": {"done": 2, "in_progress": 8},
  "tickets": [
    {
      "plan": "12-2026/shop",
      "id": "T2",
      "title": "Second PRD-APP-001 R2",
      "sprint": "sprint-2026-01",
      "status": "done",
      "state": "late",
      "points": 5,
      "prds": ["PRD-APP-001"],
      "rules": ["R2"]
    }
  ],
  "excluded": [],
  "incomplete": []
}
```

A ticket also has `tracker_id`, `epic` (the title of its epic), `assignee`, `repo` and `due_date` when they are set. `start` and `end` are left out when the page does not set them. `excluded` holds `plan`, `id` and `reason`, `incomplete` holds `plan` and `reason`, and both are `[]` when empty.

A label without a page still tallies the tickets that are in it.

## agi run sprint remove

```
agi run sprint remove <label|roadmap|page>
```

Removes a sprint page or the roadmap for everyone. Name it by its label, by `roadmap`, by its path in the plan repo (`sprints/roadmap.md`) or by its file.

```
Removed sprints/sprint-2026-01.md. agi removes it for everyone with its next push. git -C <clone> show <commit>:sprints/sprint-2026-01.md still shows it.
Tickets that still are in sprint-2026-01: 3. agi run sprint drop <ticket> takes one out.
```

The second line is printed only when tickets are still in the sprint. When somebody else changed the page meanwhile, it comes back and the command exits 1: `sprints/<file> is back: somebody else changed it meanwhile. Read it, then remove it again`.

## Exit codes

| code | when |
| --- | --- |
| 0 | Success. |
| 1 | An error of the plan repo or of a page, listed below. |
| 2 | Usage, or a repository that is not connected to a plan repo. |

Errors with exit 1 include:

- a bad value in a page: `error: <file>: velocity_done must be a whole number of points, got "<value>"` (or `velocity_in_progress`), or `error: <file>: start must be a date as YYYY-MM-DD, got "<value>"` (or `end`);
- a page with two versions: `error: <file> holds two versions between marker lines; edit it to the right text first`;
- the year already has `sprint-YYYY-99`: `error: sprint-YYYY-99 is the last sprint number of YYYY`;
- `new` or `roadmap` for a file that is there already;
- `tally` without a label when no sprint is open: `error: the plan repo has no open sprint, which is a sprint page without velocity_done; name the sprint, or make a page with: agi run sprint new`;
- `tally` of a label with no page and no ticket: `error: the plan repo has no page of <label> and no ticket in it`;
- `remove` of a page that is not there, or that has text agi could not commit yet.

Errors with exit 2 include no or an unknown subcommand, a wrong number of arguments, a flag other than `--json` (only `next`, `backlog` and `tally` take it), a first day that is not a date, a label that is not `sprint-YYYY-NN`, `take` for a sprint without a page, a ticket that no plan or more than one plan has, and a `remove` argument that is no page in `sprints/`.

## Goldens

`testdata/golden/sprint/tally/stdout` holds the expected `stdout` of `agi run sprint tally --json` on the plan repo that `TestSprintFlow` in `internal/cli` builds. `go test ./internal/cli -run TestSprintFlow -update` rewrites it, and the reviewer reads the rewritten file.
