// Package admin is the Uninstall and Update agent-config version flows of the full-screen app,
// like uninstallFlow and selfUpdateFlow in TS src/tui.ts, and the channel switch that the
// Configuration screen opens (SwitchFlow). Uninstall drives app.UninstallSelection; the update runs the selfupdate package in this process, never another one. The only child
// processes are the re-apply that selfupdate runs with the new binary, and its optional retry.
package admin
