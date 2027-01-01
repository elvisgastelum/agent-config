<!-- Generated from testdata/differences/doctor.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: doctor.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- Missing first line `ok node <NODE_VERSION>` (agi needs no Node runtime) and extra last line `warn project hooks <PROJECT>/.claude/settings.json runs agi hooks but agi is not on PATH, ...` (agi's project hooks check; the sandbox has no agi on PATH); the `gentle-ai` line is missing too (agi no longer checks for Gentle AI, remove-gentle-ai plan); every other line equals the golden apart from the neutral Pi text rule in docs/golden.md. (decision: parity: RIG-36 open point on the TS node line; user decision 2026-12-04 (RIG-37): exec-form hook entries, checked by agi doctor; user decision 2026-12 (remove-gentle-ai): no Gentle AI check)
  - `brief-project-claude/05-doctor/stdout`
  - `commit-project-claude/05-doctor/stdout`
  - `planning-project-claude/05-doctor/stdout`
- Missing first check {name: node} (agi needs no Node runtime) and extra last check {name: project hooks, ok: false} (agi's project hooks check; the sandbox has no agi on PATH); the {name: gentle-ai} check is missing too (agi no longer checks for Gentle AI, remove-gentle-ai plan); every other check equals the golden apart from the neutral Pi text rule in docs/golden.md. (decision: parity: RIG-36 open point on the TS node line; user decision 2026-12-04 (RIG-37): exec-form hook entries, checked by agi doctor; user decision 2026-12 (remove-gentle-ai): no Gentle AI check)
  - `brief-project-claude/06-doctor-json/stdout`
  - `commit-project-claude/06-doctor-json/stdout`
  - `planning-project-claude/06-doctor-json/stdout`
- Missing first line `ok node <NODE_VERSION>`: agi needs no Node runtime; the `gentle-ai` line is missing too (agi no longer checks for Gentle AI, remove-gentle-ai plan); every other line equals the golden apart from the neutral Pi text rule in docs/golden.md. (decision: parity: RIG-36 open point on the TS node line, Go prints nothing in its place; user decision 2026-12 (remove-gentle-ai): no Gentle AI check)
  - `content-[ei]*/*-doctor/stdout`
  - `brief-user-*/05-doctor/stdout`
  - `brief-project-[cop][oip]*/05-doctor/stdout`
  - `commit-user-*/05-doctor/stdout`
  - `commit-project-[cop][oip]*/05-doctor/stdout`
  - `continue-*/05-doctor/stdout`
  - `kaneo-*/05-doctor/stdout`
  - `model-ladder-*/05-doctor/stdout`
  - `planning-user-*/05-doctor/stdout`
  - `planning-project-[cop][oip]*/05-doctor/stdout`
  - `t3-code-integration-*/05-doctor/stdout`
  - `figma-source-of-truth-*/05-doctor/stdout`
  - `statusline-*/05-doctor/stdout`
  - `bypass-permissions-*/05-doctor/stdout`
  - `fix-claude-code-permissions-*/05-doctor/stdout`
- Missing first check {name: node}: agi needs no Node runtime; the {name: gentle-ai} check is missing too (agi no longer checks for Gentle AI, remove-gentle-ai plan); every other check equals the golden apart from the neutral Pi text rule in docs/golden.md. (decision: parity: RIG-36 open point on the TS node line, Go prints nothing in its place; user decision 2026-12 (remove-gentle-ai): no Gentle AI check)
  - `content-[ei]*/*-doctor-json/stdout`
  - `brief-user-*/06-doctor-json/stdout`
  - `brief-project-[cop][oip]*/06-doctor-json/stdout`
  - `commit-user-*/06-doctor-json/stdout`
  - `commit-project-[cop][oip]*/06-doctor-json/stdout`
  - `continue-*/06-doctor-json/stdout`
  - `kaneo-*/06-doctor-json/stdout`
  - `model-ladder-*/06-doctor-json/stdout`
  - `planning-user-*/06-doctor-json/stdout`
  - `planning-project-[cop][oip]*/06-doctor-json/stdout`
  - `t3-code-integration-*/06-doctor-json/stdout`
  - `figma-source-of-truth-*/06-doctor-json/stdout`
  - `statusline-*/06-doctor-json/stdout`
  - `bypass-permissions-*/06-doctor-json/stdout`
  - `fix-claude-code-permissions-*/06-doctor-json/stdout`
