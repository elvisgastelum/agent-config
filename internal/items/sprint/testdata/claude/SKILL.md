---
name: sprint
description: "Plan a sprint from the ready PRDs, report its progress from the tickets of the plan repo, and close it with its velocity: the sprint page, the roadmap and the PRD frontmatter, which agi shares. Manual action only, run with /sprint."
argument-hint: "[plan | status | close] [<sprint label>]"
disable-model-invocation: true
---

## Arguments

Argument: `$ARGUMENTS`. It is `plan`, `status` or `close`, optionally followed by a sprint label such as `sprint-2026-07`. With no label, `status` and `close` take the open sprint: the newest sprint page without `velocity_done` in its frontmatter. With no argument, ask which of the three to run.

## Ground rules

- **Facts are yours, decisions are the user's.** Read the tickets, the PRD files and the sprint pages for anything they can answer; ask the user only what they alone decide, such as which PRDs fit the sprint or the capacity estimate.
- **The tickets are the ones in the plan repo.** agi computes the points from them. Never add points up yourself, and never write a number that agi did not print. A ticket that is only in another tracker does not count; tell the user when that matters.
- **Three places to write.** The sprint pages, the roadmap and the PRDs of the team are in its plan repo, of which agi keeps a clone on this machine. Edit only the sprint page `<sprint label>.md` and `roadmap.md` in the `folder` of step 1.2, and the frontmatter of the PRD files under each product's `prd_path`, and only files that exist. Never write any other file.
- **agi shares the pages.** Every `agi` command commits and pushes what changed there. Never run git to add, commit, push, pull or rebase, and never create, copy, move or delete a file there yourself.
- **No team writes over MCP.** Never call the tools `claim`, `progress`, `decide` and `block` of the `agi` MCP server in this run: they change the plan repo for everyone at once. Its tools `inbox` and `next` only read.
- **Spanish for readers.** The sprint page, the roadmap and the partner summary are in plain Spanish, from the templates in section 6; keys, labels and commands stay as written.
- **Frontmatter keys** are lowercase snake_case at column 0, in YAML between `---` lines starting on the file's first line. Never add a key a step does not name.

## 1. Locations

1. Run `agi run products list --json` for each product's `id`, `name` and `prd_path`. When it fails, or prints no `plan_repo`, stop: show the user what `agi run sprint next` prints. The repository must be connected to the plan repo of the team first, and the user runs the command for that. Sprint pages in an old company folder stay as they are; never write to them.
2. Run `agi run sprint next --json`. It prints the `folder` of the sprint pages and the roadmap, and the next sprint: its `label`, its first and last day (`start` and `end`, from the sprint length in the settings of the plan repo) and its `capacity`.

## 2. plan

1. **Capacity.** While fewer than 3 sprints are closed, the `source` is `estimate`: ask the user for the capacity in points. From the third closed sprint on it is `mean_of_last_3`: use its `points`.
2. **Pick PRDs.** List every PRD whose status is `ready`, and every PRD that is `building` with rules not shipped yet, reading every product's `prd_path`. Run `agi run sprint backlog --json` for the open tickets: each has its `points`, its `sprint` when it is in one already, and the `prds` and `rules` (R#) that its texts name. Ask with the AskUserQuestion tool which PRDs (or which of their R# as slices) the sprint takes, the recommended set first: the most important PRDs that fit the capacity, and the open tickets that an earlier sprint left. The roadmap's `Ahora` list (from `roadmap.md`, when it exists) ranks the recommendation. When it is unclear which PRD a ticket belongs to, ask.
3. **Make the page.** Run `agi run sprint new`, or `agi run sprint new <first day>` with a date as `YYYY-MM-DD` when the user wants another first day. It makes the page from the template below, with its label, dates and capacity source, and prints the label and the file.
4. **Take the tickets.** Run `agi run sprint take <sprint label> <plan>/<id> <plan>/<id>...` with the `plan` and `id` of each ticket that the sprint takes, as the backlog prints them. `agi run sprint drop <plan>/<id>` takes one out again.
5. **Write**, following section 5:
   1. Each PRD of the sprint, which is every chosen one and every one that a ticket of the sprint names, also when it is `building` since an earlier sprint: append the sprint label to `sprints`, set `updated` to today, and move the status to `building` when it is `ready`.
   2. The sprint page: fill in `capacity` and `prds` (the ids of those same PRDs), the goal, and one table row per deliverable: its product, the deliverable, its state and its PRD link, or its plan when it has no PRD. Do not add `velocity_done`, `velocity_in_progress` and `closed`, which only `close` writes. Leave the partner summary placeholders until `close`.
   3. The roadmap: when `roadmap.md` does not exist, run `agi run sprint roadmap`, which makes it from the template and prints the file, and put the chosen PRDs under `Ahora`; when it exists, leave it unless the user asks to change it.

## 3. status

Read only: `status` never writes a file or a ticket.

1. Run `agi run sprint tally <sprint label> --json`, or without the label for the open sprint. It prints the points done and in progress and every ticket of the sprint with its `state`, `points`, `prds` and `rules`. The last day of the sprint comes from the `end` of its page.
2. A ticket with the state `late` was done after the sprint ended: its points count as in progress. `excluded` lists tickets that do not count, with the reason.
3. When `incomplete` is not empty, agi could not read all of those plans, so the numbers can be wrong. Tell the user which plans and what the warnings say.
4. Report the points done and in progress against the `capacity` of the page, each PRD's slices with their state, the late tickets and the tickets with 0 points.

## 4. close

1. Run `status` for the sprint and show the result. When `incomplete` is not empty, stop: the velocity would be wrong. The user settles those plans first.
2. **Velocity.** From that `agi run sprint tally --json` output write `points.done` into the sprint page frontmatter as `velocity_done` and `points.in_progress` as `velocity_in_progress`, plus `closed` set to today.
3. **Shipped.** For each sprint PRD, and every other PRD that is `building` in any `prd_path`, collect its tickets: run `agi run sprint tally <label> --json` for every label in its `sprints`, and `agi run sprint backlog --json` for the open ones. A live R# (one that is not deprecated) is shipped only when at least one of those tickets names it and is `done` or `late`, and no open ticket names it. When an R# has no ticket, or a ticket names an R# but its `prds` is empty, do not guess: ask the user, and leave the PRD `building` until they say that the rule is live in production. Move the PRD from `building` to `shipped` only when every live R# is shipped, and set its `updated` to today. Leave the others `building` and list what is left.
4. **Partner summary.** Fill the sprint page's `Resumen para socios (al cierre)` in plain Spanish from the summary block at the end of the sprint page template: what reached production, what moved to the next sprint and why, the unplanned work the 25% reserve absorbed, and what comes next. Update each deliverable's `Estado` and move shipped PRDs out of the roadmap's `Ahora`.
5. **Write**, following section 5.
6. Leave unfinished tickets in this sprint until the next one takes them: a ticket that moves no longer counts here, and the page keeps the velocity.
7. Suggest `/retro` only when the retro skill is installed; otherwise say nothing about a retro.

## 5. Check and share

1. After every write to a PRD, run `agi run prd check <file>`. When it fails, show the user what it prints, and fix it with them before the next write.
2. After the writes, run `agi run prd scan <file>...` with every file you changed, the sprint page and the roadmap included. It looks for secrets, and like every agi command it shares the pages: it commits and pushes, and when somebody else pushed meanwhile it takes their changes in and pushes again. Then read what it printed:
   1. **It exits non-zero, or a warning names a secret:** agi shares nothing until it is settled. Show the user each `file:line`, remove the secret and run it again.
   2. **A warning says that a page was changed on this machine and in the plan repo:** the file now holds both versions between marker lines. Show the user what differs, let them choose, then edit the file to the right text without the marker lines and run the scan again.
   3. **Any other warning that something was not pushed:** tell the user. The change is kept on this machine, and a later agi command shares it.

**Re-running is idempotent.** Before each write, read the file: when the change is already there (status already moved, label already in `sprints`, page already made, `velocity_done` already written), skip it.

Only when the user confirms that a sprint page must be removed for everyone, run `agi run sprint remove <sprint label>`.

## 6. Templates

`agi run sprint new` and `agi run sprint roadmap` start the files from these templates. Keep their keys and section order.

### Sprint page

```markdown
---
title: Sprint <AAAA-NN> · <fecha inicio> – <fecha fin>
sprint: <etiqueta del sprint>
start: <AAAA-MM-DD>
end: <AAAA-MM-DD>
capacity: <puntos planeados>
capacity_source: <estimate | mean_of_last_3>
prds: []
velocity_done: <puntos hechos al cierre>
velocity_in_progress: <puntos en curso al cierre>
closed: <AAAA-MM-DD>
---

# Sprint <AAAA-NN> · <fecha inicio> – <fecha fin>

**Meta del sprint:** <una oración en lenguaje de negocio>

| Producto | Entregable | Estado | PRD o plan |
| --- | --- | --- | --- |
| <producto> | <qué podrá hacer el cliente> | 🟢 En producción / 🟡 En curso (70%) / 🔴 Bloqueado: <por qué> | <enlace al PRD, o el plan cuando no hay PRD> |

**Capacidad:** <velocidad> × 75% = <puntos planeados> (25% reservado para lo no planeado)

**No planeado:** <bugs, soporte, incidentes atendidos>

**Cambios durante el sprint:** <qué entró, qué salió y por qué>

**Demo:** <fecha y hora>

---
### Resumen para socios (al cierre)
- En producción: <qué ya puede usar el cliente>
- Se movió al siguiente sprint: <qué> (por qué)
- No planeado: <qué se atendió con el 25% reservado>
- Siguiente sprint: <qué sigue>
```

### Roadmap

```markdown
# Roadmap · actualizado <AAAA-MM-DD>

## Ahora (este sprint y el siguiente)
- <PRD o idea> — por qué ahora

## Siguiente (1–2 meses)
- <PRD o idea>

## Después (ideas sin fecha)
- <idea>
```
