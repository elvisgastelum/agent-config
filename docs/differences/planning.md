<!-- Generated from testdata/differences/planning.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: planning.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- No "planning-guard hook script" line, op or record for planning-guard.mjs in apply, reapply, status and status --json (Go writes no hook script), so project-scope apply prints "Applied 6 change(s)" instead of 7; at user scope the fixed hook shim's line or record appears instead. In status --json the hook record runs agi (project scope) or the shim (user scope) with args ["run", "hook", "planning-guard"] instead of node on planning-guard.mjs. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `planning-*-claude/0[1-4]-*/stdout`
- No "removed planning-guard hook script" line for planning-guard.mjs (Go writes no hook script); at user scope the removed hook shim is reported instead. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `planning-*-claude/08-uninstall/stdout`
- PLAN_SCHEMA no longer starts with the `PRAGMA busy_timeout = 5000; PRAGMA foreign_keys = ON;` line: agi run plan new and agi run query open the store with those settings. (decision: RIG-154 (epic RIG-149): planning content uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/planning/constants/PLAN_SCHEMA`
- The store path rule tells agents to use agi run plan new and agi run query --plan <plan id> instead of sqlite3. (decision: RIG-154 (epic RIG-149): planning content uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/planning/constants/STORE_PATH_RULE`
- The planning skill, command and prompt (planningMarkdown) and the planner agents (plannerBody) use agi run plan new and agi run query instead of sqlite3 and the PRAGMA write prefix, and step 1 runs agi catalog --json instead of agent-config catalog --json. It finds Kaneo by its skill, since the kaneo item became a mode of the track item (IPT-74). (decision: RIG-154 (epic RIG-149): planning content uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/planning/texts/**`
- The planning skill, command and prompt now use agi run plan new and agi run query instead of sqlite3 and the PRAGMA write prefix, and step 1 runs agi catalog --json instead of agent-config catalog --json. It finds Kaneo by its skill, since the kaneo item became a mode of the track item (IPT-74). (decision: RIG-154 (epic RIG-149): planning content uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `planning-*-c*/*/**/skills/planning/SKILL.md`
  - `combo-t3-composed-user-claude/*/**/skills/planning/SKILL.md`
  - `combo-t3-first-project-codex/*/**/skills/planning/SKILL.md`
  - `combo-shared-files-*/*/**/skills/planning/SKILL.md`
  - `planning-*-opencode/*/**/commands/planning.md`
  - `combo-shared-files-project/*/**/commands/planning.md`
  - `planning-*-pi/*/**/prompts/planning.md`
  - `combo-shared-files-project/*/**/prompts/planning.md`
- The planner agents now use agi run plan new and agi run query instead of sqlite3 and the PRAGMA write prefix. (decision: RIG-154 (epic RIG-149): planning content uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `planning-*-[cop][lpi]*/*/**/planner-*.md`
  - `combo-figma-on-off/*/**/planner-*.md`
  - `combo-t3-composed-user-claude/*/**/planner-*.md`
  - `combo-shared-files-*/*/**/planner-*.md`
  - `handoff-*-full/*/**/planner-*.md`
  - `planning-*-codex/*/**/planner-*.toml`
  - `combo-t3-first-project-codex/*/**/planner-*.toml`
  - `combo-shared-files-*/*/**/planner-*.toml`
  - `handoff-*-full/*/**/planner-*.toml`
- The file record's sha is the new text's (the planning skill and planner agents use agi run plan new and agi run query instead of sqlite3). (decision: RIG-154 (epic RIG-149): planning content uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `planning-*-[cop][oip]*/*/manifest.json`
  - `combo-t3-first-project-codex/*/manifest.json`
  - `planning-*-[cop][oip]*/*/HOME/.local/state/agent-config/manifest.json`
  - `combo-t3-first-project-codex/*/HOME/.local/state/agent-config/manifest.json`
- In status --json the planning file records' sha is the new text's (the planning skill and planner agents use agi run plan new and agi run query instead of sqlite3). (decision: RIG-154 (epic RIG-149): planning content uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `planning-*-[cop][oip]*/04-status-json/stdout`
- The planning skill, command and prompt text use agi run plan new and agi run query instead of sqlite3 and the PRAGMA write prefix, and step 1 runs agi catalog --json instead of agent-config catalog --json. It finds Kaneo by its skill, since the kaneo item became a mode of the track item (IPT-74). (decision: RIG-154 (epic RIG-149): planning content uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/planning/ops/*/*/*/0/content`
- The matcher ends with mcp__agi__.*, every tool of agi's MCP server. (decision: IPT-72: a planning session writes nothing for the team through the MCP server)
  - `unit/planning/constants/PLANNING_GUARD_MATCHER`
  - `unit/planning/ops/claude/*/*/*/matcher`
- The label names the matcher, which ends with mcp__agi__.*. (decision: IPT-72: a planning session writes nothing for the team through the MCP server)
  - `unit/planning/ops/claude/*/*/*/label`
