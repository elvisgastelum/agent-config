<!-- Generated from testdata/differences/windows/shim-windows.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: windows/shim-windows.yaml

Part of the [intentional differences](../../intentional-differences.md) from TypeScript 0.26.

- The plan printed before the --yes error has no hook-shim line: agi writes no shim on Windows. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `bad-flags/01-install-no-yes/stderr`
- The manifest has no hook-shim file record: agi writes no shim on Windows. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `commit-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `content-installed/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-all/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude-custom/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude-existing/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-broken-links/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-existing-backups/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-jsonc-claude-settings/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-symlinked-dotfiles/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-user-edited/*/HOME/.local/state/agent-config/manifest.json`
  - `statusline-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `uninstall-edited-exit-3/*/HOME/.local/state/agent-config/manifest.json`
  - `uninstall-runtime-exit-3/*/HOME/.local/state/agent-config/manifest.json`
- The hook-shim plan or status line (or its --json record) is absent, `Applied N change(s)` counts one change fewer, and the `status --json` hook records name the `agi.exe` launcher as their `command`: agi writes no shim on Windows. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `commit-user-claude/*/stdout`
  - `content-installed/*/stdout`
  - `model-ladder-user-all/*/stdout`
  - `model-ladder-user-claude/*/stdout`
  - `model-ladder-user-claude-custom/*/stdout`
  - `model-ladder-user-claude-existing/*/stdout`
  - `seeded-broken-links/*/stdout`
  - `seeded-jsonc-claude-settings/*/stdout`
  - `seeded-user-edited/*/stdout`
  - `statusline-user-claude/*/stdout`
  - `brief-user-claude/*/stdout`
  - `combo-shared-files-user/*/stdout`
  - `combo-t3-composed-user-claude/*/stdout`
  - `handoff-project-full/*/stdout`
  - `planning-user-claude/*/stdout`
- The hook-shim plan or status line (or its --json record) is absent, and `Applied N change(s)` counts one change fewer: agi writes no shim on Windows. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `seeded-existing-backups/*/stdout`
  - `seeded-symlinked-dotfiles/*/stdout`
  - `uninstall-edited-exit-3/*/stdout`
  - `uninstall-runtime-exit-3/*/stdout`
  - `combo-figma-on-off/*/stdout`
- The hook-shim plan or status line (or its --json record) is absent, `Applied N change(s)` counts one change fewer, and the `status --json` hook and statusLine records name the `agi.exe` launcher as their `command`: agi writes no shim on Windows. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `handoff-user-full/*/stdout`
