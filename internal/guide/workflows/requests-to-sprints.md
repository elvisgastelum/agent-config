# Take a request to a PRD, a sprint and tickets

Items: `prd` for the requests, `sprint` for the sprints, `planning` for the tickets.

## Write the PRD

- The user starts `/prd` (on Codex `$prd`) to turn a request into a PRD.
- A PRD holds who asks (their words quoted), the problem and why now, rules `### R1`, `### R2` and on, what is out of scope, and open questions.
- Each rule is one sentence with one example.
- PRDs live in the plan repo of the team. `agi run products list` names each product and the folder of its PRDs. If it says the repository is not connected, stop: the user runs `agi run plan repo connect` first.
- `agi run prd new <product> <slug> "<title>"` makes the file with the next free id and prints both. Then edit that file only. Never create, move or delete one yourself.
- agi commands commit and push the PRDs, drafts too. Run no git command there, and read each `warning:` line.
- A rule keeps its id when it changes. Mark a removed rule deprecated and never reuse its id.

## Ready or not

- Ready means `agi run prd check <file>` passes. It prints `<file>: ready`, or one line per fault and exits 1.
- It checks: SaaS scope set, at least one live rule, each rule with an example (an `Ejemplo` line), out-of-scope filled, no open question that blocks a live rule, no other PRD beside it with its id.
- It cannot judge if a rule makes sense. Review for gaps and contradictions too. Only then `/prd` sets the status to ready.
- Run `agi run prd scan <file>` after every write. It looks for secrets. If it exits non-zero, remove the secret and scan again.

## Make tickets

- The user starts `/planning <PRD id>` (on Codex `$planning`) to turn a ready PRD into tickets. It refuses a draft.
- Each live rule needs a ticket whose done-when cites it, such as `(R3)`.
- Ask the user about a gap in the PRD. Planning never edits the PRD.
- `agi guide idea-to-tickets` tells how tickets are cut.

## Fill the sprint

- The user starts `/sprint plan` (on Codex `$sprint`). It takes the PRDs that fit the capacity, by the points of their open tickets. You recommend, the user picks.
- Sprint pages and the roadmap are in the plan repo too. The rules for PRD files hold: agi makes, removes and shares them; you only edit.
- `agi run sprint next` prints the next sprint, its days and its capacity. Until three sprints are closed that is an estimate: ask the user for the points. Then it is the mean of the last three. `agi run sprint new` makes its page.
- `agi run sprint backlog` lists the open tickets with their points. `agi run sprint take <label> <ticket>...` puts tickets in, `agi run sprint drop <ticket>...` takes them out.
- `agi run sprint tally` prints the points of the open sprint, done and in progress. Only tickets in plans of the plan repo count, not one that is only in Kaneo. Never add points up yourself.
- `/sprint status` reports and `/sprint close` records the velocity.

## Example

A shop asks: "Cashiers need to void a sale."

1. The user runs `/prd`. You run `agi run prd new pos void-sale "Void a sale"`, which prints `PRD-POS-001` and its file. Write this rule in it:

```md
### R1
**Void before closing**

A cashier can void a sale until the register closes.
Ejemplo: La venta de las 10:00 se anula a las 11:00.
```

2. Run `agi run prd check <file>`. Fix each fault, review the rule, set it ready.
3. Run `agi run prd scan <file>`. It also shares the PRD.
4. The user runs `/planning PRD-POS-001`. A ticket's done-when says "a test voids an open sale (R1)", and its size is P3.
5. The user runs `/sprint plan` and picks `PRD-POS-001`: its 3 points fit the capacity. You run `agi run sprint new`, then `agi run sprint take` with the label it printed and the ticket.
