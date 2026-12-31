<!-- Generated from testdata/differences/brief.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: brief.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- Go installs no guard script; the guard is the `agi run hook brief-guard` subcommand. (decision: docs/windows.md hook entry form (RIG-37): hook entries run agi in exec form)
  - `brief-*-claude/0[12]-*/*/.claude/hooks/agent-config/brief-guard.mjs`
  - `unit/brief/ops/*/claude/missing/**/brief-guard.mjs`
- The guard script's folder is not created because Go installs no guard script. (decision: docs/windows.md hook entry form (RIG-37): hook entries run agi in exec form)
  - `brief-*-claude/0[12]-*/*/.claude/hooks/agent-config`
  - `brief-*-claude/0[12]-*/*/.claude/hooks`
- The PreToolUse entry under the same matcher is exec form, {"type":"command","command":<shim path at user scope, agi at project scope>,"args":["run","hook","brief-guard"],"onFailure":"block"}, instead of `node ".../brief-guard.mjs"`. (decision: docs/windows.md hook entry form (RIG-37): hook entries run agi in exec form)
  - `brief-*-claude/0[12]-*/*/.claude/settings.json`
- The user-scope hook entry runs the fixed shim, which agi writes under the data dir. (decision: docs/windows.md hook entry form (RIG-37): fixed user-scope shim)
  - `brief-user-claude/0[12]-*/HOME/.local/share/**`
- The manifest records the exec-form hook entry and the shim instead of the guard script. (decision: docs/windows.md hook entry form (RIG-37): hook entries run agi in exec form)
  - `brief-*-claude/0[12]-*/manifest.json`
- At user scope apply, reapply, status, status --json and uninstall output list the hook shim's line or record in place of the brief-guard hook script. At project scope no shim line appears: the brief-guard hook script line or record is simply gone, and apply prints "Applied 2 change(s)" instead of 3. In status --json the hook record runs agi (project scope) or the shim (user scope) with args ["run", "hook", "brief-guard"] instead of node on brief-guard.mjs. (decision: docs/windows.md hook entry form (RIG-37): hook entries run agi in exec form)
  - `brief-*-claude/0[12348]-*/stdout`
- The brief skill, command and prompt (Markdown) read and write a plan through agi run query --project <main checkout root> --plan <plan id> instead of sqlite3, the PRAGMA write prefix, the python3 fallback sentence and the migration paragraph; agi names the plans and a wave query lists the tickets of the current repository and the PR line names the plan folder. Workers reach the ladder agents through agi run delegate instead of agent-config delegate. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/brief/texts/Markdown/**`
- The brief skill, command and prompt now read and write a plan only through agi run query --project <main checkout root> --plan <plan id>: no sqlite3, no PRAGMA write prefix, no python3 fallback sentence and no migration paragraph, agi names the plans and a wave query lists the tickets of the current repository, and the store PR line names the plan folder instead of plan.sqlite. Workers reach the ladder agents through agi run delegate instead of agent-config delegate. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `brief-*-c*/0[12]-*/*/**/skills/brief/SKILL.md`
  - `brief-*-opencode/0[12]-*/*/**/commands/brief.md`
  - `brief-*-pi/0[12]-*/*/**/prompts/brief.md`
- The recorded sha256 of the brief skill, command or prompt follows its new text (agi run query instead of sqlite3). (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `brief-*-codex/0[12]-*/manifest.json`
  - `brief-*-codex/0[12]-*/HOME/.local/state/agent-config/manifest.json`
  - `brief-*-codex/04-status-json/stdout`
  - `brief-*-opencode/0[12]-*/manifest.json`
  - `brief-*-opencode/0[12]-*/HOME/.local/state/agent-config/manifest.json`
  - `brief-*-opencode/04-status-json/stdout`
  - `brief-*-pi/0[12]-*/manifest.json`
  - `brief-*-pi/0[12]-*/HOME/.local/state/agent-config/manifest.json`
  - `brief-*-pi/04-status-json/stdout`
- The brief skill, command and prompt op content reads and writes a plan through agi run query --project <main checkout root> --plan <plan id> instead of sqlite3, the PRAGMA write prefix, the python3 fallback sentence and the migration paragraph; agi names the plans and a wave query lists the tickets of the current repository and the PR line names the plan folder. Workers reach the ladder agents through agi run delegate instead of agent-config delegate. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `unit/brief/ops/*/*/0/content`
