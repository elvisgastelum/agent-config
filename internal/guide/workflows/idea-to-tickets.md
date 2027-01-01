# Turn an idea into tickets that can be built

Items: `planning` interviews and drafts, `brief` prepares a fresh session, `continue` builds tickets.

## Facts and decisions

- Look up every fact the code, the board or the tools can answer. Never ask the user for one.
- Ask the user only for decisions: what they alone can choose.
- Give each question a recommended answer and why. When they skip it, take the recommendation and record it as such.

## Plan store

- Create the plan: `agi run plan new <kind> <name> "<request>"`. Kinds: fix, ticket, feat, epic, project. The name is short kebab-case. Its output names the plan id.
- Record facts, decisions and findings as they settle, with `agi run query --plan <id> "<SQL>"`, one statement per call.
- Name the columns of every insert, leave the id out, end with `RETURNING id`. agi makes each id, such as `BOE-7K2MX`, and refuses yours. So insert epics first, then tickets, then `blocks` (`blocker`, `blocked`; no id).
- Quote ids. `agi run find <id>` shows what one is.
- Read back with small selects, never a full dump: `agi run query --plan <id> --json "SELECT topic, answer FROM decisions"`.

What goes where:

- `plan`: title, kind, request, outcome.
- `facts`: topic, fact, source. Always say where a fact came from.
- `decisions`: topic, question, answer, why, decided_by (`user` or `recommendation`).
- `findings`: kind (`gap`, `red_flag`, `smell`, `risk`), lens, detail, why, recommendation, status.
- `tickets`, `blocks`, `epics`: the work and its order.

The plan lives in `.plans/<MM-yyyy>/<name>/`, or in the team's plan repo when the repository is connected to one, so a later session can read it.

## Gaps before drafting

- Hunt for gaps, red flags, smells and risks before you write any ticket: edge cases, failures, data, tests, rollout.
- Store each one in `findings`. Turn every open gap into a question for the user.

## Tickets

Each ticket has:

- a title and an outcome;
- done-when that a test or a person can check;
- a size: P1, P2, P3 or P5. Over P5, split it;
- touches: every path it will change.

Tickets live in Kaneo when the `kaneo-work-tracking` skill is installed and the `kaneo` MCP server answers, else in the plan. The item `track` in the mode `kaneo` installs both.

A good done-when names the check: "a test shows only the member rows", "the page lists ten rows". "Works well" is not one.

## Build later

- Planning changes no code and no file outside the plan.
- A fresh session builds. The user runs `/continue <ID>` or `/brief <epic>` (on Codex `$continue`, `$brief`). Never start them or `/planning` yourself.

## Example

The user says: "Let members export their bookings."

1. Run `agi run plan new feat booking-export "Let members export their bookings"`. Its output names the plan `12-2026/booking-export`.
2. Find the fact yourself, then store it:

```sh
agi run query --plan 12-2026/booking-export "INSERT INTO facts (topic, fact, source) VALUES ('bookings', 'No export exists', 'src/bookings/routes.ts') RETURNING id"
```

3. Ask: "CSV or PDF? I recommend CSV: members can open it in a spreadsheet." They pick CSV:

```sh
agi run query --plan 12-2026/booking-export "INSERT INTO decisions (topic, question, answer, why, decided_by) VALUES ('format', 'CSV or PDF?', 'CSV', 'Opens in a spreadsheet', 'user') RETURNING id"
```

4. Hunt gaps. One is open, so store it:

```sh
agi run query --plan 12-2026/booking-export "INSERT INTO findings (kind, lens, detail, why, recommendation) VALUES ('gap', 'security', 'Who may export?', 'Bookings hold personal data', 'Only the member') RETURNING id"
```

5. Ask it. Store the answer in `decisions`, set the finding to `resolved`, then draft:

```sh
agi run query --plan 12-2026/booking-export "INSERT INTO tickets (title, outcome, done_when, size, touches) VALUES ('Export bookings as CSV', 'A member downloads their bookings', 'A test shows only the member rows', 'P3', 'src/bookings/export.ts, src/bookings/export.test.ts') RETURNING id"
```

6. Report, then stop. The user starts a fresh session to build.
