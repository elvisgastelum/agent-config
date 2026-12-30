<!-- Generated from testdata/differences/kaneo.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: kaneo.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- Go's kaneo-scribe agent may also call list_task_activity (the /sprint action reads status_changed events, ACG-8) and its body has the activity request rule; TypeScript KANEO_TOOLS lacks it. Every other line equals the golden. (decision: ACG-8: kaneo-scribe gains list_task_activity)
  - `kaneo-*-claude/0[12]-*/**/kaneo-scribe.md`
  - `kaneo-*-codex/0[12]-*/**/kaneo-scribe.toml`
  - `kaneo-*-opencode/0[12]-*/**/kaneo-scribe.md`
  - `kaneo-*-pi/0[12]-*/**/kaneo-scribe.md`
  - `seeded-jsonc-opencode/0[23]-*/**/kaneo-scribe.md`
  - `content-installed/02-install-kaneo/HOME/.claude/agents/kaneo-scribe.md`
  - `handoff-project-full/0[89]-*/**/kaneo-scribe.*`
  - `handoff-user-full/1[12]-*/**/kaneo-scribe.*`
  - `combo-shared-files-project/0[1-7]-*/**/kaneo-scribe.*`
  - `combo-shared-files-user/0[2-6]-*/**/kaneo-scribe.*`
  - `combo-t3-composed-user-claude/0[4-689]-*/**/kaneo-scribe.md`
  - `combo-t3-composed-user-claude/1[0-2]-*/**/kaneo-scribe.md`
  - `combo-t3-first-project-codex/0[5-7]-*/**/kaneo-scribe.toml`
- The sha of the kaneo-scribe agent file in the manifest is the Go file's: it may also call list_task_activity (the /sprint action reads status_changed events, ACG-8) and its body has the activity request rule; TypeScript KANEO_TOOLS lacks it. The records name the item track, whose mode the kaneo item became (IPT-74). Every other line equals the golden. (decision: ACG-8: kaneo-scribe gains list_task_activity)
  - `kaneo-*-claude/0[12]-*/**/manifest.json`
  - `kaneo-*-codex/0[12]-*/**/manifest.json`
  - `kaneo-*-opencode/0[12]-*/**/manifest.json`
  - `kaneo-*-pi/0[12]-*/**/manifest.json`
  - `seeded-jsonc-opencode/0[23]-*/**/manifest.json`
- The sha of the kaneo-scribe agent file in status --json is the Go file's: it may also call list_task_activity (the /sprint action reads status_changed events, ACG-8) and its body has the activity request rule; TypeScript KANEO_TOOLS lacks it. The records name the item track, whose mode the kaneo item became (IPT-74). Every other line equals the golden. (decision: ACG-8: kaneo-scribe gains list_task_activity)
  - `kaneo-*-claude/04-status-json/stdout`
  - `kaneo-*-codex/04-status-json/stdout`
  - `kaneo-*-opencode/04-status-json/stdout`
  - `kaneo-*-pi/04-status-json/stdout`
- The sha of the kaneo-scribe agent file in the manifest is the Go file's: it may also call list_task_activity (the /sprint action reads status_changed events, ACG-8) and its body has the activity request rule; TypeScript KANEO_TOOLS lacks it. The planning skill and planner agents have new shas too: they use agi run plan new and agi run query instead of sqlite3. The records name the item track, whose mode the kaneo item became (IPT-74). Every other line equals the golden. (decision: ACG-8: kaneo-scribe gains list_task_activity; RIG-154 (epic RIG-149): planning content uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `combo-t3-first-project-codex/0[5-7]-*/**/manifest.json`
- The sha of the kaneo-scribe agent file in status --json is the Go file's: it may also call list_task_activity (the /sprint action reads status_changed events, ACG-8) and its body has the activity request rule; TypeScript KANEO_TOOLS lacks it. The planning skill and planner agents have new shas too: they use agi run plan new and agi run query instead of sqlite3. The records name the item track, whose mode the kaneo item became (IPT-74). Every other line equals the golden. (decision: ACG-8: kaneo-scribe gains list_task_activity; RIG-154 (epic RIG-149): planning content uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `combo-t3-first-project-codex/08-status-json/stdout`
