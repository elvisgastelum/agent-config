import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { DatabaseSync } from "node:sqlite";
import { afterEach, beforeEach, expect, test } from "vite-plus/test";
import { COVERAGE_QUERY, FIGMA_SCHEMA } from "../src/figma.ts";
import { PLAN_SCHEMA } from "../src/planning.ts";
import { read } from "./helpers.ts";

const cli = join(import.meta.dirname, "..", "src", "cli.ts");
const ITEM = "figma-source-of-truth";
const SECTION = "## Figma source of truth";
const T3_SECTION = "## In T3 Code";
const ACTIONS = ["continue", "brief", "planning"];

let home: string;
beforeEach(() => {
  home = mkdtempSync(join(tmpdir(), "agent-config-figma-"));
});
afterEach(() => rmSync(home, { recursive: true, force: true }));

function run(...args: string[]) {
  const res = spawnSync("node", [cli, ...args], {
    env: { PATH: process.env.PATH, HOME: home, NO_COLOR: "1" },
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
  });
  return { code: res.status, stdout: res.stdout, stderr: res.stderr };
}

const skill = () => join(home, ".claude/skills", ITEM, "SKILL.md");
const action = (name: string) => join(home, ".claude/skills", name, "SKILL.md");

function installActions(...extra: string[]) {
  for (const item of ACTIONS)
    expect(run("install", item, "--runtime", "claude", ...extra, "--yes").code).toBe(0);
}

test("install with no flags takes the default modes without asking", () => {
  const installed = run("install", ITEM, "--runtime", "claude", "--yes", "--json");
  expect(installed.code).toBe(0);
  const text = read(skill());
  expect(text).toContain(`name: ${ITEM}`);
  expect(text).toContain("| design-led | `required` | yes |");
  expect(text).toContain("| frontend | `suggested` | no |");
  expect(text).toContain("| backend | `suggested` | no |");
  expect(text).toContain("| other | `off` | no |");
  expect(text).toContain("Design-led planning input");
  expect(text).toContain("4. For design-led work, show the frame list");
  expect(text).toContain("CREATE TABLE IF NOT EXISTS figma_requirements");
  expect(text).toContain("Design gap report:");
});

test("flags set each track's mode and the human design review", () => {
  const installed = run(
    "install",
    ITEM,
    "--runtime",
    "claude",
    "--figma-frontend",
    "Required",
    "--figma-backend",
    "off",
    "--figma-human-review",
    "design-led,frontend",
    "--yes",
  );
  expect(installed.code).toBe(0);
  const text = read(skill());
  expect(text).toContain("| frontend | `required` | yes |");
  expect(text).toContain("| backend | `off` | no |");
  // A re-install without flags keeps the saved values.
  expect(run("install", ITEM, "--runtime", "claude", "--yes").code).toBe(0);
  expect(read(skill())).toContain("| frontend | `required` | yes |");
});

test("a value outside a setting's choices is refused with the choices", () => {
  const bad = run("install", ITEM, "--runtime", "claude", "--figma-frontend", "always", "--yes");
  expect(bad.code).not.toBe(0);
  expect(bad.stderr).toContain("--figma-frontend expects one of required, suggested, off");
  expect(existsSync(skill())).toBe(false);
});

test("figma flags apply only to installing the figma item", () => {
  const other = run(
    "install",
    "continue",
    "--runtime",
    "claude",
    "--figma-frontend",
    "required",
    "--yes",
  );
  expect(other.code).not.toBe(0);
  expect(other.stderr).toContain("--figma-frontend does not apply to continue");
  const removing = run("uninstall", ITEM, "--figma-frontend", "required", "--yes");
  expect(removing.code).not.toBe(0);
  expect(removing.stderr).toContain("--figma-frontend only applies to install (or apply) <item>");
});

test("kaneo still needs its URL outside a terminal", () => {
  const missing = run("install", "kaneo", "--runtime", "claude", "--yes");
  expect(missing.code).not.toBe(0);
  expect(missing.stderr).toContain("kaneo needs --url <https://kaneo.example.com>");
  const bad = run("install", "kaneo", "--runtime", "claude", "--url", "not a url", "--yes");
  expect(bad.stderr).toContain("--url expects a value like https://kaneo.example.com");
});

test("installing the item re-renders the actions at its scope, and uninstalling restores them", () => {
  installActions();
  const plain = Object.fromEntries(ACTIONS.map((a) => [a, read(action(a))]));
  for (const text of Object.values(plain)) expect(text).not.toContain(SECTION);

  const installed = run("install", ITEM, "--runtime", "claude", "--yes", "--json");
  expect(installed.code).toBe(0);
  const items = new Set(
    (JSON.parse(installed.stdout).plan as { item: string }[]).map((x) => x.item),
  );
  expect([...items].sort()).toEqual([
    "brief@user",
    "continue@user",
    `${ITEM}@user`,
    "planning@user",
  ]);

  for (const a of ACTIONS) {
    const text = read(action(a));
    expect(text.startsWith(plain[a]!.trimEnd())).toBe(true);
    expect(text).toContain(SECTION);
    expect(text).toContain(`Load the \`${ITEM}\` skill`);
    expect(text).toContain("Modes here: design-led `required`, frontend `suggested`");
    expect(text).toContain("Figma is never changed");
  }
  expect(read(action("planning"))).toContain("the design tree gets a **Figma** branch");
  expect(read(action("brief"))).toContain("confirm nothing from Figma is missing");
  expect(read(action("brief"))).toContain("the brief gets a `## Design` section after `## Gaps`");
  expect(read(action("continue"))).toContain("**After Review**: **Design check** (F5)");

  expect(run("uninstall", ITEM, "--yes").code).toBe(0);
  expect(existsSync(skill())).toBe(false);
  for (const a of ACTIONS) expect(read(action(a))).toBe(plain[a]);
});

test("with every track off the actions render nothing", () => {
  installActions();
  const plain = Object.fromEntries(ACTIONS.map((a) => [a, read(action(a))]));
  const off = ["design-led", "frontend", "backend", "other"].flatMap((t) => [
    `--figma-${t}`,
    "off",
  ]);
  expect(run("install", ITEM, "--runtime", "claude", ...off, "--yes").code).toBe(0);
  for (const a of ACTIONS) expect(read(action(a))).toBe(plain[a]);
  expect(read(skill())).toContain("| design-led | `off` | no |");
});

test("a track that is off gets no lines of its own", () => {
  installActions();
  const backendOff = run("install", ITEM, "--runtime", "claude", "--figma-backend", "off", "--yes");
  expect(backendOff.code).toBe(0);
  let brief = read(action("brief"));
  expect(brief).toContain("`ladder-designer-balanced` for frontend and design-led tickets");
  expect(brief).toContain("`design check (frontend, design-led)` → `ladder-designer-balanced`");
  expect(brief).not.toContain("design check (backend)");
  expect(brief).not.toContain("for backend tickets");
  expect(read(action("planning"))).toContain("every frontend story that has none yet");
  expect(read(skill())).not.toContain("**Backend**: derive what the UI needs");
  expect(read(skill())).not.toContain("- **backend**: `ladder-reviewer-balanced`");

  const screensOff = run(
    "install",
    ITEM,
    "--runtime",
    "claude",
    "--figma-backend",
    "suggested",
    "--figma-frontend",
    "off",
    "--figma-design-led",
    "off",
    "--yes",
  );
  expect(screensOff.code).toBe(0);
  // The brief's own routing table names the designer too, so look at its Figma lines only.
  brief = read(action("brief")).slice(read(action("brief")).indexOf(SECTION));
  expect(brief).toContain("`design check (backend)` → `ladder-reviewer-balanced`");
  expect(brief).not.toContain("ladder-designer-balanced");
  const planning = read(action("planning"));
  expect(planning).toContain("every backend story that has none yet");
  expect(planning).not.toContain("For design-led work");
  const offSkill = read(skill());
  expect(offSkill).toContain("**Backend**: derive what the UI needs");
  expect(offSkill).toContain(
    "- **Minimum**: a frame, section or node. A whole-file link is refused",
  );
  expect(offSkill).not.toContain("Design-led planning input");
  expect(offSkill).not.toContain("design-led inventory");
  expect(offSkill).not.toContain("For design-led work");
  expect(offSkill).not.toContain("planning step 2 for design-led work");
});

test("an action installed after the item gets its Figma lines, before the T3 Code lines", () => {
  expect(run("install", ITEM, "--runtime", "claude", "--yes").code).toBe(0);
  expect(run("install", "t3-code-integration", "--runtime", "claude", "--yes").code).toBe(0);
  expect(run("install", "brief", "--runtime", "claude", "--yes").code).toBe(0);
  const text = read(action("brief"));
  expect(text.indexOf(SECTION)).toBeGreaterThan(0);
  expect(text.indexOf(T3_SECTION)).toBeGreaterThan(text.indexOf(SECTION));
});

test("a project-scope item leaves the user-scope actions alone", () => {
  const project = join(home, "repo");
  mkdirSync(join(project, ".git"), { recursive: true });
  installActions();
  installActions("--project", project);
  expect(run("install", ITEM, "--runtime", "claude", "--project", project, "--yes").code).toBe(0);
  expect(read(action("brief"))).not.toContain(SECTION);
  expect(read(join(project, ".claude/skills/brief/SKILL.md"))).toContain(SECTION);
  expect(read(join(project, ".claude/skills", ITEM, "SKILL.md"))).toContain(`name: ${ITEM}`);
});

test("a user-scope item leaves a project's committed actions alone", () => {
  const project = join(home, "repo");
  mkdirSync(join(project, ".git"), { recursive: true });
  installActions();
  installActions("--project", project);
  expect(run("install", ITEM, "--runtime", "claude", "--yes").code).toBe(0);
  expect(read(action("brief"))).toContain(SECTION);
  for (const a of ACTIONS)
    expect(read(join(project, ".claude/skills", a, "SKILL.md"))).not.toContain(SECTION);
});

/** A plan store with the Figma tables, as a run creates it. */
function store(): DatabaseSync {
  const db = new DatabaseSync(":memory:");
  db.exec(PLAN_SCHEMA);
  db.exec(FIGMA_SCHEMA);
  // Every statement is safe to repeat.
  db.exec(FIGMA_SCHEMA);
  db.exec(`INSERT INTO plan (title, kind, request) VALUES ('invoices', 'feat', 'invoice list');
INSERT INTO epics (id, title, goal, done_when, position) VALUES ('E-1', 'Invoices', 'list', 'listed', 1);
INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('T1', 'E-1', 'List', 'a list', 'shows invoices', 'P2', 'ui');
INSERT INTO figma_designs (id, url, file_key, node_id, scope_kind, name) VALUES ('D1', 'https://figma.com/design/k/x?node-id=1-2', 'k', '1:2', 'frame', 'Invoice list');
INSERT INTO figma_designs (id, url, file_key, node_id, scope_kind, name, status) VALUES ('D2', 'https://figma.com/design/k/x?node-id=1-3', 'k', '1:3', 'frame', 'Invoice list / empty', 'candidate');
INSERT INTO figma_elements (id, design_id, node_id, kind, label) VALUES ('E1', 'D1', '1:2', 'screen', 'Invoice list');
INSERT INTO figma_elements (id, design_id, node_id, kind, label, value) VALUES ('E2', 'D1', '1:9', 'copy', 'title', 'Invoices');
INSERT INTO figma_requirements (id, ticket_id, statement, origin) VALUES ('R1', 'T1', 'shows invoices', 'figma');`);
  return db;
}

const problems = (db: DatabaseSync) =>
  (db.prepare(COVERAGE_QUERY).all() as { problem: string; item: string }[]).map(
    (r) => `${r.problem} ${r.item}`,
  );

test("the coverage view lists everything still missing", () => {
  const db = store();
  expect(problems(db).sort()).toEqual([
    "missing_state E1:empty",
    "missing_state E1:error",
    "missing_state E1:loading",
    "missing_state E1:success",
    "unconfirmed_design D2",
    "untraced_element E1",
    "untraced_element E2",
    "untraced_requirement R1",
  ]);
});

test("the coverage view is empty once every element, requirement and state is accounted for", () => {
  const db = store();
  db.exec(`UPDATE figma_designs SET status = 'out_of_scope', reason = 'next epic' WHERE id = 'D2';
INSERT INTO figma_trace VALUES ('R1', 'E1'), ('R1', 'E2');
INSERT INTO figma_states (screen_id, state, source) VALUES ('E1', 'empty', 'not_applicable'), ('E1', 'loading', 'decision'), ('E1', 'error', 'decision'), ('E1', 'success', 'node');`);
  expect(problems(db)).toEqual([]);
  db.exec("UPDATE figma_designs SET status = 'stale' WHERE id = 'D1';");
  expect(problems(db)).toEqual(["stale_design D1"]);
});

test("elements of a design no longer in scope are not counted", () => {
  const db = store();
  db.exec(`UPDATE figma_designs SET status = 'out_of_scope', reason = 'next epic' WHERE id = 'D2';
UPDATE figma_designs SET status = 'superseded', reason = 'v2 is current' WHERE id = 'D1';`);
  expect(problems(db)).toEqual(["untraced_requirement R1"]);
});

test("a planner redraft can delete its tickets and epics", () => {
  const db = store();
  db.exec(`INSERT INTO figma_trace VALUES ('R1', 'E1');
UPDATE figma_elements SET status = 'deferred', reason = 'later', deferred_to = 'T1' WHERE id = 'E2';
INSERT INTO figma_gaps (ticket_id, epic_id, element_id, kind, severity, action) VALUES ('T1', 'E-1', 'E1', 'missing', 'high', 'fix');`);
  // The draft rule deletes the earlier draft's tickets and epics, with foreign keys on.
  db.exec("PRAGMA foreign_keys = ON; DELETE FROM tickets; DELETE FROM epics;");
  const count = (table: string) =>
    (db.prepare(`SELECT count(*) AS n FROM ${table}`).get() as { n: number }).n;
  expect(count("figma_requirements")).toBe(0);
  expect(count("figma_trace")).toBe(0);
  expect(count("figma_gaps")).toBe(0);
  expect(count("figma_elements")).toBe(2);
  expect(db.prepare("SELECT deferred_to FROM figma_elements WHERE id = 'E2'").get()).toEqual({
    deferred_to: null,
  });
});

const CHECK_FAILED = /CHECK constraint failed/;

test("the store refuses records the rules forbid", () => {
  const db = store();
  // The allowed forms of the same records go in.
  db.exec(`INSERT INTO figma_gates (gate, scope, status, reason, decided_by) VALUES ('F1', 'plan', 'waived', 'no design yet', 'user');
INSERT INTO figma_requirements (id, statement, origin, decided_by) VALUES ('R3', 'audit log', 'not_in_figma', 'user');
INSERT INTO figma_elements (id, design_id, node_id, kind, label, status, reason) VALUES ('E4', 'D1', '1:5', 'copy', 'y', 'out_of_scope', 'next epic');`);
  // A waiver is always the user's.
  expect(() =>
    db.exec(
      "INSERT INTO figma_gates (gate, scope, status, decided_by) VALUES ('F1', 'plan', 'waived', 'recommendation');",
    ),
  ).toThrow(CHECK_FAILED);
  // A requirement not in Figma names who decided it.
  expect(() =>
    db.exec(
      "INSERT INTO figma_requirements (id, statement, origin) VALUES ('R2', 'audit log', 'not_in_figma');",
    ),
  ).toThrow(CHECK_FAILED);
  // An element left out of scope gives its reason.
  expect(() =>
    db.exec(
      "INSERT INTO figma_elements (id, design_id, node_id, kind, label, status) VALUES ('E3', 'D1', '1:4', 'copy', 'x', 'out_of_scope');",
    ),
  ).toThrow(CHECK_FAILED);
});

test("the README documents the item and its flags", () => {
  const readme = read(join(import.meta.dirname, "..", "README.md"));
  expect(readme).toContain(`### ${ITEM}`);
  for (const flag of ["design-led", "frontend", "backend", "other", "human-review"])
    expect(readme).toContain(`--figma-${flag}`);
});
