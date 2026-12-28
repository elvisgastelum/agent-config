<!-- Generated from testdata/differences/ladder.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: ladder.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- The manifest file differs as listed for manifest.json (shim record and exec-form json-hook records); this is its tree entry. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `model-ladder-user-all/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude-custom/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude-existing/*/HOME/.local/state/agent-config/manifest.json`
- Install and uninstall print no "<name>-guard hook script" / "status line script" lines (Go writes no .mjs or statusline.sh), print the hook shim line in their place at user scope, and their change counts drop accordingly. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `model-ladder-user-all/01-apply/stdout`
  - `model-ladder-user-all/02-reapply/stdout`
  - `model-ladder-user-all/08-uninstall/stdout`
  - `model-ladder-user-claude/01-apply/stdout`
  - `model-ladder-user-claude/02-reapply/stdout`
  - `model-ladder-user-claude/08-uninstall/stdout`
  - `model-ladder-user-claude-custom/01-apply/stdout`
  - `model-ladder-user-claude-custom/02-reapply/stdout`
  - `model-ladder-user-claude-custom/08-uninstall/stdout`
  - `model-ladder-user-claude-existing/01-apply/stdout`
  - `model-ladder-user-claude-existing/02-reapply/stdout`
  - `model-ladder-user-claude-existing/08-uninstall/stdout`
