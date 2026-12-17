---
name: sprint
description: "Plan a sprint from the ready PRDs, report its progress from the tracker, and close it with its velocity: PRD frontmatter and the sprint page, checked, committed and pushed. Manual action only, run with /sprint."
argument-hint: "[plan | status | close] [<sprint label>]"
disable-model-invocation: true
---

## Arguments

Argument: `$ARGUMENTS`. It is `plan`, `status` or `close`, optionally followed by a sprint label such as `sprint-2026-07`. With no label, `status` and `close` take the open sprint: the newest sprint page without `velocity` in its frontmatter. With no argument, ask which of the three to run.

## Ground rules

- **Facts are yours, decisions are the user's.** Read the products list, the PRD files, the sprint pages and the tracker for anything they can answer; ask the user only what they alone decide, such as which PRDs fit the sprint or the capacity estimate.
- **The tracker is abstract.** This text names tracker operations (find tasks, label tasks, read their status changes); the tracker section at the end, when there is one, says how. With no tracker section, ask the user for the task list and its status changes as JSON, or stop at the step that needs them.
- **Two places to write.** Write only the PRD files under each product's `prd_path` and the sprint page `<sprint label>.md` under the company's `path`. Never write any other file.
- **Frontmatter keys** are lowercase snake_case at column 0, in YAML between `---` lines starting on the file's first line. Never add a key a step does not name.

## 1. Locations

1. Run `agent-config products list --json` for each product's `id`, `name` and `prd_path`.
2. Run `agent-config company show --json` for the company `path` where the sprint pages live. When the company path is not set, stop and tell the user to run `agent-config company set --path <dir>`.

## 2. plan

1. Run `agent-config sprint next`. It prints the next sprint label, `sprint-YYYY-NN` where `NN` follows the newest sprint page of that year, and the capacity source. When no sprint page exists yet, it prints the pilot label `sprint-2026-piloto`.
2. **Capacity.** While fewer than 3 sprints are closed, the source is the tech lead's estimate: ask the user for the capacity in points and record it with `capacity_source: estimate`. From the third closed sprint on, use the capacity `agent-config sprint next` prints and its source.
3. **Pick PRDs.** List every PRD whose status is `ready`, with its open tasks and their points. Ask with the AskUserQuestion tool which PRDs (or which of their R# as slices) the sprint takes, the recommended set first: the most important PRDs that fit the capacity.
4. **Label.** Attach the sprint label to the tracker tasks of the chosen slices.
5. **Write**, following section 5:
   1. Each chosen PRD: move its status from `ready` to `building`, append the sprint label to `sprints`, and set `updated` to today.
   2. The sprint page `<sprint label>.md`: frontmatter `title`, `sprint` (the label), `start`, `end`, `capacity`, `capacity_source` and `prds` (the PRD ids), then one line per slice: the PRD id, its title and the R# it takes.

## 3. status

Read only: `status` never writes a file or the tracker.

1. Find the tracker tasks labelled with the sprint label. Leave out tasks that carry an epic label: epics are not counted.
2. Read each task's labels, its column and its `status_changed` events, and pipe them as JSON to `agent-config sprint tally --json`.
3. Progress counts a task as done when a `status_changed` event moved it into the final column, whose slug is `done`; any other column after the first counts as in progress.
4. A task with two P labels is flagged in the report and counted at the larger of the two.
5. Report points done and in progress against the capacity, each PRD's slices with their state, and every flagged task.

## 4. close

1. Run `status` for the sprint and show the result.
2. **Velocity.** Write the points done into the sprint page frontmatter as `velocity`, plus `closed` set to today.
3. **Shipped.** An R# is shipped when every task that names it is done. Move a sprint PRD from `building` to `shipped` only when every R# it has is shipped, and set its `updated` to today. Leave the others `building` and list what is left.
4. **Write**, following section 5: the shipped PRDs first, then the sprint page.
5. Suggest `/retro` only when the retro skill is installed; otherwise say nothing about a retro.

## 5. Writes and push order

Every write is pushed, in this order:

1. **PRD frontmatter first.** For each PRD to change, in its product's checkout: run `agent-config prd check <file>` and fix the frontmatter until it passes, commit only that file with a single title-line message (no body, no trailers), and push with a plain `git push` to the current default branch.
2. **Sprint page second.** In the company checkout: commit only `<sprint label>.md` the same way and push it.

**Stop on the first rejection.** When a check fails or a push is rejected, stop there: report git's message to the user, leave the commit in place and do not touch the writes after it. Do not retry, pull, rebase or force the push.

**Re-running is idempotent.** Before each write, read the file: when the change is already there (status already moved, label already in `sprints`, velocity already written), skip it and its commit. A re-run after a rejection resumes at the first write not yet pushed.

## Kaneo

Kaneo is the tracker. Every tracker read and write goes through the `kaneo-scribe` agent, started with the Agent tool with `subagent_type: "kaneo-scribe"`; never call the Kaneo tools yourself. Hand it one request at a time and use the identifiers and task IDs it replies with.

- **Find the tasks.** Ask it to list the tasks of each sprint PRD's Kaneo project (the project its `tracker` frontmatter names) with their labels and column, and to skip tasks that carry an epic label.
- **Label.** Ask it to label each task the sprint takes with `<sprint label>` (it creates the label on each task with `create_label` and that task's id), skipping tasks that already carry it, so a re-run adds no second label.
- **Activity.** For `status` and `close`, ask it to call `list_task_activity` on each sprint-labelled task and reply with JSON: each task's identifier, labels, column and `status_changed` events (from and to columns, with dates), plus each project's columns with their slugs. Pipe that JSON to `agent-config sprint tally --json`.
- **Read only for status.** `status` never asks the scribe to write.
