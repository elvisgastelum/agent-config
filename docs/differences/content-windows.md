<!-- Generated from testdata/differences/content-windows.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: content-windows.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- The settings.json record's sha is the Windows file's: the planning-guard matcher lists PowerShell after Bash (content.WindowsShellTools, RIG-63). (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `planning-*-claude/*/manifest.json`
  - `planning-*-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `combo-shared-files-*/*/manifest.json`
  - `combo-shared-files-*/*/HOME/.local/state/agent-config/manifest.json`
- The briefs folder is written as the absolute Windows path (`<HOME>\.local\state\agent-config\briefs`) instead of `~/.local/state/agent-config/briefs`, because briefDirText abbreviates only a path under the home folder plus `/` (RIG-110). (decision: docs/windows.md (RIG-60): Cosmetic follow-ups (RIG-110))
  - `brief-*/*/**/skills/brief/SKILL.md`
  - `brief-*/*/**/commands/brief.md`
  - `brief-*/*/**/prompts/brief.md`
  - `continue-*/*/**/skills/continue/SKILL.md`
  - `continue-*/*/**/commands/continue.md`
  - `continue-*/*/**/prompts/continue.md`
  - `combo-figma-on-off/*/**/skills/brief/SKILL.md`
  - `combo-figma-on-off/*/**/skills/continue/SKILL.md`
  - `combo-t3-composed-user-claude/*/**/skills/brief/SKILL.md`
  - `combo-t3-composed-user-claude/*/**/skills/continue/SKILL.md`
  - `handoff-*-full/*/**/skills/brief/SKILL.md`
  - `handoff-*-full/*/**/commands/brief.md`
  - `handoff-*-full/*/**/prompts/brief.md`
  - `handoff-*-full/*/**/skills/continue/SKILL.md`
  - `handoff-*-full/*/**/commands/continue.md`
  - `handoff-*-full/*/**/prompts/continue.md`
- The file record's sha is the Windows text's (the brief and continue texts name the briefs folder as the absolute Windows path, RIG-110). (decision: docs/windows.md (RIG-60): Cosmetic follow-ups (RIG-110))
  - `brief-*/*/manifest.json`
  - `brief-*/*/HOME/.local/state/agent-config/manifest.json`
  - `continue-*/*/manifest.json`
  - `continue-*/*/HOME/.local/state/agent-config/manifest.json`
  - `combo-figma-on-off/*/manifest.json`
  - `combo-figma-on-off/*/HOME/.local/state/agent-config/manifest.json`
  - `combo-t3-composed-user-claude/*/manifest.json`
  - `combo-t3-composed-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `handoff-*-full/*/manifest.json`
  - `handoff-*-full/*/HOME/.local/state/agent-config/manifest.json`
- The planning-guard and brief-guard hook matchers list PowerShell after Bash on Windows (content.WindowsShellTools, RIG-63), so the entry's matcher and its label "PreToolUse hook (<matcher>) ..." differ. (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `planning-*-claude/*/**/.claude/settings.json`
  - `planning-*-claude/*/stdout`
  - `brief-*-claude/*/**/.claude/settings.json`
  - `brief-*-claude/*/stdout`
  - `combo-figma-on-off/*/**/.claude/settings.json`
  - `combo-figma-on-off/*/stdout`
  - `combo-t3-composed-user-claude/*/**/.claude/settings.json`
  - `combo-t3-composed-user-claude/*/stdout`
  - `combo-shared-files-*/*/**/.claude/settings.json`
  - `combo-shared-files-*/*/stdout`
  - `handoff-*-full/*/**/.claude/settings.json`
  - `handoff-*-full/*/stdout`
