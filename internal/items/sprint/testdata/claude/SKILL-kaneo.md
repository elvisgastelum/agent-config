---
name: sprint
description: "Plan a sprint from the ready PRDs, report its progress from the tracker, and close it with its velocity: PRD frontmatter and the sprint page, checked, committed and pushed. Manual action only, run with /sprint."
argument-hint: "[plan | status | close] [<sprint label>]"
disable-model-invocation: true
---

## Arguments

Argument: `$ARGUMENTS`. It is `plan`, `status` or `close`, optionally followed by a sprint label such as `sprint-2026-07`. With no label, `status` and `close` take the open sprint: the newest sprint page without `velocity_done` in its frontmatter. With no argument, ask which of the three to run.

## Ground rules

- **Facts are yours, decisions are the user's.** Read the products list, the PRD files, the sprint pages and the tracker for anything they can answer; ask the user only what they alone decide, such as which PRDs fit the sprint or the capacity estimate.
- **The tracker is abstract.** This text names tracker operations (find tasks, label tasks, read their status changes); the tracker section at the end, when there is one, says how. With no tracker section, ask the user for the task list and its status changes as JSON in the `sprint tally` input shape of step 3.2, or stop at the step that needs them.
- **Three places to write.** Write only the PRD files under each product's `prd_path`, the sprint page `<sprint label>.md` and the roadmap `roadmap.md`, both under the company's `path`. Never write any other file.
- **File names** are lowercase kebab-case: `<sprint label>.md` such as `sprint-2026-07.md`, and `roadmap.md`.
- **Spanish for readers.** The sprint page, the roadmap and the partner summary are in plain Spanish, from the templates in section 6; keys, labels and commands stay as written.
- **Frontmatter keys** are lowercase snake_case at column 0, in YAML between `---` lines starting on the file's first line. Never add a key a step does not name.

## 1. Locations

1. Run `agent-config products list --json` for each product's `id`, `name` and `prd_path`.
2. Run `agent-config company show --json` for the company `path` where the sprint pages live. When the company path is not set, stop and tell the user to run `agent-config company set --path <dir>`. When `company.remote` is not set, `plan` and `close` cannot push the company pages: stop them and tell the user to run `agent-config company set --remote <url>`; `status` still runs.

## 2. plan

1. Run `agent-config sprint next`. It prints the next sprint label, `sprint-YYYY-NN` where `NN` follows the newest sprint page of that year, and the capacity source. When no numbered sprint page exists for the year yet, it prints `sprint-YYYY-01`; pilot pages do not count.
2. **Capacity.** While fewer than 3 sprints are closed, the source is the tech lead's estimate: ask the user for the capacity in points and record it with `capacity_source: estimate`. From the third closed sprint on, use the capacity `agent-config sprint next` prints and its source.
3. **Pick PRDs.** List every PRD whose status is `ready`, reading every product's `prd_path` from step 1.1, with its open tasks and their points. Ask with the AskUserQuestion tool which PRDs (or which of their R# as slices) the sprint takes, the recommended set first: the most important PRDs that fit the capacity. The roadmap's `Ahora` list (from `roadmap.md`, when it exists) ranks the recommendation.
4. **Label.** Attach the sprint label to the tracker tasks of the chosen slices.
5. **Write**, following section 5:
   1. Each chosen PRD: move its status from `ready` to `building`, append the sprint label to `sprints`, and set `updated` to today.
   2. The sprint page `<sprint label>.md` from the sprint page template: frontmatter `title`, `sprint` (the label), `start`, `end`, `capacity`, `capacity_source` and `prds` (the PRD ids), without `velocity_done`, `velocity_in_progress` and `closed`, which only `close` writes; then one table row per deliverable: its product, the deliverable, its state and its PRD link, or its tracker projects when it has no PRD. Leave the partner summary placeholders until `close`.
   3. The roadmap `roadmap.md`: when it does not exist, create it from the roadmap template with the chosen PRDs under `Ahora`; when it exists, leave it unless the user asks to change it.

## 3. status

Read only: `status` never writes a file or the tracker.

1. Find the tracker tasks labelled with the sprint label. Leave out tasks that carry an epic label: epics are not counted.
2. Read each task's labels, its column and its `status_changed` events, and pipe them, one project at a time, to `agent-config sprint tally --json` as one JSON document:
   - `sprint`: the sprint label; `project`: the project slug, such as `ACG`.
   - `until`: the sprint page's `end` date at `23:59:59` in RFC 3339, such as `2026-01-14T23:59:59Z`, so each task counts with the status it had when the sprint ended, replayed from its `status_changed` events. Leave it out only while the sprint is still running.
   - `columns`: the board's columns in board order, each with `slug` and `isFinal`.
   - `tasks`: each task's `number`, `title`, `status` (its column slug), `labels` (each with `name`) and `activity` (its `list_task_activity` entries; only `type: "status_changed"` with `createdAt`, `eventData.oldStatus` and `eventData.newStatus` is read).

   Add the `points` of every project's output together; a PRD spread over several projects counts once per task.
3. Progress counts a task as done when a `status_changed` event moved it into the final column, whose slug is `done`; any other column after the first counts as in progress.
4. A task with two P labels is flagged in the report and counted at the larger of the two.
5. Report points done and in progress against the capacity, each PRD's slices with their state, and every flagged task.

## 4. close

1. Run `status` for the sprint and show the result.
2. **Velocity.** From the `agent-config sprint tally --json` output of step 1, with `until` set and the points of every project added together, write `points.done` into the sprint page frontmatter as `velocity_done` and `points.in_progress` as `velocity_in_progress`, both whole numbers, plus `closed` set to today.
3. **Shipped.** An R# is shipped when every task that names it is done. Move a sprint PRD from `building` to `shipped` only when every R# it has is shipped, and set its `updated` to today. Leave the others `building` and list what is left.
4. **Partner summary.** Fill the sprint page's `Resumen para socios (al cierre)` in plain Spanish from the summary block at the end of the sprint page template: what reached production, what moved to the next sprint and why, the unplanned work the 25% reserve absorbed, and what comes next. Update each deliverable's `Estado` and move shipped PRDs out of the roadmap's `Ahora`.
5. **Write**, following section 5: the shipped PRDs first, then the sprint page and the roadmap.
6. Suggest `/retro` only when the retro skill is installed; otherwise say nothing about a retro.

## 5. Writes and push order

Every write is pushed, in this order:

1. **PRD frontmatter first.** For each PRD to change, in its product's checkout: run `agent-config prd check <file>`; when it fails, stop as a rejection below. Commit only that file with a single title-line message (no body, no trailers), and push with `git push origin <branch>` to the current default branch (a bare `git push` is refused).
2. **Sprint page and roadmap second.** In the company checkout: commit only `<sprint label>.md` and `roadmap.md` (when changed) the same way and push them with `git push origin <branch>`.

**Stop on the first rejection.** When a check fails or a push is rejected, stop there: report git's message to the user, leave any commit already made in place and do not touch the writes after it. Do not retry, pull, rebase or force the push.

**Re-running is idempotent.** Before each write, read the file: when the change is already there (status already moved, label already in `sprints`, `velocity_done` already written), skip it and its commit. A re-run after a rejection resumes at the first write not yet pushed.

## 6. Templates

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

| Producto | Entregable | Estado | PRD o proyectos |
| --- | --- | --- | --- |
| <producto> | <qué podrá hacer el cliente> | 🟢 En producción / 🟡 En curso (70%) / 🔴 Bloqueado: <por qué> | <enlace al PRD, o proyectos del tracker cuando no hay PRD> |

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

## Kaneo

Kaneo is the tracker. Every tracker read and write goes through the `kaneo-scribe` agent, started with the Agent tool with `subagent_type: "kaneo-scribe"`; never call the Kaneo tools yourself. Hand it one request at a time and use the identifiers and task IDs it replies with.

- **Find the tasks.** Ask it to list the tasks of each sprint PRD's Kaneo project (the project its `tracker` frontmatter names) with their labels and column, and to skip tasks that carry an epic label.
- **Label.** Ask it to label each task the sprint takes with `<sprint label>` (it creates the label on each task with `create_label` and that task's id), skipping tasks that already carry it, so a re-run adds no second label.
- **Activity.** For `status` and `close`, ask it, one project at a time, for `list_project_columns` and every task of `list_tasks` (all columns, all pages), with `list_task_activity` called on each sprint-labelled task, and to reply with one JSON document in the `sprint tally` input shape of step 3.2. Pipe each project's document to `agent-config sprint tally --json`.
- **Read only for status.** `status` never asks the scribe to write.
