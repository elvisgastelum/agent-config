// The figma-source-of-truth catalog item: a mode per track, the skill that holds every rule (the
// gates, the plan store tables, traceability, the design check), and the short sections /planning,
// /brief and /continue render when the item is installed at their scope. Figma is only read.

import { phase } from "./loop.ts";
import { STORE_WRITE_PREFIX } from "./planning.ts";
import { agentName } from "./tiers.ts";

/** The catalog item's ID, and the name of the skill it installs. */
export const FIGMA_ITEM = "figma-source-of-truth";
export const FIGMA_SKILL = FIGMA_ITEM;

export const FIGMA_SECTION_HEADING = "## Figma source of truth";

/** The kinds of work a ticket or plan belongs to; `other` is work no screen is involved in. */
export const FIGMA_TRACKS = ["design-led", "frontend", "backend", "other"] as const;
export type FigmaTrack = (typeof FIGMA_TRACKS)[number];

export const FIGMA_MODES = ["required", "suggested", "off"] as const;
export type FigmaMode = (typeof FIGMA_MODES)[number];

/** Defaults for a first install: design-led work starts in Figma, the rest is tried out as suggested. */
export const FIGMA_DEFAULT_MODES: Record<FigmaTrack, FigmaMode> = {
  "design-led": "required",
  frontend: "suggested",
  backend: "suggested",
  other: "off",
};

/** The setting naming which tracks end with a human design review (F6). */
export const HUMAN_REVIEW_KEY = "human-review";
export const HUMAN_REVIEW_NONE = "none";
export const HUMAN_REVIEW_CHOICES = [
  "design-led",
  "design-led,frontend",
  HUMAN_REVIEW_NONE,
] as const;
export const FIGMA_DEFAULT_HUMAN_REVIEW = "design-led";
const HUMAN_REVIEW_SEPARATOR = ",";

/** CLI flags are global, so each setting's flag carries the item's prefix: `--figma-frontend`. */
export const FIGMA_FLAG_PREFIX = "figma-";
export const figmaFlag = (key: string): string => `${FIGMA_FLAG_PREFIX}${key}`;
export const FIGMA_FLAGS = [...FIGMA_TRACKS, HUMAN_REVIEW_KEY].map(figmaFlag);

/** The gates, in the order a piece of work meets them. */
export const FIGMA_GATES = {
  F1: "Inventory",
  F2: "Design Q&A",
  F3: "Coverage",
  F4: "Freshness",
  F5: "Design check",
  F6: "Human design review",
} as const;
export const GATE_STATUSES = ["passed", "blocked", "waived", "skipped", "degraded"] as const;

/** The gap kinds and actions of a design check. */
export const GAP_KINDS = ["missing", "differs", "extra", "stale", "unverifiable"] as const;
export const GAP_ACTIONS = ["fix", "ask", "defer"] as const;

/** The epic status while the human design review is open. */
export const AWAITING_DESIGN_REVIEW = "awaiting design review";

/** The view whose rows are what is still missing; F3 passes when it returns none. */
export const COVERAGE_VIEW = "figma_coverage";
export const COVERAGE_QUERY = `SELECT * FROM ${COVERAGE_VIEW};`;

/** Figma tools that change a file; the item never calls them. */
export const FIGMA_WRITE_TOOLS = [
  "use_figma",
  "generate_figma_design",
  "upload_assets",
  "add_code_connect_map",
  "send_code_connect_mappings",
];

/** The section of the brief that carries the pins, the coverage and the trace. */
export const BRIEF_DESIGN_HEADING = "## Design";
export const FIGMA_GATE_LINE = "Figma gate:";
export const DESIGN_PHASE = "design";

export interface FigmaSettings {
  modes: Record<FigmaTrack, FigmaMode>;
  /** The tracks that end with a human design review. */
  humanReview: FigmaTrack[];
}

const isMode = (value: string | undefined): value is FigmaMode =>
  FIGMA_MODES.includes(value as FigmaMode);

/** An entry's saved settings, with the defaults for any it lacks or holds in an unknown form. */
export function figmaSettings(saved: Record<string, string>): FigmaSettings {
  const modes = Object.fromEntries(
    FIGMA_TRACKS.map((t) => [t, isMode(saved[t]) ? saved[t] : FIGMA_DEFAULT_MODES[t]]),
  ) as Record<FigmaTrack, FigmaMode>;
  const review = HUMAN_REVIEW_CHOICES.includes(saved[HUMAN_REVIEW_KEY] as never)
    ? saved[HUMAN_REVIEW_KEY]!
    : FIGMA_DEFAULT_HUMAN_REVIEW;
  const humanReview =
    review === HUMAN_REVIEW_NONE
      ? []
      : (review.split(HUMAN_REVIEW_SEPARATOR) as FigmaTrack[]).filter((t) => modes[t] !== "off");
  return { modes, humanReview };
}

/** Whether any track has gates: with every track off, the actions render nothing. */
export function figmaActive(settings: FigmaSettings): boolean {
  return FIGMA_TRACKS.some((t) => settings.modes[t] !== "off");
}

const code = (text: string): string => `\`${text}\``;
const agent = code;

const DESIGNER = agentName("design", "balanced");
const DESIGNER_FAST = agentName("design", "fast");
const DESIGNER_DEEP = agentName("design", "deep");
const UX = agentName("ux", "balanced");
const REVIEWER = agentName("review", "balanced");

const on = (settings: FigmaSettings, track: FigmaTrack): boolean => settings.modes[track] !== "off";

/** The tracks whose design check compares screens, among those that are on. */
const screenTracks = (settings: FigmaSettings): FigmaTrack[] =>
  (["frontend", "design-led"] as const).filter((t) => on(settings, t));

/** Who runs the design check for each track that is on, as a sentence fragment. */
function checkers(settings: FigmaSettings): string {
  const screens = screenTracks(settings);
  return [
    screens.length > 0 ? `${agent(DESIGNER)} for ${screens.join(" and ")} tickets` : "",
    on(settings, "backend") ? `${agent(REVIEWER)} for backend tickets` : "",
  ]
    .filter(Boolean)
    .join(" and ");
}

/** The brief's routing rows for the design check, one per kind of check that is on. */
function routingRows(settings: FigmaSettings): string {
  const screens = screenTracks(settings);
  const rows = [
    screens.length > 0 ? `\`design check (${screens.join(", ")})\` → ${agent(DESIGNER)}` : "",
    on(settings, "backend") ? `\`design check (backend)\` → ${agent(REVIEWER)}` : "",
  ].filter(Boolean);
  return rows.length > 0 ? `\n\n  Its \`## Model routing\` adds ${rows.join(" and ")}.` : "";
}

/** The tracks the human review covers, as a sentence fragment. */
function reviewedTracks(settings: FigmaSettings): string {
  return settings.humanReview.length > 0 ? settings.humanReview.join(", ") : HUMAN_REVIEW_NONE;
}

/** One line naming each track's mode and the tracks with a human design review. */
export function modeSummary(settings: FigmaSettings): string {
  const modes = FIGMA_TRACKS.map((t) => `${t} ${code(settings.modes[t])}`).join(", ");
  return `Modes here: ${modes}; human design review (F6): ${reviewedTracks(settings)}.`;
}

/**
 * The tables the item adds to a plan store. Every statement is idempotent and none changes an
 * existing table, so a store without the item stays as it was and running it twice is safe.
 * `figma_coverage` lists what is still missing, one row per problem.
 */
export const FIGMA_SCHEMA = `CREATE TABLE IF NOT EXISTS figma_tracks (
  scope TEXT PRIMARY KEY,
  track TEXT NOT NULL CHECK (track IN (${FIGMA_TRACKS.map((t) => `'${t}'`).join(", ")})),
  reason TEXT NOT NULL,
  decided_by TEXT NOT NULL CHECK (decided_by IN ('user', 'recommendation'))
);
CREATE TABLE IF NOT EXISTS figma_designs (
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
CREATE TABLE IF NOT EXISTS figma_elements (
  id TEXT PRIMARY KEY,
  design_id TEXT NOT NULL REFERENCES figma_designs(id),
  node_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('screen', 'state', 'transition', 'copy', 'field', 'action', 'validation', 'permission', 'data', 'component', 'token')),
  screen_id TEXT REFERENCES figma_elements(id),
  label TEXT NOT NULL,
  value TEXT,
  status TEXT NOT NULL DEFAULT 'in_scope' CHECK (status IN ('in_scope', 'out_of_scope', 'deferred')),
  reason TEXT,
  deferred_to TEXT REFERENCES tickets(id) ON DELETE SET NULL,
  CHECK (status = 'in_scope' OR reason IS NOT NULL)
);
CREATE TABLE IF NOT EXISTS figma_states (
  screen_id TEXT NOT NULL REFERENCES figma_elements(id),
  state TEXT NOT NULL CHECK (state IN ('empty', 'loading', 'error', 'success')),
  source TEXT NOT NULL CHECK (source IN ('node', 'decision', 'not_applicable')),
  element_id TEXT REFERENCES figma_elements(id),
  decision_id INTEGER REFERENCES decisions(id),
  PRIMARY KEY (screen_id, state)
);
CREATE TABLE IF NOT EXISTS figma_requirements (
  id TEXT PRIMARY KEY,
  ticket_id TEXT REFERENCES tickets(id) ON DELETE CASCADE,
  statement TEXT NOT NULL,
  origin TEXT NOT NULL CHECK (origin IN ('figma', 'not_in_figma')),
  decided_by TEXT CHECK (decided_by IN ('user', 'recommendation')),
  decision_id INTEGER REFERENCES decisions(id),
  CHECK (origin = 'figma' OR decided_by IS NOT NULL)
);
CREATE TABLE IF NOT EXISTS figma_trace (
  requirement_id TEXT NOT NULL REFERENCES figma_requirements(id) ON DELETE CASCADE,
  element_id TEXT NOT NULL REFERENCES figma_elements(id),
  PRIMARY KEY (requirement_id, element_id)
);
CREATE TABLE IF NOT EXISTS figma_gates (
  id INTEGER PRIMARY KEY,
  gate TEXT NOT NULL CHECK (gate IN (${Object.keys(FIGMA_GATES)
    .map((g) => `'${g}'`)
    .join(", ")})),
  scope TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN (${GATE_STATUSES.map((s) => `'${s}'`).join(", ")})),
  reason TEXT,
  decided_by TEXT CHECK (decided_by IN ('user', 'recommendation', 'check')),
  at TEXT NOT NULL DEFAULT (datetime('now')),
  CHECK (status <> 'waived' OR decided_by = 'user')
);
CREATE TABLE IF NOT EXISTS figma_gaps (
  id INTEGER PRIMARY KEY,
  ticket_id TEXT REFERENCES tickets(id) ON DELETE CASCADE,
  epic_id TEXT REFERENCES epics(id) ON DELETE CASCADE,
  element_id TEXT REFERENCES figma_elements(id),
  kind TEXT NOT NULL CHECK (kind IN (${[...GAP_KINDS, "conflict", "change"].map((k) => `'${k}'`).join(", ")})),
  expected TEXT,
  actual TEXT,
  severity TEXT NOT NULL CHECK (severity IN ('low', 'medium', 'high')),
  action TEXT NOT NULL CHECK (action IN (${GAP_ACTIONS.map((a) => `'${a}'`).join(", ")})),
  status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'fixed', 'accepted', 'ticketed', 'dismissed')),
  resolution TEXT
);
CREATE VIEW IF NOT EXISTS ${COVERAGE_VIEW} AS
SELECT 'unconfirmed_design' AS problem, d.id AS item, d.name AS detail
FROM figma_designs d WHERE d.status = 'candidate'
UNION ALL
SELECT 'stale_design', d.id, d.name FROM figma_designs d WHERE d.status = 'stale'
UNION ALL
SELECT 'untraced_element', e.id, e.label FROM figma_elements e
JOIN figma_designs d ON d.id = e.design_id AND d.status IN ('in_scope', 'stale')
WHERE e.status = 'in_scope'
  AND NOT EXISTS (SELECT 1 FROM figma_trace t WHERE t.element_id = e.id)
UNION ALL
SELECT 'untraced_requirement', r.id, r.statement FROM figma_requirements r
WHERE r.origin = 'figma'
  AND NOT EXISTS (SELECT 1 FROM figma_trace t WHERE t.requirement_id = r.id)
UNION ALL
SELECT 'missing_state', s.id || ':' || st.state, s.label
FROM figma_elements s
JOIN figma_designs d ON d.id = s.design_id AND d.status IN ('in_scope', 'stale')
CROSS JOIN (SELECT 'empty' AS state UNION ALL SELECT 'loading' UNION ALL SELECT 'error' UNION ALL SELECT 'success') st
WHERE s.kind = 'screen' AND s.status = 'in_scope'
  AND NOT EXISTS (SELECT 1 FROM figma_states x WHERE x.screen_id = s.id AND x.state = st.state);`;

/** The design gap report a design check writes, one per ticket and one for the epic. */
export const GAP_REPORT = `Design gap report: <ticket or epic> (<track>). Pins: D3 fresh, D4 fresh
Verdict: gaps (<n> fix, <n> ask, <n> defer) | clean

| Gap | Element | Figma | Expected (Figma) | Actual (code) | Kind | Severity | Action |
| --- | --- | --- | --- | --- | --- | --- | --- |
| X1 | E14 empty state | <node URL> | "No invoices yet" and a "Create invoice" button | missing | missing | high | fix |

Not checked: <element, why>`;

/** The section the brief adds after its gaps. */
export const BRIEF_DESIGN_TEMPLATE = `${BRIEF_DESIGN_HEADING}

${FIGMA_GATE_LINE} passed | waived (<reason>) | skipped (<reason>) | degraded (<reason>)
Pins: D1 <name> <node URL> (fresh), ...
Design coverage: <traced>/<in scope> elements · <traced>/<from Figma> requirements · <n> stale · <n> unconfirmed neighbors

| R# | Requirement | Ticket | Figma node | Status |
| --- | --- | --- | --- | --- |

### Not in Figma

- R7 <requirement>: decided by the user (<decision>)

### Design follow-ups

- <what Figma should fix or add, with its node>`;

/** The skill: every rule the sections point to, at one place. */
export function figmaSkillMarkdown(settings: FigmaSettings): string {
  const modeRows = FIGMA_TRACKS.map(
    (t) =>
      `| ${t} | ${code(settings.modes[t])} | ${settings.humanReview.includes(t) ? "yes" : "no"} |`,
  ).join("\n");
  const statuses = GATE_STATUSES.map(code).join(", ");
  const backendNeeds = on(settings, "backend")
    ? `\n\n**Backend**: derive what the UI needs, never visual details: fields and their types; lists (page size, sorting, filtering, pagination); actions and the contract each one calls; validation rules and their messages; error states and the errors behind them; controls that depend on permissions; empty results; async work and its progress. Figma decides what users see and can do; engineering decides how (cursor or offset paging, storage, protocols), so those are not design questions.`
    : "";
  const designLed = on(settings, "design-led");
  const minimum = designLed
    ? "a frame, section or node; a page only for the design-led inventory (F1), whose frames the user then confirms. A whole-file link is refused: ask for the page, section or frames."
    : "a frame, section or node. A whole-file link is refused: ask for the section or frames.";
  const planningInput = designLed
    ? "\n- **Design-led planning input**: FigJam boards and spec documents are read as facts (`facts.source` is the node URL); their screens become elements."
    : "";
  const f1When = designLed
    ? "planning step 2 for design-led work; for the rest, the first of planning or brief that can get the designs"
    : "the first of planning or brief that can get the designs";
  const f1Pass = designLed
    ? "every ticket in a gated track has its designs or a recorded waiver; for design-led work the user confirmed the frame list"
    : "every ticket in a gated track has its designs or a recorded waiver";
  const confirmScope = designLed
    ? "\n4. For design-led work, show the frame list and ask the user to confirm the scope."
    : "";
  const screens = screenTracks(settings);
  const checks = [
    screens.length > 0
      ? `- **${screens.join(" and ")}**: the designer gets the ticket's elements (node IDs), its requirements and the changed files (from \`git diff --stat\`). It reads those files and \`get_screenshot\` and \`get_design_context\` of the nodes, and compares structure, components, states, copy (exactly), tokens, interactions and navigation, validation, permission-dependent controls and the designed breakpoints.`
      : "",
    on(settings, "backend")
      ? `- **backend**: ${agent(REVIEWER)} (\`${phase("review")}\`) gets the diff range and the ticket's UI-need elements from the store, and compares fields, types and nullability, pagination, sorting and filtering, validation rules and their errors, permission rules, empty results and async behavior. It calls no Figma tool: the stored elements are the snapshot.`
      : "",
    "- Code with no requirement behind it is an `extra` gap.",
  ]
    .filter(Boolean)
    .join("\n");
  return `---
name: ${FIGMA_SKILL}
description: Use in this project's /planning, /brief and /continue runs, and before any product decision or code for work that has a Figma design. Figma is the source of truth here; this skill finds and asks for the designs, runs the design questions, traces every requirement to a Figma node or marks it "not in Figma", checks that nothing is missing, keeps designs fresh and compares the result against Figma. Figma is only read, never changed.
---

# Figma source of truth

Figma holds this project's product decisions: flows, screens, states, edge cases and copy. Read it before you decide or build, and trace every requirement to the node it comes from. Never invent a design decision Figma does not contain: ask. Never change Figma.

## Modes

| Track | Mode | Human design review (F6) |
| --- | --- | --- |
${modeRows}

- **required**: every gate blocks until it passes, or until the user waives it with a reason (recorded \`waived\`, decided by the user).
- **suggested**: ask once. When no design is given or Figma cannot be read, record \`skipped\` or \`degraded\` with the reason and go on; trace and check whatever designs were given.
- **off**: no gates for that track; record its track and go on.

A run's argument may tighten a mode (\`figma=required\`); loosening one takes the user's waiver.

## Tracks

Every ticket has a track; the plan's track is its tickets' default.

- **design-led**: the work starts in Figma; planning reads the designs first.
- **frontend**: screens, components or flows a user sees.
- **backend**: the data, contracts and rules those screens use.
- **other**: no screen is involved (infra, refactors, jobs, hotfixes that change no UI).

Record each in \`figma_tracks\` with its reason. Putting work in \`other\` while any track is \`required\` needs the user's confirmation (decided by the user); otherwise record your reason (decided by recommendation). A ticket's mode is its track's mode.

## Figma references

- **URLs**: \`figma.com/design/<fileKey>/<name>?node-id=<a>-<b>\` is node \`<a>:<b>\` of file \`<fileKey>\`; a \`/branch/<branchKey>/\` URL uses the branch key; \`/board/\` is a FigJam board, \`/spec/\` a Figma spec document.
- **Minimum**: ${minimum}${planningInput}
- A design-system or library file is a source of tokens and components, not of requirements.
- Two versions of one screen (\`v2\`, \`final\`): ask which is current and mark the other \`superseded\`.
- Mobile and desktop frames of one screen are one screen with breakpoint variants.

## Reading Figma

- **Who reads**: ${agent(DESIGNER)} reads Figma (${agent(DESIGNER_FAST)} for one value or token, ${agent(DESIGNER_DEEP)} when balanced missed values); ${agent(UX)} analyzes flows across screens. Each handoff starts with \`${phase(DESIGN_PHASE)}\` and names the file key and node IDs. Raw Figma output stays in the agent; it replies with element rows. When those agents are not installed, read Figma yourself under the same rules.
- **Read only**: never call a Figma tool that changes a file (${FIGMA_WRITE_TOOLS.map(code).join(", ")}), and never ask an agent to change a design. What Figma should fix goes to the report's **Design follow-ups**.
- **Cost**: \`get_metadata\` for structure, only on the referenced nodes and never on a whole page or file; \`get_design_context\` only on the nodes of the ticket being built; \`get_screenshot\` only for the design check and the human review; \`get_variable_defs\` for tokens. Elements are cached in the store, so later steps read the store instead of Figma.
- **Availability**: before the first gate, have the designer read one referenced node. When Figma cannot be read in a required track, stop before any product decision, say what is missing (the Figma MCP server installed and authorized for this agent) and offer the waiver. In a suggested track, record \`degraded\`, put the warning on the brief's \`${FIGMA_GATE_LINE}\` line and mark design checks \`unverifiable\`. Never guess a design from a URL or a frame name.

## Gates

| Gate | When | Passes when | Blocks when |
| --- | --- | --- | --- |
| F1 ${FIGMA_GATES.F1} | ${f1When} | ${f1Pass} | a required-track ticket without designs, a whole-file link, Figma unreadable |
| F2 ${FIGMA_GATES.F2} | planning step 3, or brief step 1 when planning had no designs | every question is answered and every in-scope screen has its four states | a question open, a state undecided |
| F3 ${FIGMA_GATES.F3} | planning step 6, and the brief before it writes | ${code(COVERAGE_QUERY)} returns no row | any row |
| F4 ${FIGMA_GATES.F4} | the brief, each ticket before Explore, the epic close | the re-read elements equal the stored ones | a pinned node changed or is gone |
| F5 ${FIGMA_GATES.F5} | each ticket after Review, and the whole epic at its close | no open gap whose action is fix or ask | an open ask gap |
| F6 ${FIGMA_GATES.F6} | the epic close, for the tracks marked yes above | the user approves | feedback still open |

Record every outcome in \`figma_gates\`: the gate, its scope (\`plan\`, an epic ID or a ticket ID), its status (${statuses}), the reason and who decided. A \`waived\` gate is always decided by the user.

### F1 ${FIGMA_GATES.F1}

1. Collect the references from the request, the epic, its tickets and the store. For each ticket in a gated track without one, ask for its Figma frame or node URLs, several tickets per question.
2. Have the designer list the structure of each reference: frames, text, components and prototype links. Store each reference in \`figma_designs\` (D1, D2, …) and each element in \`figma_elements\` (E1, E2, …), with copy word for word in \`value\`.
3. **Neighbors**: have the designer list sibling frames of each referenced frame that look related (the same name stem, state names) and the frames a prototype link leads to. Store them as \`candidate\` designs and ask the user which are in scope.${confirmScope}

### F2 ${FIGMA_GATES.F2}

For every in-scope screen and flow, go through the flows and how the user moves between screens, the states (empty, loading, error, success), edge cases, validation, permissions, copy, and the data each screen needs. Read what the design already answers; ask only where it is silent, ambiguous or contradicts itself. Each question names its node, shows what Figma has and carries a recommended answer. Record the answers in \`decisions\`, and each screen state in \`figma_states\` as a \`node\`, a \`decision\` or \`not_applicable\`. A state Figma lacks is never invented: it is a question.${backendNeeds}

### F3 ${FIGMA_GATES.F3}: nothing missing

Every "done when" criterion of a ticket in a gated track is one row in \`figma_requirements\` (R1, R2, …), traced in \`figma_trace\` to the elements it implements, or \`origin = 'not_in_figma'\` with who decided it. Every in-scope element is traced, or set \`out_of_scope\` or \`deferred\` (to a ticket) with a reason. \`${COVERAGE_VIEW}\` lists what is still missing, one row per problem: unconfirmed neighbors, stale designs, untraced elements, untraced requirements and missing screen states. It passes with no row. In a suggested track each row becomes an open item in the brief's \`## Gaps\` instead of blocking.

### F4 ${FIGMA_GATES.F4}

The stored element rows are the pin; \`figma_designs.version\` holds the file version when the tools return one. To check, the designer re-reads the pinned nodes and replies with the elements added, removed or changed. On any change, mark the design \`stale\`, list the affected R# and tickets, record a \`change\` gap, and stop the ticket until the user chooses: adopt the change (update the elements and the trace, reopen the affected tickets) or keep the pin (record it). Never adopt a change in the middle of a ticket on your own.

### F5 ${FIGMA_GATES.F5}

After the ticket's Review, compare the result against Figma, not only against the brief:

${checks}

Write each gap to \`figma_gaps\` and report:

\`\`\`
${GAP_REPORT}
\`\`\`

Kinds: ${GAP_KINDS.map(code).join(", ")}. Actions: **fix** goes to the Fix phase like a review finding, then back to Review; **ask** is a design-versus-code decision for the user, which stops a required-track ticket and is reported for a suggested one; **defer** becomes a gap ticket. The ticket's Final check needs no open fix or ask gap.

### F6 ${FIGMA_GATES.F6}

At the epic close, after the closing review passes and before the epic PR or Done, show the user each screen side by side (the Figma screenshot, and the built screen when the app can run) with the epic's gap report, and ask them to approve or give feedback. Feedback becomes gap tickets that name their node, or an accepted deviation recorded in \`decisions\`. Until the user approves, the epic's status is \`${AWAITING_DESIGN_REVIEW}\`.

## Conflicts and incomplete designs

Figma wins by default. When the design and the code (or a constraint) disagree, or the design is incomplete, record a \`conflict\` gap, ask the user and record the answer. A deviation the user approves is marked in the brief "deviates from Figma: <reason>, approved by the user" and listed under **Design follow-ups**.

## Plan store tables

Create them in the plan store before its first Figma write. Every statement is safe to repeat, and no existing table changes. Start every write with \`${STORE_WRITE_PREFIX}\`.

\`\`\`sql
${FIGMA_SCHEMA}
\`\`\`

A Kaneo epic without a plan store keeps its references and its trace in the brief's \`${BRIEF_DESIGN_HEADING}\` section, and each of its tickets in a gated track gets a \`Figma: <node URLs>\` line.

## The brief's Design section

\`\`\`markdown
${BRIEF_DESIGN_TEMPLATE}
\`\`\`
`;
}

/** The first lines of every section: where the rules are and which modes apply. */
function sectionIntro(settings: FigmaSettings, when: string): string {
  return `${FIGMA_SECTION_HEADING}

Load the \`${FIGMA_SKILL}\` skill ${when}: it holds the gates (F1 to F6), the store tables and the rules. ${modeSummary(settings)} Tracks whose mode is \`off\` skip every gate.`;
}

const READ_ONLY_LINE =
  "- **Read only**: Figma is never changed; every agent only reads it, and what it should fix goes to the design follow-ups.";

/** The Figma lines /planning renders when the item is installed at its scope. */
export function figmaPlanningSection(settings: FigmaSettings): string {
  const designLed = on(settings, "design-led");
  const asked = (["frontend", "backend"] as const).filter((t) => on(settings, t));
  const firstNow = designLed
    ? "For design-led work, and for any design the request already names, run"
    : "For any design the request already names, run";
  const askLater =
    asked.length > 0
      ? `ask for the Figma mockup URLs of every ${asked.join(" and ")} story that has none yet (F1); new designs go through F2 and back to step 3. When the user has none yet, record F1 as \`blocked\` (required) or \`skipped\` (suggested), and /brief asks again. `
      : "";
  const passBefore = designLed
    ? "For design-led work, F1 to F3 must pass before step 7; elsewhere F3 must pass for the designs known"
    : "F3 must pass for the designs known before step 7";
  return `${sectionIntro(settings, "before step 2")}

- **Step 2**: after creating the store, create the skill's tables. Beside the kind, classify the plan's track (design-led, frontend, backend, other) and record it in \`figma_tracks\`. ${firstNow} F1 ${FIGMA_GATES.F1} now.
- **Step 3**: the design tree gets a **Figma** branch: F2 ${FIGMA_GATES.F2} over every in-scope screen and flow. A design decision Figma does not contain is a question, never an assumption.
- **Step 4**: one reviewer also takes the **figma** lens: the \`unconfirmed_design\`, \`stale_design\` and \`missing_state\` rows of ${code(COVERAGE_QUERY)} and the design questions still open; each one is a gap. Untraced elements and requirements wait for step 6: requirements are written in step 5.
- **Step 5**: every draft handoff adds the line \`Figma: record each story's track in figma_tracks (INSERT OR REPLACE, so a redraft can rewrite it); for each story with known designs, write one figma_requirements row per "done when" criterion, traced in figma_trace to its figma_elements, or origin 'not_in_figma' with decided_by.\`
- **Step 6**: ${askLater}${passBefore}, and a suggested track's rows are shown as open findings.
- **Step 8**: the report adds each track's Figma gates and the design follow-ups.
${READ_ONLY_LINE}`;
}

/** The Figma lines /brief renders when the item is installed at its scope. */
export function figmaBriefSection(settings: FigmaSettings): string {
  return `${sectionIntro(settings, "before step 1")}

- **Step 1**: after the diagnosis, read the epic's Figma state from the store (\`figma_tracks\`, \`figma_designs\`, \`figma_gates\`), creating the skill's tables when they are missing. For every ticket in a gated track without designs, ask for its Figma mockup URLs and run F1 ${FIGMA_GATES.F1} and F2 ${FIGMA_GATES.F2} for them; new decisions can add tickets to step 2's missing-tickets question. Then write the missing requirements and their trace, run F4 ${FIGMA_GATES.F4} on every pinned design, and F3 ${FIGMA_GATES.F3}: confirm nothing from Figma is missing.
- **Step 2**: in a required track, do not write the brief while F1, F2, F3 or F4 is blocked: ask the open questions, or ask the user for a waiver.
- **Step 3**: the brief gets a \`${BRIEF_DESIGN_HEADING}\` section after \`## Gaps\`, from the skill's template, and its \`## Loop per ticket\` adds:
  - before **Explore**: F4 ${FIGMA_GATES.F4} on the ticket's designs;
  - **Explore** and **Plan** read the ticket's requirements and elements from the store, and each task names the requirements it covers;
  - after **Review**: **${FIGMA_GATES.F5}** (F5), from the skill${checkers(settings) ? `, with ${checkers(settings)}` : ""}; its fix gaps go to **Fix** like review findings, and the Final check needs no open fix or ask gap;
  - at the epic close: F5 over the whole epic, F4 again, then F6 ${FIGMA_GATES.F6} for ${reviewedTracks(settings)} before the epic PR or Done.${routingRows(settings)}
${READ_ONLY_LINE}`;
}

/** The Figma lines /continue renders when the item is installed at its scope. */
export function figmaContinueSection(settings: FigmaSettings): string {
  return `${sectionIntro(settings, "before working a ticket")}

A brief's \`${BRIEF_DESIGN_HEADING}\` section and its loop steps apply as written. Without a brief, the same gates run on every ticket from its track (\`figma_tracks\` in the store, otherwise classify it by the skill's rules):

- **Before Explore**: a ticket in a required track with no designs and no waiver stops here: ask for its Figma frame or node URLs (F1), or for the user's waiver. Then F4 ${FIGMA_GATES.F4} on its designs.
- **Explore and Plan**: read its requirements and elements from the store (or its \`Figma:\` line); each task names the requirements it covers.
- **After Review**: **${FIGMA_GATES.F5}** (F5) from the skill. Fix gaps go to Fix like review findings; ask gaps go to the user and block a required-track ticket. The Final check needs no open fix or ask gap.
- **Parallel workers**: every worker's task carries these steps, the ticket's track and the store path.
- **Epic close**: F5 over the whole epic, F4 again, then F6 ${FIGMA_GATES.F6} for ${reviewedTracks(settings)} before the epic PR or Done.
${READ_ONLY_LINE}`;
}
