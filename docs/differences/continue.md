<!-- Generated from testdata/differences/continue.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: continue.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- The continue skill, command and prompt (continueMarkdown) read and write a plan through agi run query --project <main checkout root> --plan <plan id> instead of sqlite3, the PRAGMA write prefix, the python3 fallback sentence and the migration paragraph; agi names the plans and a wave query lists the tickets of the current repository and the PR line names the plan folder. Workers reach the ladder agents through agi run delegate instead of agent-config delegate. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/continue/texts/continueMarkdown/**`
- The continue skill, command and prompt now read and write a plan only through agi run query --project <main checkout root> --plan <plan id>: no sqlite3, no PRAGMA write prefix, no python3 fallback sentence and no migration paragraph, agi names the plans and a wave query lists the tickets of the current repository, and the store PR line names the plan folder instead of plan.sqlite. Workers reach the ladder agents through agi run delegate instead of agent-config delegate. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `continue-*-c*/0[12]-*/*/**/skills/continue/SKILL.md`
  - `continue-*-opencode/0[12]-*/*/**/commands/continue.md`
  - `continue-*-pi/0[12]-*/*/**/prompts/continue.md`
- The recorded sha256 of the continue skill, command or prompt follows its new text (agi run query instead of sqlite3). (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `continue-*/0[12]-*/manifest.json`
  - `continue-*/0[12]-*/HOME/.local/state/agent-config/manifest.json`
  - `continue-*/04-status-json/stdout`
