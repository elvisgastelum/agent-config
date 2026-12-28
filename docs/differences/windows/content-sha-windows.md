<!-- Generated from testdata/differences/windows/content-sha-windows.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: windows/content-sha-windows.yaml

Part of the [intentional differences](../../intentional-differences.md) from TypeScript 0.26.

- The sha of the brief skill, command or prompt is the Windows text's (the briefs folder is the absolute Windows path, RIG-110). (decision: docs/windows.md (RIG-60): Cosmetic follow-ups (RIG-110))
  - `brief-*/*-status-json/stdout`
- The sha of the continue skill, command or prompt is the Windows text's (the briefs folder is the absolute Windows path, RIG-110). (decision: docs/windows.md (RIG-60): Cosmetic follow-ups (RIG-110))
  - `continue-*/*-status-json/stdout`
- The settings.json record's sha is the Windows file's: the planning-guard matcher lists PowerShell after Bash (content.WindowsShellTools, RIG-63). (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `planning-*-claude/*-status-json/stdout`
  - `combo-shared-files-user/*-status-json/stdout`
- The sha of the brief and continue texts at user scope (briefs folder path, RIG-110) and of settings.json (the planning-guard and brief-guard matchers add PowerShell, RIG-63). (decision: docs/windows.md (RIG-60): Cosmetic follow-ups (RIG-110); The shell splitter and PowerShell / cmd syntax)
  - `combo-t3-composed-user-claude/*-status-json/stdout`
  - `handoff-*-full/*-status-json/stdout`
