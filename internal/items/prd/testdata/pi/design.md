---
name: design-source-of-truth
description: Use in this project's /planning, /brief and /continue runs, and before any product decision or code for work that has a design in Figma or FigCraft. The design is the source of truth here; this skill finds and asks for the designs, runs the design questions, traces every requirement to a design node or marks it "not in the design", checks that nothing is missing, keeps designs fresh and compares the result against the design. A design is only read, never changed.
---

# Design source of truth

The design holds this project's product decisions: flows, screens, states, edge cases and copy. Read it before you decide or build, and trace every requirement to the node it comes from. Never invent a design decision the design does not contain: ask. Never change a design. The rules below hold for every design tool; **Adapters** says how each tool (Figma, FigCraft) names, reads and protects a design.

## Modes

| Track | Mode | Human design review (F6) |
| --- | --- | --- |
| design-led | `required` | yes |
| frontend | `suggested` | no |
| backend | `suggested` | no |
| other | `off` | no |

- **required**: every gate blocks until it passes, or until the user waives it with a reason (recorded `waived`, decided by the user).
- **suggested**: ask once. When no design is given or the design cannot be read, record `skipped` or `degraded` with the reason and go on; trace and check whatever designs were given.
- **off**: no gates for that track; record its track and go on.

A run's argument may tighten a mode (`design=required`; the older `figma=required` means the same); loosening one takes the user's waiver.

## Tracks

Every ticket has a track; the plan's track is its tickets' default.

- **design-led**: the work starts in the design; planning reads the designs first.
- **frontend**: screens, components or flows a user sees.
- **backend**: the data, contracts and rules those screens use.
- **other**: no screen is involved (infra, refactors, jobs, hotfixes that change no UI).

Record each in `design_tracks` with its reason. Putting work in `other` while any track is `required` needs the user's confirmation (decided by the user); otherwise record your reason (decided by recommendation). A ticket's mode is its track's mode.

## Design references

- **Links**: a link's form picks its adapter (a `figma.com` URL is Figma, a `figcraft:` link is FigCraft); the adapter says how it names a file and a node.
- **Minimum**: a frame, section or node; a page only for the design-led inventory (F1), whose frames the user then confirms. A whole-file link is refused: ask for the page, section or frames.
- **Design-led planning input**: FigJam boards and spec documents are read as facts (`facts.source` is the node URL); their screens become elements.
- A design-system or library file is a source of tokens and components, not of requirements.
- Two versions of one screen (`v2`, `final`): ask which is current and mark the other `superseded`.
- Mobile and desktop frames of one screen are one screen with breakpoint variants.

## Reading the design

- **Who reads**: `ladder-designer-balanced` reads the design (`ladder-designer-fast` for one value or token, `ladder-designer-deep` when balanced missed values); `ladder-user-experience-balanced` analyzes flows across screens. Each handoff starts with `Phase: design`, names the adapter and gives the file and node IDs. Raw tool output stays in the agent; it replies with element rows. When those agents are not installed, read the design yourself under the same rules.
- **Read only**: never call a tool that changes a design file (each adapter lists them), and never ask an agent to change a design. What the design should fix goes to the report's **Design follow-ups**.
- **Cost**: read structure only on the referenced nodes, never on a whole page or file; read the full design context only on the nodes of the ticket being built; take screenshots only for the design check and the human review; read tokens from the design's variables. Elements are cached in the store, so later steps read the store instead of the design.
- **Availability**: before the first gate, have the designer read one referenced node. When the design cannot be read in a required track, stop before any product decision, say what is missing (what the adapter needs) and offer the waiver. In a suggested track, record `degraded`, put the warning on the brief's `Design gate:` line and mark design checks `unverifiable`. Never guess a design from a link or a frame name.

## Adapters

### Figma

- **Links**: `figma.com/design/<fileKey>/<name>?node-id=<a>-<b>` is node `<a>:<b>` of file `<fileKey>`; a `/branch/<branchKey>/` URL uses the branch key; `/board/` is a FigJam board, `/spec/` a Figma spec document.
- **Reading**: `get_metadata` for structure, only on the referenced nodes and never on a whole page or file; `get_design_context` only on the nodes of the ticket being built; `get_screenshot` only for the design check and the human review; `get_variable_defs` for tokens.
- **Read only**: never call `use_figma`, `generate_figma_design`, `upload_assets`, `add_code_connect_map`, `send_code_connect_mappings`.
- **Needs**: the Figma MCP server installed and authorized for this agent.

### FigCraft

- **Links**: `figcraft:<path>#<node>`, such as `figcraft:pos/x.fig#12:3`, is node `<node>` of the file at `<path>`, relative to this machine's design root.
- **Reading**: `open_file` on the linked file, then `get_node` for structure, only on the referenced nodes and never on a whole page or file (`inspect_document` only with the node as its scope); `design_context` only on the nodes of the ticket being built; `screenshot` only for the design check and the human review; `design_context` for tokens.
- **Read only**: never call `create_node`, `set_properties`, `batch`, `run_command`, `save_file`, `type_text`, `key`, `pointer`, `undo`, `redo`, `sync_mappings`.
- **Needs**: the FigCraft MCP server installed for this agent, allowed to read the design root, and the design root set.
- **Design root**: the `design_root` key of agent-config's user config, set once per machine and never written into a repository, a brief or a template. Read it with `agent-config config --json`: it is `config.design_root`, and `path` is the config file. When `design_root` is missing, do not guess a folder and do not skip the link: stop that step and tell the user to add `"design_root": "<folder that holds the .fig files>"` to the config file at the printed `path`, then run the step again.

## Gates

| Gate | When | Passes when | Blocks when |
| --- | --- | --- | --- |
| F1 Inventory | planning step 2 for design-led work; for the rest, the first of planning or brief that can get the designs | every ticket in a gated track has its designs or a recorded waiver; for design-led work the user confirmed the frame list | a required-track ticket without designs, a whole-file link, the design unreadable |
| F2 Design Q&A | planning step 3, or brief step 1 when planning had no designs | every question is answered and every in-scope screen has its four states | a question open, a state undecided |
| F3 Coverage | planning step 6, and the brief before it writes | `SELECT * FROM design_coverage;` returns no row | any row |
| F4 Freshness | the brief, each ticket before Explore, the epic close | the re-read elements equal the stored ones | a pinned node changed or is gone |
| F5 Design check | each ticket after Review, and the whole epic at its close | no open gap whose action is fix or ask | an open ask gap |
| F6 Human design review | the epic close, for the tracks marked yes above | the user approves | feedback still open |

Record every outcome in `design_gates`: the gate, its scope (`plan`, an epic ID or a ticket ID), its status (`passed`, `blocked`, `waived`, `skipped`, `degraded`), the reason and who decided. A `waived` gate is always decided by the user.

### F1 Inventory

1. Collect the references from the request, the epic, its tickets and the store. For each ticket in a gated track without one, ask for its design links (Figma frame or node URLs, or FigCraft links), several tickets per question.
2. Have the designer list the structure of each reference: frames, text, components and prototype links. Store each reference in `design_designs` (D1, D2, …) and each element in `design_elements` (E1, E2, …), with copy word for word in `value`.
3. **Neighbors**: have the designer list sibling frames of each referenced frame that look related (the same name stem, state names) and the frames a prototype link leads to. Store them as `candidate` designs and ask the user which are in scope.
4. For design-led work, show the frame list and ask the user to confirm the scope.

### F2 Design Q&A

For every in-scope screen and flow, go through the flows and how the user moves between screens, the states (empty, loading, error, success), edge cases, validation, permissions, copy, and the data each screen needs. Read what the design already answers; ask only where it is silent, ambiguous or contradicts itself. Each question names its node, shows what the design has and carries a recommended answer. Record the answers in `decisions`, and each screen state in `design_states` as a `node`, a `decision` or `not_applicable`. A state the design lacks is never invented: it is a question.

**Backend**: derive what the UI needs, never visual details: fields and their types; lists (page size, sorting, filtering, pagination); actions and the contract each one calls; validation rules and their messages; error states and the errors behind them; controls that depend on permissions; empty results; async work and its progress. The design decides what users see and can do; engineering decides how (cursor or offset paging, storage, protocols), so those are not design questions.

### F3 Coverage: nothing missing

Every "done when" criterion of a ticket in a gated track is one row in `design_requirements` (R1, R2, …), traced in `design_trace` to the elements it implements, or `origin = 'not_in_design'` (not in the design, whatever the tool) with who decided it. Every in-scope element is traced, or set `out_of_scope` or `deferred` (to a ticket) with a reason. `design_coverage` lists what is still missing, one row per problem: unconfirmed neighbors, stale designs, untraced elements, untraced requirements and missing screen states. It passes with no row. In a suggested track each row becomes an open item in the brief's `## Gaps` instead of blocking.

### F4 Freshness

The stored element rows are the pin; `design_designs.version` holds the file version when the tools return one. To check, the designer re-reads the pinned nodes and replies with the elements added, removed or changed. On any change, mark the design `stale`, list the affected R# and tickets, record a `change` gap, and stop the ticket until the user chooses: adopt the change (update the elements and the trace, reopen the affected tickets) or keep the pin (record it). Never adopt a change in the middle of a ticket on your own.

### F5 Design check

After the ticket's Review, compare the result against the design, not only against the brief:

- **frontend and design-led**: the designer gets the ticket's elements (node IDs), its requirements and the changed files (from `git diff --stat`). It reads those files and, through the adapter, the screenshot and design context of the nodes, and compares structure, components, states, copy (exactly), tokens, interactions and navigation, validation, permission-dependent controls and the designed breakpoints.
- **backend**: `ladder-reviewer-balanced` (`Phase: review`) gets the diff range and the ticket's UI-need elements from the store, and compares fields, types and nullability, pagination, sorting and filtering, validation rules and their errors, permission rules, empty results and async behavior. It calls no design tool: the stored elements are the snapshot.
- Code with no requirement behind it is an `extra` gap.

Write each gap to `design_gaps` and report:

```
Design gap report: <ticket or epic> (<track>). Pins: D3 fresh, D4 fresh
Verdict: gaps (<n> fix, <n> ask, <n> defer) | clean

| Gap | Element | Node | Expected (design) | Actual (code) | Kind | Severity | Action |
| --- | --- | --- | --- | --- | --- | --- | --- |
| X1 | E14 empty state | <node URL> | "No invoices yet" and a "Create invoice" button | missing | missing | high | fix |

Not checked: <element, why>
```

Kinds: `missing`, `differs`, `extra`, `stale`, `unverifiable`. Actions: **fix** goes to the Fix phase like a review finding, then back to Review; **ask** is a design-versus-code decision for the user, which stops a required-track ticket and is reported for a suggested one; **defer** becomes a gap ticket. The ticket's Final check needs no open fix or ask gap.

### F6 Human design review

At the epic close, after the closing review passes and before the epic PR or Done, show the user each screen side by side (the design's screenshot, and the built screen when the app can run) with the epic's gap report, and ask them to approve or give feedback. Feedback becomes gap tickets that name their node, or an accepted deviation recorded in `decisions`. Until the user approves, the epic's status is `awaiting design review`.

## Conflicts and incomplete designs

The design wins by default. When the design and the code (or a constraint) disagree, or the design is incomplete, record a `conflict` gap, ask the user and record the answer. A deviation the user approves is marked in the brief "deviates from the design: <reason>, approved by the user" and listed under **Design follow-ups**.

## Plan store tables

Create them in the plan store before its first design write. Every statement is safe to repeat, and no existing table changes. Start every write with `PRAGMA busy_timeout = 5000; PRAGMA foreign_keys = ON;`.

```sql
CREATE TABLE IF NOT EXISTS design_tracks (
  scope TEXT PRIMARY KEY,
  track TEXT NOT NULL CHECK (track IN ('design-led', 'frontend', 'backend', 'other')),
  reason TEXT NOT NULL,
  decided_by TEXT NOT NULL CHECK (decided_by IN ('user', 'recommendation'))
);
CREATE TABLE IF NOT EXISTS design_designs (
  id TEXT PRIMARY KEY,
  url TEXT NOT NULL,
  file_key TEXT NOT NULL,
  node_id TEXT,
  scope_kind TEXT NOT NULL CHECK (scope_kind IN ('page', 'section', 'frame', 'node', 'board', 'spec')),
  name TEXT NOT NULL,
  version TEXT,
  checked_at TEXT NOT NULL DEFAULT (datetime('now')),
  status TEXT NOT NULL DEFAULT 'in_scope' CHECK (status IN ('candidate', 'in_scope', 'out_of_scope', 'stale', 'superseded')),
  reason TEXT
);
CREATE TABLE IF NOT EXISTS design_elements (
  id TEXT PRIMARY KEY,
  design_id TEXT NOT NULL REFERENCES design_designs(id),
  node_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('screen', 'state', 'transition', 'copy', 'field', 'action', 'validation', 'permission', 'data', 'component', 'token')),
  screen_id TEXT REFERENCES design_elements(id),
  label TEXT NOT NULL,
  value TEXT,
  status TEXT NOT NULL DEFAULT 'in_scope' CHECK (status IN ('in_scope', 'out_of_scope', 'deferred')),
  reason TEXT,
  deferred_to TEXT REFERENCES tickets(id) ON DELETE SET NULL,
  CHECK (status = 'in_scope' OR reason IS NOT NULL)
);
CREATE TABLE IF NOT EXISTS design_states (
  screen_id TEXT NOT NULL REFERENCES design_elements(id),
  state TEXT NOT NULL CHECK (state IN ('empty', 'loading', 'error', 'success')),
  source TEXT NOT NULL CHECK (source IN ('node', 'decision', 'not_applicable')),
  element_id TEXT REFERENCES design_elements(id),
  decision_id INTEGER REFERENCES decisions(id),
  PRIMARY KEY (screen_id, state)
);
CREATE TABLE IF NOT EXISTS design_requirements (
  id TEXT PRIMARY KEY,
  ticket_id TEXT REFERENCES tickets(id) ON DELETE CASCADE,
  statement TEXT NOT NULL,
  origin TEXT NOT NULL CHECK (origin IN ('figma', 'not_in_design', 'not_in_figma')),
  decided_by TEXT CHECK (decided_by IN ('user', 'recommendation')),
  decision_id INTEGER REFERENCES decisions(id),
  CHECK (origin = 'figma' OR decided_by IS NOT NULL)
);
CREATE TABLE IF NOT EXISTS design_trace (
  requirement_id TEXT NOT NULL REFERENCES design_requirements(id) ON DELETE CASCADE,
  element_id TEXT NOT NULL REFERENCES design_elements(id),
  PRIMARY KEY (requirement_id, element_id)
);
CREATE TABLE IF NOT EXISTS design_gates (
  id INTEGER PRIMARY KEY,
  gate TEXT NOT NULL CHECK (gate IN ('F1', 'F2', 'F3', 'F4', 'F5', 'F6')),
  scope TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('passed', 'blocked', 'waived', 'skipped', 'degraded')),
  reason TEXT,
  decided_by TEXT CHECK (decided_by IN ('user', 'recommendation', 'check')),
  at TEXT NOT NULL DEFAULT (datetime('now')),
  CHECK (status <> 'waived' OR decided_by = 'user')
);
CREATE TABLE IF NOT EXISTS design_gaps (
  id INTEGER PRIMARY KEY,
  ticket_id TEXT REFERENCES tickets(id) ON DELETE CASCADE,
  epic_id TEXT REFERENCES epics(id) ON DELETE CASCADE,
  element_id TEXT REFERENCES design_elements(id),
  kind TEXT NOT NULL CHECK (kind IN ('missing', 'differs', 'extra', 'stale', 'unverifiable', 'conflict', 'change')),
  expected TEXT,
  actual TEXT,
  severity TEXT NOT NULL CHECK (severity IN ('low', 'medium', 'high')),
  action TEXT NOT NULL CHECK (action IN ('fix', 'ask', 'defer')),
  status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'fixed', 'accepted', 'ticketed', 'dismissed')),
  resolution TEXT
);
CREATE VIEW IF NOT EXISTS design_coverage AS
SELECT 'unconfirmed_design' AS problem, d.id AS item, d.name AS detail
FROM design_designs d WHERE d.status = 'candidate'
UNION ALL
SELECT 'stale_design', d.id, d.name FROM design_designs d WHERE d.status = 'stale'
UNION ALL
SELECT 'untraced_element', e.id, e.label FROM design_elements e
JOIN design_designs d ON d.id = e.design_id AND d.status IN ('in_scope', 'stale')
WHERE e.status = 'in_scope'
  AND NOT EXISTS (SELECT 1 FROM design_trace t WHERE t.element_id = e.id)
UNION ALL
SELECT 'untraced_requirement', r.id, r.statement FROM design_requirements r
WHERE r.origin = 'figma'
  AND NOT EXISTS (SELECT 1 FROM design_trace t WHERE t.requirement_id = r.id)
UNION ALL
SELECT 'missing_state', s.id || ':' || st.state, s.label
FROM design_elements s
JOIN design_designs d ON d.id = s.design_id AND d.status IN ('in_scope', 'stale')
CROSS JOIN (SELECT 'empty' AS state UNION ALL SELECT 'loading' UNION ALL SELECT 'error' UNION ALL SELECT 'success') st
WHERE s.kind = 'screen' AND s.status = 'in_scope'
  AND NOT EXISTS (SELECT 1 FROM design_states x WHERE x.screen_id = s.id AND x.state = st.state);
CREATE VIEW IF NOT EXISTS figma_tracks AS SELECT * FROM design_tracks;
CREATE VIEW IF NOT EXISTS figma_designs AS SELECT * FROM design_designs;
CREATE VIEW IF NOT EXISTS figma_elements AS SELECT * FROM design_elements;
CREATE VIEW IF NOT EXISTS figma_states AS SELECT * FROM design_states;
CREATE VIEW IF NOT EXISTS figma_requirements AS SELECT * FROM design_requirements;
CREATE VIEW IF NOT EXISTS figma_trace AS SELECT * FROM design_trace;
CREATE VIEW IF NOT EXISTS figma_gates AS SELECT * FROM design_gates;
CREATE VIEW IF NOT EXISTS figma_gaps AS SELECT * FROM design_gaps;
CREATE VIEW IF NOT EXISTS figma_coverage AS SELECT * FROM design_coverage;
```

A store made before the rename still holds the `figma_*` tables: `SELECT type FROM sqlite_master WHERE name = 'figma_tracks';` returns `table`. `agi query` migrates it on its first run, after a backup to `<store>.before-design`. Anywhere else, back the store up (`VACUUM INTO '<store>.before-design'`) and run this once with `sqlite3 -bail <store>`, so the first failing statement stops it and its transaction rolls back (a fallback without `-bail` must stop at the first error too); then `SELECT type FROM sqlite_master WHERE name = 'figma_tracks';` no longer returns `table`. The old names stay as read-only views:

```sql
PRAGMA busy_timeout = 5000;
BEGIN IMMEDIATE;
PRAGMA defer_foreign_keys = ON;
DROP VIEW IF EXISTS figma_coverage;
CREATE TABLE IF NOT EXISTS design_tracks (
  scope TEXT PRIMARY KEY,
  track TEXT NOT NULL CHECK (track IN ('design-led', 'frontend', 'backend', 'other')),
  reason TEXT NOT NULL,
  decided_by TEXT NOT NULL CHECK (decided_by IN ('user', 'recommendation'))
);
CREATE TABLE IF NOT EXISTS design_designs (
  id TEXT PRIMARY KEY,
  url TEXT NOT NULL,
  file_key TEXT NOT NULL,
  node_id TEXT,
  scope_kind TEXT NOT NULL CHECK (scope_kind IN ('page', 'section', 'frame', 'node', 'board', 'spec')),
  name TEXT NOT NULL,
  version TEXT,
  checked_at TEXT NOT NULL DEFAULT (datetime('now')),
  status TEXT NOT NULL DEFAULT 'in_scope' CHECK (status IN ('candidate', 'in_scope', 'out_of_scope', 'stale', 'superseded')),
  reason TEXT
);
CREATE TABLE IF NOT EXISTS design_elements (
  id TEXT PRIMARY KEY,
  design_id TEXT NOT NULL REFERENCES design_designs(id),
  node_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('screen', 'state', 'transition', 'copy', 'field', 'action', 'validation', 'permission', 'data', 'component', 'token')),
  screen_id TEXT REFERENCES design_elements(id),
  label TEXT NOT NULL,
  value TEXT,
  status TEXT NOT NULL DEFAULT 'in_scope' CHECK (status IN ('in_scope', 'out_of_scope', 'deferred')),
  reason TEXT,
  deferred_to TEXT REFERENCES tickets(id) ON DELETE SET NULL,
  CHECK (status = 'in_scope' OR reason IS NOT NULL)
);
CREATE TABLE IF NOT EXISTS design_states (
  screen_id TEXT NOT NULL REFERENCES design_elements(id),
  state TEXT NOT NULL CHECK (state IN ('empty', 'loading', 'error', 'success')),
  source TEXT NOT NULL CHECK (source IN ('node', 'decision', 'not_applicable')),
  element_id TEXT REFERENCES design_elements(id),
  decision_id INTEGER REFERENCES decisions(id),
  PRIMARY KEY (screen_id, state)
);
CREATE TABLE IF NOT EXISTS design_requirements (
  id TEXT PRIMARY KEY,
  ticket_id TEXT REFERENCES tickets(id) ON DELETE CASCADE,
  statement TEXT NOT NULL,
  origin TEXT NOT NULL CHECK (origin IN ('figma', 'not_in_design', 'not_in_figma')),
  decided_by TEXT CHECK (decided_by IN ('user', 'recommendation')),
  decision_id INTEGER REFERENCES decisions(id),
  CHECK (origin = 'figma' OR decided_by IS NOT NULL)
);
CREATE TABLE IF NOT EXISTS design_trace (
  requirement_id TEXT NOT NULL REFERENCES design_requirements(id) ON DELETE CASCADE,
  element_id TEXT NOT NULL REFERENCES design_elements(id),
  PRIMARY KEY (requirement_id, element_id)
);
CREATE TABLE IF NOT EXISTS design_gates (
  id INTEGER PRIMARY KEY,
  gate TEXT NOT NULL CHECK (gate IN ('F1', 'F2', 'F3', 'F4', 'F5', 'F6')),
  scope TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('passed', 'blocked', 'waived', 'skipped', 'degraded')),
  reason TEXT,
  decided_by TEXT CHECK (decided_by IN ('user', 'recommendation', 'check')),
  at TEXT NOT NULL DEFAULT (datetime('now')),
  CHECK (status <> 'waived' OR decided_by = 'user')
);
CREATE TABLE IF NOT EXISTS design_gaps (
  id INTEGER PRIMARY KEY,
  ticket_id TEXT REFERENCES tickets(id) ON DELETE CASCADE,
  epic_id TEXT REFERENCES epics(id) ON DELETE CASCADE,
  element_id TEXT REFERENCES design_elements(id),
  kind TEXT NOT NULL CHECK (kind IN ('missing', 'differs', 'extra', 'stale', 'unverifiable', 'conflict', 'change')),
  expected TEXT,
  actual TEXT,
  severity TEXT NOT NULL CHECK (severity IN ('low', 'medium', 'high')),
  action TEXT NOT NULL CHECK (action IN ('fix', 'ask', 'defer')),
  status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'fixed', 'accepted', 'ticketed', 'dismissed')),
  resolution TEXT
);
INSERT INTO design_tracks (scope, track, reason, decided_by) SELECT scope, track, reason, decided_by FROM figma_tracks;
INSERT INTO design_designs (id, url, file_key, node_id, scope_kind, name, version, checked_at, status, reason) SELECT id, url, file_key, node_id, scope_kind, name, version, checked_at, status, reason FROM figma_designs;
INSERT INTO design_elements (id, design_id, node_id, kind, screen_id, label, value, status, reason, deferred_to) SELECT id, design_id, node_id, kind, screen_id, label, value, status, reason, deferred_to FROM figma_elements;
INSERT INTO design_states (screen_id, state, source, element_id, decision_id) SELECT screen_id, state, source, element_id, decision_id FROM figma_states;
INSERT INTO design_requirements (id, ticket_id, statement, origin, decided_by, decision_id) SELECT id, ticket_id, statement, origin, decided_by, decision_id FROM figma_requirements;
INSERT INTO design_trace (requirement_id, element_id) SELECT requirement_id, element_id FROM figma_trace;
INSERT INTO design_gates (id, gate, scope, status, reason, decided_by, at) SELECT id, gate, scope, status, reason, decided_by, at FROM figma_gates;
INSERT INTO design_gaps (id, ticket_id, epic_id, element_id, kind, expected, actual, severity, action, status, resolution) SELECT id, ticket_id, epic_id, element_id, kind, expected, actual, severity, action, status, resolution FROM figma_gaps;
DROP TABLE figma_gaps;
DROP TABLE figma_gates;
DROP TABLE figma_trace;
DROP TABLE figma_requirements;
DROP TABLE figma_states;
DROP TABLE figma_elements;
DROP TABLE figma_designs;
DROP TABLE figma_tracks;
CREATE VIEW IF NOT EXISTS design_coverage AS
SELECT 'unconfirmed_design' AS problem, d.id AS item, d.name AS detail
FROM design_designs d WHERE d.status = 'candidate'
UNION ALL
SELECT 'stale_design', d.id, d.name FROM design_designs d WHERE d.status = 'stale'
UNION ALL
SELECT 'untraced_element', e.id, e.label FROM design_elements e
JOIN design_designs d ON d.id = e.design_id AND d.status IN ('in_scope', 'stale')
WHERE e.status = 'in_scope'
  AND NOT EXISTS (SELECT 1 FROM design_trace t WHERE t.element_id = e.id)
UNION ALL
SELECT 'untraced_requirement', r.id, r.statement FROM design_requirements r
WHERE r.origin = 'figma'
  AND NOT EXISTS (SELECT 1 FROM design_trace t WHERE t.requirement_id = r.id)
UNION ALL
SELECT 'missing_state', s.id || ':' || st.state, s.label
FROM design_elements s
JOIN design_designs d ON d.id = s.design_id AND d.status IN ('in_scope', 'stale')
CROSS JOIN (SELECT 'empty' AS state UNION ALL SELECT 'loading' UNION ALL SELECT 'error' UNION ALL SELECT 'success') st
WHERE s.kind = 'screen' AND s.status = 'in_scope'
  AND NOT EXISTS (SELECT 1 FROM design_states x WHERE x.screen_id = s.id AND x.state = st.state);
CREATE VIEW IF NOT EXISTS figma_tracks AS SELECT * FROM design_tracks;
CREATE VIEW IF NOT EXISTS figma_designs AS SELECT * FROM design_designs;
CREATE VIEW IF NOT EXISTS figma_elements AS SELECT * FROM design_elements;
CREATE VIEW IF NOT EXISTS figma_states AS SELECT * FROM design_states;
CREATE VIEW IF NOT EXISTS figma_requirements AS SELECT * FROM design_requirements;
CREATE VIEW IF NOT EXISTS figma_trace AS SELECT * FROM design_trace;
CREATE VIEW IF NOT EXISTS figma_gates AS SELECT * FROM design_gates;
CREATE VIEW IF NOT EXISTS figma_gaps AS SELECT * FROM design_gaps;
CREATE VIEW IF NOT EXISTS figma_coverage AS SELECT * FROM design_coverage;
COMMIT;
```

A Kaneo epic without a plan store keeps its references and its trace in the brief's `## Design` section, and each of its tickets in a gated track gets a `Design: <node links>` line (Figma URLs or FigCraft links).

**Older names.** These labels used to name Figma, and the old names stay accepted: read `Figma gate:` as `Design gate:`, a ticket's `Figma:` line as its `Design:` line, `figma=required` as `design=required` and the origin `not_in_figma` as `not_in_design`. Write only the new names, except in a store whose `design_requirements` predates `not_in_design` (`SELECT instr(sql, 'not_in_design') FROM sqlite_master WHERE type = 'table' AND name = 'design_requirements';` returns 0): it takes only `not_in_figma` until `agi query` rebuilds the table, which it does on its first run, after the same backup.

## The brief's Design section

```markdown
## Design

Design gate: passed | waived (<reason>) | skipped (<reason>) | degraded (<reason>)
Pins: D1 <name> <node URL> (fresh), ...
Design coverage: <traced>/<in scope> elements · <traced>/<from the design> requirements · <n> stale · <n> unconfirmed neighbors

| R# | Requirement | Ticket | Design node | Status |
| --- | --- | --- | --- | --- |

### Not in the design

- R7 <requirement>: decided by the user (<decision>)

### Design follow-ups

- <what the design should fix or add, with its node>
```

## PRD rules

A ticket built from a PRD carries its rules as facts sourced `prd:<id>#rN`, such as `prd:PRD-POS-001#r3`. Those rules are requirements the design must answer, so they join the gates below.

- **Status at run time.** Never trust a status recorded in the store, a brief or a ticket: at each run, run `agent-config prd find <PRD id>`, which prints the PRD file path, and read the file's frontmatter `status`. The PRD is ready when it is `ready` or `building`; only then do these rules apply. When it is `draft`, `shipped` or `archived`, or `agent-config prd find` fails (show its error), say so and treat the ticket as having no PRD.
- **Read only.** Never write, move or commit the PRD file: `/prd` owns every change to it. What the PRD should fix goes to the report's follow-ups.
- **Rules are requirements.** In F3, each live rule the ticket covers (a `prd:<id>#rN` fact not marked deprecated) is one `design_requirements` row that cites its R#, such as `(R3)`. Trace it to the elements that show it, or set `origin = 'not_in_design'` with `decided_by` naming the rule (`prd:<id>#rN`) when no screen shows it (a calculation, a permission check). A rule the design contradicts is an `ask` gap in F5 naming the R# and the node; never pick the design's or the PRD's side yourself.
- **Backend track.** While a ticket's PRD is ready, its backend track is at least **suggested**, even when the backend mode above is off: the PRD's rules are what the backend's data, contracts and rules enforce. A required backend track stays required. In F2, derive for each rule the fields, contracts, validation and errors the backend needs, and check them against the data and contracts the screens use.
- **PRD designs.** The PRD frontmatter `designs` lists its design links; each is an F1 reference of the tickets built from that PRD. Resolve a `figcraft:<path>#<node>` link against the `design_root` that `agent-config products list --json` prints at its top level, never a folder you guess. When it prints no `design_root`, stop that step and follow the FigCraft adapter's **Design root** rule.
