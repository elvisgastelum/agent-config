<!-- Generated from testdata/differences/uninstall.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: uninstall.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- Uninstalling the item that created a shared file or folder before the others no longer leaves it empty: what the undone record proves agent-config created passes to the records that stay, and the last one removes it. (decision: IPT-78: uninstall in any order leaves no empty shared file or folder)
  - `combo-figma-on-off/11-uninstall-planning/HOME/.claude`
  - `combo-figma-on-off/11-uninstall-planning/HOME/.claude/skills`
  - `combo-shared-files-project/09-uninstall-planning/PROJECT/**`
  - `combo-t3-composed-user-claude/13-uninstall-kaneo/HOME/.claude`
  - `combo-t3-composed-user-claude/13-uninstall-kaneo/HOME/.claude/CLAUDE.md`
  - `combo-t3-composed-user-claude/13-uninstall-kaneo/HOME/.claude/agents`
  - `combo-t3-composed-user-claude/13-uninstall-kaneo/HOME/.claude/skills`
  - `removal-of-everything/2/tree/.claude/agents`
