<!-- Generated from testdata/differences/kaneo-mode.yaml by TestIntentionalDifferencesDoc. Do not edit. -->

# Listed differences: kaneo-mode.yaml

Part of the [intentional differences](../intentional-differences.md) from TypeScript 0.26.

- The kaneo item became the mode kaneo of the track item (IPT-74): the saved entry names track, and the tracking of the user is saved as plans.tracking, which stays after an uninstall. An install under the old name writes no tracking into a project, so the entry there has migratedFrom instead. (decision: Go-only: the kaneo item is a mode of track (IPT-74))
  - `kaneo-user-*[eix]/0[128]-*/**/config.json`
  - `kaneo-project-*/0[12]-*/**/config.json`
  - `combo-shared-files-project/0[1-7]-*/**/config.json`
  - `combo-shared-files-user/0[2-8]-*/**/config.json`
  - `combo-shared-files-user/1[0-2]-*/**/config.json`
  - `combo-t3-composed-user-claude/0[4-689]-*/**/config.json`
  - `combo-t3-composed-user-claude/1[0-3]-*/**/config.json`
  - `combo-t3-first-project-codex/0[5-7]-*/**/config.json`
  - `content-installed/02-install-kaneo/**/config.json`
  - `seeded-jsonc-opencode/0[2-5]-*/**/config.json`
- The kaneo item became the mode kaneo of the track item (IPT-74): the block of the user has one more sentence, that a repository with another tracking goes by that one. Every other line equals the golden. (decision: Go-only: the kaneo item is a mode of track (IPT-74))
  - `kaneo-user-claude/0[12]-*/HOME/.claude/CLAUDE.md`
  - `kaneo-user-codex/0[12]-*/HOME/.codex/AGENTS.md`
  - `kaneo-user-opencode/0[12]-*/HOME/.config/opencode/AGENTS.md`
  - `kaneo-user-pi/0[12]-*/HOME/.pi/agent/AGENTS.md`
  - `combo-shared-files-user/0[2-6]-*/HOME/.claude/CLAUDE.md`
  - `combo-shared-files-user/0[2-6]-*/HOME/.codex/AGENTS.md`
  - `combo-t3-composed-user-claude/0[4-689]-*/HOME/.claude/CLAUDE.md`
  - `combo-t3-composed-user-claude/1[0-2]-*/HOME/.claude/CLAUDE.md`
  - `content-installed/02-install-kaneo/HOME/.claude/CLAUDE.md`
  - `seeded-jsonc-opencode/0[23]-*/HOME/.config/opencode/AGENTS.md`
  - `handoff-user-full/1[12]-*/HOME/.claude/CLAUDE.md`
  - `handoff-user-full/1[12]-*/HOME/.codex/AGENTS.md`
  - `handoff-user-full/1[12]-*/HOME/.config/opencode/AGENTS.md`
  - `handoff-user-full/1[12]-*/HOME/.pi/agent/AGENTS.md`
- The kaneo item became the mode kaneo of the track item (IPT-74): an install under the old name works as before and names the new command on stderr. (decision: Go-only: the kaneo item is a mode of track (IPT-74))
  - `kaneo-*-*[eix]/0[12]-*/stderr`
  - `combo-shared-files-project/01-install-kaneo/stderr`
  - `combo-shared-files-user/0[26]-*/stderr`
  - `combo-t3-composed-user-claude/04-install-kaneo/stderr`
  - `combo-t3-first-project-codex/05-install-kaneo/stderr`
  - `content-installed/02-install-kaneo/stderr`
  - `handoff-*-full/02-*/stderr`
  - `seeded-jsonc-opencode/0[23]-*/stderr`
- The track item composes the rules of a plan repo into /continue, /brief and /planning of its scope (IPT-75), so installing it plans them again. In another mode they are unchanged. (decision: Go-only: the kaneo item is a mode of track (IPT-74), and track composes the plan repo rules (IPT-75))
  - `combo-t3-composed-user-claude/04-install-kaneo/stdout`
  - `combo-t3-first-project-codex/05-install-kaneo/stdout`
- The kaneo item became the mode kaneo of the track item (IPT-74): the item of each op is track. (decision: Go-only: the kaneo item is a mode of track (IPT-74))
  - `kaneo-*-*[eix]/02-reapply/stdout`
  - `combo-shared-files-user/06-reapply-kaneo/stdout`
  - `combo-t3-first-project-codex/06-reapply-t3-code-integration/stdout`
  - `seeded-jsonc-opencode/03-*/stdout`
- The kaneo item became the mode kaneo of the track item (IPT-74): the printed configuration names track and has plans.tracking. (decision: Go-only: the kaneo item is a mode of track (IPT-74))
  - `content-installed/09-config/stdout`
  - `content-installed/10-config-json/stdout`
