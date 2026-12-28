<!-- Generated from testdata/differences/statusline.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: statusline.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- statusLine.command is `"<shim>" run statusline` (the fixed shim at <data dir>/bin/agi) instead of `bash "<HOME>/.claude/statusline.sh"`. (decision: plan decision statusline: agi run statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/*/HOME/.claude/settings.json`
- Missing: the status line is rendered by agi run statusline, so Go writes no statusline.sh script. (decision: plan decision statusline: agi run statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/*/HOME/.claude/statusline.sh`
- Extra: Go writes the fixed agi shim (an executable sh script) under the data dir for the statusLine command; TypeScript had none. (decision: plan decision statusline: agi run statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/*/HOME/.local/share/**`
- The manifest lists the shim file record (item agi-hook-shim, createdDirs under <HOME>/.local) instead of the statusline.sh file record, and the statusLine json-set record carries the shim command and createdDirs ["<HOME>/.claude"] instead of []: with no script file there, the json-set record owns ~/.claude, so uninstall of that record may remove ~/.claude once it is empty. (decision: plan decision statusline: agi run statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/*/manifest.json`
- Apply, reapply, status and status --json list the hook shim op or record (label hook shim, <data dir>/bin/agi) instead of the status line script at ~/.claude/statusline.sh. In status --json the statusLine json-set record carries the shim command and createdDirs ["<HOME>/.claude"] instead of [], as in the manifest, so uninstall of that record may remove ~/.claude once it is empty. (decision: plan decision statusline: agi run statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/0[1-4]-*/stdout`
- Uninstall removes the hook shim instead of ~/.claude/statusline.sh. (decision: plan decision statusline: agi run statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/08-uninstall/stdout`
- The manifest file differs as listed for manifest.json (shim record and exec-form json-hook records); this is its tree entry. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `statusline-user-claude/*/HOME/.local/state/agent-config/manifest.json`
- Missing: Go writes no statusline.sh; the status line runs `agi run statusline` through the fixed shim. (decision: plan decision statusline (RIG-34))
  - `handoff-user-full/1[12]-*/HOME/.claude/statusline.sh`
