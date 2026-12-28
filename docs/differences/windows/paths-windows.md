<!-- Generated from testdata/differences/windows/paths-windows.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: windows/paths-windows.yaml

Part of the [intentional differences](../../intentional-differences.md) from TypeScript 0.26.

- Backups mirror the original's absolute path as <stamp>\<volume>\<rest> (C\Users\...\home\...), which normalises to <STAMP>/<HOME>/...; Linux and macOS append the absolute path to the stamp (<STAMP><HOME>/...). (decision: docs/windows.md (RIG-60): Backup paths for drive letters)
  - `*/*/HOME/.local/state/agent-config/backups/**`
- The seeded symlinks read back with backslash targets (..\nowhere): Go's os.Symlink writes Windows separators. (decision: docs/windows.md (RIG-60): Symlink privileges and the restore fallback)
  - `seeded-broken-links/*/HOME/.claude/**`
- The seeded symlinks read back with backslash targets (..\dotfiles\claude\skills, <HOME>\dotfiles\claude\CLAUDE.md): Go's os.Symlink writes Windows separators. (decision: docs/windows.md (RIG-60): Symlink privileges and the restore fallback)
  - `seeded-symlinked-dotfiles/*/HOME/.claude/*`
- The settings.json written through the ~/.claude/settings.json symlink: its user-scope hook commands name the agi.exe launcher, as in hooks-windows.yaml. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `seeded-symlinked-dotfiles/*/HOME/dotfiles/claude/settings.json`
