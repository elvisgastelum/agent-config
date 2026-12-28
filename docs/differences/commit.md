<!-- Generated from testdata/differences/commit.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: commit.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- Go writes no commit-guard.mjs, so the "commit-guard hook script" line, op or record is gone from apply, reapply, status, status --json and uninstall output, and project-scope apply prints "Applied 7 change(s)" instead of 8; at user scope the fixed hook shim's line or record takes its place. In status --json the hook record runs agi (project scope) or the shim (user scope) with args ["run", "hook", "commit-guard"] instead of node on commit-guard.mjs, and catalog --json counts "files": 7 instead of 8 for the commit entry. catalog --json also adds a "maturity" member to every item (ACG-18, see maturity.yaml). Doctor prints no hook script line; its node and project hooks lines are listed in doctor.yaml; the item is also renamed design-source-of-truth (ACG-27). (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `commit-*-claude/0[^56]-*/stdout`
