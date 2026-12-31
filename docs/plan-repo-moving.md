# Moving into a plan repo

How the plans, PRDs and sprint pages that a team has already get into its [plan repo](plan-repo.md). Connect the
repository first, see [Start](plan-repo.md#start). Both moves copy: nothing is deleted or changed in the old place.

## Moving existing plans

A repository keeps the plans that it has in `.plans` when it is connected. This copies them into the plan repo:

```sh
agi run plan move --dry-run
agi run plan move
```

Run it on the up-to-date default branch: it takes the plans of the checkout it runs in, and not those that only another
branch has. `--plan <name>` moves one plan. `--dry-run` writes nothing and does not sync, so it compares with the plan
repo as this machine fetched it last.

**What is copied.** The records, [bodies](plans.md#bodies) and progress events of a plan, as they are, under the same
`<MM-yyyy>/<slug>`. Events that only the `plan.sqlite` of this machine has, for example from another worktree, go with them. So the
plan in the plan repo reads the same as before. This holds for archived and cancelled plans too, and for the `ticket_sessions`, which hold ids of
agent sessions and times. The old events and decisions do not say who made them. Other files in the folder of a plan
are not copied, and a `warning:` line names them.

**Nothing in `.plans` is changed**, and agi uses the copy in the plan repo from then on. Once the whole team is connected and
has the plan, remove its folder from `.plans` in a commit of your own.

The command prints one line for each plan. It exits 1 when one of them is not in the plan repo as it is in `.plans`:

| Line | Meaning |
| --- | --- |
| `copied` | All files of the plan are in the clone, and the sync after the command shares them. Without a connection a later command does |
| `already there` | The plan repo has every file of the plan, so nothing was written. It may have later work too |
| `left out` | Only this machine has the plan, because git ignores it or it is only a SQLite file, and you did not name it. To share an ignored plan, name it with `--plan`. [Import](plans.md#agi-run-plan-import---plan-name---project-dir) a SQLite plan first |
| `not copied` | The line says why. The other plans are moved |

**A [secret](plan-repo.md#secrets) in one plan stops the whole move**, and nothing is copied. Take it out, or move the other plans one by one with `--plan`.

**agi never writes over a plan in the plan repo.** When it has a plan with the same name that lacks a file of yours, or has another version of
it, the line `not copied` names those files. This happens when

- somebody changed the plan in `.plans` after it was moved, for example on a branch that was merged later. Make that change again in the plan repo, with `agi run query`;
- somebody edited a body in the plan repo after the move. There is nothing to do then;
- somebody [compacted](plan-repo.md#compacting-a-plan) the plan in the plan repo, and the files of old events were deleted there. Then only events are named. There is nothing to do then either;
- two code repos have different plans with one name. Rename the folder of yours in `.plans`, commit that, and move it again.

**Let one person move the plans of a repository**, while online. When two people move one plan at the same moment, the copy that is pushed first stays. If the other copy is not the same, agi
takes it out of the clone of that machine and says so in a `warning:` line; its files are still in `.plans`. If somebody had worked in that copy before
it was pushed, agi merges the two instead, as in [Conflicts](plan-repo.md#conflicts), and may stop for a person: see [Known limits](plan-repo.md#known-limits).

A move that is interrupted leaves whole plans only. Run it again to copy the rest.

## Moving old PRDs and sprint pages

Before the plan repo, `/prd` and `/sprint` kept their pages in folders that [`products.json`](products.md#productsjson)
of each machine names. This copies them into the plan repo. Run it in any repository that is connected to it:

```sh
agi run plan move --pages --dry-run
agi run plan move --pages
```

It takes everything that `products.json` lists, also products of another team. **So read the dry run first.** `--product <id>`, which repeats,
moves only the settings and PRDs of that product, and no sprint pages. Plans are not part of it, see [Moving existing plans](#moving-existing-plans).

| From | To |
| --- | --- |
| `id`, `name` and `url_template` of a product | `products` in [`plan-repo.json`](plan-repo-reference.md#settings-file). agi adds products and keys that are missing, changes no value, and shares the file itself this once |
| the PRDs, `<prd_path>/*.md` with an `id` | `prds/<product>/` |
| `sprint-*.md` and `roadmap.md` in `company.path` | `sprints/` |

A plan repo has no place for `saas_default` and the `url_template` of `company`, so a line names those that are left behind. Folders and
other files are not copied, and a `warning:` line names them.

**The old folders and `products.json` are not changed.** agi takes the files as they are in the folder, also changes that are not
committed. The command says which branch each folder has checked out, how far it is behind its remote as last
fetched, and how many pages have such changes. Pull first, on the default branch. A page that git ignores there is left out,
and a folder inside `.plans` is not read.

The command prints one line for each product and page, and exits 1 when something is not in the plan repo as it should be. These lines start with `not`:

- **Two PRDs with one id.** agi copies neither when both are in the old folders, and not the old one when the plan repo has the other. It never changes the id for you: give one of them another id, commit that, and move again. Only when somebody else pushes a PRD with the same id at the same moment, the [later one gets the next number](plan-repo.md#prds).
- **A folder that agi cannot read** (`not read`): it is missing, or git cannot read the checkout that it is in, so agi cannot tell what git ignores there. Repair it, then move again.
- **Another page with the same name** in the plan repo. agi does not write over it.
- **Another `name` or `urlTemplate`** of the product in the plan repo. It stays. Nothing is left to do when it is the right one.
- **A PRD without a readable id**, a page with a merge conflict, or a name that Windows cannot have. Repair the file, then move again.

A second run copies nothing twice. A page that somebody changed in the plan repo since is `already there`, and one that was removed or
renamed there does not come back: it is `left out`. A [secret](plan-repo.md#secrets) in one page stops the whole move, and nothing is copied.

When two people move the same pages at the same moment, the copy that is pushed first stays, as with plans. When the command was killed, run it again right away. Once the whole team uses the
plan repo, archive the old repositories.
