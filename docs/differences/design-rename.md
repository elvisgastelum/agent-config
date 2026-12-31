<!-- Generated from testdata/differences/design-rename.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: design-rename.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the golden skill folder figma-source-of-truth and its files are missing, Go writes design-source-of-truth. (decision: Go-only: design-source-of-truth rename (ACG-27))
  - `figma-source-of-truth-*/*/**/skills/figma-source-of-truth/**`
  - `handoff-*-full/*/**/skills/figma-source-of-truth/**`
  - `combo-figma-on-off/*/**/skills/figma-source-of-truth/**`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the skill folder design-source-of-truth and its files are extra, the golden has figma-source-of-truth. Since ACG-29 its SKILL.md text is tool-agnostic, with Figma and FigCraft adapters and the design root in the FigCraft adapter. Since ACG-76 its labels are tool-neutral (`Design gate:`, the ticket line `Design:`, `design=required`, origin `not_in_design`), the Figma names still accepted as aliases. Its SKILL.md reads and writes the design_* tables only through agi run query --project <main checkout root> --plan <plan id> (agi run query --plan <plan id> during /planning, the form the planning guard allows), where TypeScript's figma skill runs sqlite3 with a PRAGMA prefix: agi creates the tables, and inserts leave the id out and end with RETURNING id, and the (D1, D2, ...), (E1, E2, ...) and (R1, R2, ...) id labels and the R# of the freshness check are gone. (decision: Go-only: design-source-of-truth rename (ACG-27); RIG-156 (epic RIG-149): the skill uses agi run query; RIG-177 (epic RIG-149): its planning-time store command matches the planning guard; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `figma-source-of-truth-*/*/**/skills/design-source-of-truth/**`
  - `handoff-*-full/*/**/skills/design-source-of-truth/**`
  - `combo-figma-on-off/*/**/skills/design-source-of-truth/**`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id in the catalog entry of config.json. (decision: Go-only: design-source-of-truth rename (ACG-27))
  - `figma-source-of-truth-*/*/config.json`
  - `figma-source-of-truth-*/*/HOME/.config/agent-config/config.json`
  - `handoff-*-full/*/config.json`
  - `handoff-*-full/*/HOME/.config/agent-config/config.json`
  - `combo-figma-on-off/*/config.json`
  - `combo-figma-on-off/*/HOME/.config/agent-config/config.json`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id, label and skill paths in manifest.json. The recorded sha256 of the skill is the new text's, which uses agi run query instead of sqlite3. (decision: Go-only: design-source-of-truth rename (ACG-27); RIG-156 (epic RIG-149): the skill uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `figma-source-of-truth-*/*/manifest.json`
  - `figma-source-of-truth-*/*/HOME/.local/state/agent-config/manifest.json`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id, label and skill path in the plan, status and uninstall lines. The recorded sha256 of the skill is the new text's, which uses agi run query instead of sqlite3. (decision: Go-only: design-source-of-truth rename (ACG-27); RIG-156 (epic RIG-149): the skill uses agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `figma-source-of-truth-*/0[12348]-*/stdout`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id and the --figma-* flags the composed text mentions are now design-source-of-truth and --design-*. The text also reads and writes the plan only through agi run query --project <main checkout root> --plan <plan id>: no sqlite3, no PRAGMA prefix, no python3 fallback and no migration paragraph; agi names the plans and a wave query lists the tickets of the current repository, and the store PR line names the plan folder instead of plan.sqlite. Its design section reads and writes the design_* rows only through the same call, where TypeScript's uses sqlite3 and has the agent create figma_* tables; inserts leave the id out and end with RETURNING id. Workers reach the ladder agents through agi run delegate instead of agent-config delegate. (decision: Go-only: design-source-of-truth rename (ACG-27); RIG-155 (epic RIG-149): continue, brief and loop content use agi run query; RIG-176 (epic RIG-149): the design planning, brief and continue blocks use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `handoff-*-full/*/**/skills/brief/SKILL.md`
  - `handoff-*-full/*/**/skills/continue/SKILL.md`
  - `handoff-*-full/*/**/commands/brief.md`
  - `handoff-*-full/*/**/prompts/brief.md`
  - `handoff-*-full/*/**/commands/continue.md`
  - `handoff-*-full/*/**/prompts/continue.md`
  - `combo-figma-on-off/*/**/skills/brief/SKILL.md`
  - `combo-figma-on-off/*/**/skills/continue/SKILL.md`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id and the --figma-* flags the composed text mentions are now design-source-of-truth and --design-*. The text also uses agi run plan new and agi run query instead of sqlite3 and the PRAGMA prefix, and step 1 runs agi catalog --json instead of agent-config catalog --json. Its design section reads and writes the design_* rows only through agi run query --plan <plan id>, where TypeScript's uses sqlite3 and has the agent create figma_* tables; inserts leave the id out and end with RETURNING id. (decision: Go-only: design-source-of-truth rename (ACG-27); RIG-154 (epic RIG-149): planning content uses agi run query; RIG-176 (epic RIG-149): the design planning, brief and continue blocks use agi run query; IPT-44: the texts name commands as agi, under agi run where they moved)
  - `handoff-*-full/*/**/skills/planning/SKILL.md`
  - `handoff-*-full/*/**/commands/planning.md`
  - `handoff-*-full/*/**/prompts/planning.md`
  - `combo-figma-on-off/*/**/skills/planning/SKILL.md`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id, label and skill path in the uninstall line. (decision: Go-only: design-source-of-truth rename (ACG-27))
  - `combo-figma-on-off/08-uninstall-figma-source-of-truth/stdout`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the available-items list names design-source-of-truth. Go also lists the Go-only prd and sprint items (the /prd and /sprint actions, ACG-4 and ACG-8) after planning and the Go-only guide item (the skill agi) last, which TypeScript 0.26 never had. (decision: Go-only: design-source-of-truth rename (ACG-27))
  - `bad-flags/11-install-unknown-item/stderr`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the catalog block names design-source-of-truth with its install command and skill name. Go also lists the Go-only prd and sprint items (the /prd and /sprint actions, ACG-4 and ACG-8) after planning and the Go-only guide item (the skill agi) last, which TypeScript 0.26 never had. (decision: Go-only: design-source-of-truth rename (ACG-27))
  - `content-empty/01-catalog/stdout`
  - `content-installed/03-catalog/stdout`
