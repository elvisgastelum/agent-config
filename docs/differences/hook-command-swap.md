<!-- Generated from testdata/differences/hook-command-swap.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: hook-command-swap.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- Go adds the new hook entry before removing the old one in one write and carries hookCreated, createdFile and createdDirs, so the entry keeps its compact layout; TypeScript removes the old hook then adds it fresh in a second write. (decision: user decision 2026-12-03 (RIG-21): follow the ticket wording for hook command swaps)
  - `hook-command-swap-file-created-by-agi/2/tree/.claude/settings.json`
  - `hook-command-swap-file-created-by-agi-different-matcher/2/tree/.claude/settings.json`
  - `hook-command-swap-file-created-by-agi-with-set/2/manifest`
  - `hook-command-swap-file-created-by-agi-with-set/2/tree/.claude/settings.json`
  - `hook-command-swap-file-created-by-agi-with-set/3/tree/.claude/settings.json`
  - `hook-command-swap-file-created-by-agi-user-added-key-then-dropped/3/manifest`
  - `hook-command-swap-file-created-by-agi-user-added-key-then-dropped/3/tree/.claude/settings.json`
  - `hook-command-swap-file-created-by-agi-user-added-key-then-dropped/4/manifest`
  - `hook-command-swap-file-created-by-agi-user-added-key-then-dropped/5/tree/.claude/settings.json`
  - `hook-command-swap-old-created-*/2/tree/.claude/settings.json`
  - `hook-command-swap-new-joins-user-group*/2/manifest`
  - `hook-command-swap-reformatted-by-user/3/manifest`
  - `hook-command-swap-reformatted-by-user-sole-group/3/tree/.claude/settings.json`
  - `hook-command-swap-*-sole-entry/2/tree/.claude/settings.json`
  - `hook-command-swap-other-hook-kept/2/tree/.claude/settings.json`
  - `hook-command-swap-legacy-migration/2/tree/.claude/settings.json`
  - `hook-command-swap-ops-first-order/2/manifest`
  - `hook-command-swap-ops-first-order/3/tree/.claude/settings.json`
