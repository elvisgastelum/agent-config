# Take a request to a PRD, a sprint and tickets

Items: `prd` for the requests, `sprint` for the sprints, `planning` for the tickets.

## Write the PRD

- The user starts `/prd` (on Codex `$prd`) to turn a request into a PRD.
- A PRD holds who asks (their words quoted), the problem and why now, rules `### R1`, `### R2` and on, what is out of scope, and open questions.
- Each rule is one sentence with one example.
- `agi run products list` names each product and the folder of its PRDs. With `--json` it gives `id`, `name`, `prd_path`. Write only in that folder.
- A rule keeps its id when it changes. Mark a removed rule deprecated and never reuse its id.

## Ready or not

- Ready means `agi run prd check <file>` passes. It prints `<file>: ready`, or one line per fault and exits 1.
- It checks: SaaS scope set, at least one live rule, each rule with an example (an `Ejemplo` line), out-of-scope filled, no open question that blocks a live rule.
- It cannot judge if a rule makes sense. Review for gaps and contradictions too. Only then `/prd` sets the status to ready.
- Run `agi run prd scan <file>` before every commit. It looks for secrets. If it exits non-zero, do not commit: remove the secret and scan again.

## Make tickets

- The user starts `/planning <PRD id>` (on Codex `$planning`) to turn a ready PRD into tickets. It refuses a draft.
- Each live rule needs a ticket whose done-when cites it, such as `(R3)`.
- Ask the user about a gap in the PRD. Planning never edits the PRD.
- `agi guide idea-to-tickets` tells how tickets are cut.

## Fill the sprint

- The user starts `/sprint plan` (on Codex `$sprint`). It takes the ready PRDs that fit the capacity, by the points of their open tickets. You recommend, the user picks.
- `agi run sprint next` prints the next sprint label and the capacity source: the team's estimate until three sprints are closed, then the mean of the last three.
- `agi run sprint tally` reads the tasks as JSON from stdin and prints points done and in progress. It counts the P labels (P3 is 3 points) of tasks with the sprint label and leaves epics out.
- `/sprint status` reports and `/sprint close` records the velocity.

## Example

A shop asks: "Cashiers need to void a sale."

1. The user runs `/prd`. You write `PRD-POS-001` in the folder of the product, with this rule:

```md
### R1
**Void before closing**

A cashier can void a sale until the register closes.
Ejemplo: La venta de las 10:00 se anula a las 11:00.
```

2. Run `agi run prd check <file>`. Fix each fault, review the rule, set it ready.
3. Run `agi run prd scan <file>`, then commit.
4. The user runs `/planning PRD-POS-001`. A ticket's done-when says "a test voids an open sale (R1)", and its size is P3.
5. The user runs `/sprint plan` and picks `PRD-POS-001`: its 3 points fit the capacity.
