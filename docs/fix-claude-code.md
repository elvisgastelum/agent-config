# fix-claude-code

`agi run fix-claude-code diagnose|fix` and `agi run fix-claude-code remote <host> [diagnose|fix]` port
`src/macfix.ts` of the TypeScript CLI (TS_REF) into `internal/macfix`; `internal/cli/fixclaudecode.go`
wires the flags `--binary`, `--timeout`, `--password-stdin` and `--password-file`.

## Repair sequence

Every side effect goes through `macfix.System` (`RealSystem` runs real commands), so tests replay
the TypeScript sequence with a fake Mac: find the binary (login shell `command -v claude`,
`$HOMEBREW_PREFIX/bin`, `~/.local/bin`, `~/.claude/local`), check its signature, Team ID
`Q6L2SF6YDW` and notarization, read its quarantine flag, launch it with `--version`; in fix
mode remove the quarantine flag, then restart syspolicyd with `sudo killall syspolicyd`. Exit
codes: 0 launches, 1 still failing, 2 refused. On any system other than macOS, diagnose and fix
print `FAIL agi run fix-claude-code repairs macOS only...` and exit 2 without running anything;
`remote <host>` works from any system with ssh.

## The admin password

It only ever travels through stdin:

- locally it comes from `--password-file` or `--password-stdin` (first line) and reaches sudo
  as `sudo -S -p '' killall syspolicyd` with the password on sudo's stdin; without either flag
  sudo runs with `-n`;
- for `remote <host> fix` without either flag it is typed at a hidden prompt (the terminal is
  in raw mode, nothing is echoed, Ctrl-C exits 130) and is written to ssh's stdin, where the
  remote CLI reads it with `--password-stdin`;
- in the full-screen fix flow it is typed into a dedicated masked reader (see below);
- it is never an argument, an environment variable, a log or error line, a file or the config.

## The fix flow in the full-screen app

`agi run fix-claude-code` with no target, in a terminal, opens the full-screen app straight on the
fix flow without the main menu (TS `runFixTui`); the main menu entry "Fix Claude Code
Permissions (MacOS)" opens the same flow (`internal/tui/macfix`). Without a terminal it exits
with the usage error `no terminal for the picker; pass diagnose, fix or remote <host> to run
fix-claude-code`.

The questions follow TS `fixFlow`: which Mac (This Mac, the hosts of `~/.ssh/config`, or another
one typed by hand and checked with `IsSafeHost`), Diagnose or Fix, and for Fix where the admin
password comes from: typed now, the first line of a file, or none for passwordless sudo. Esc
goes back one question; at the first one it returns to the menu, or cancels with 130 when the
flow was opened by `agi run fix-claude-code`. On "This Mac" off macOS the flow refuses like the CLI
(`FAIL agi run fix-claude-code repairs macOS only...`, exit 2) instead of running anything.

The typed password lives in a byte buffer (`secret`) that is never a string field of the model:
the view shows one mask symbol per character (`•`, or `*` in accessible mode), every fmt verb
prints `[redacted]`, and the bytes sit behind a second pointer so a dump of the model, or a
panic value, prints an address only. Backspace, growth, Esc, Ctrl+C and the hand-off to the fixer wipe
the bytes; the fixer takes the password once, off the bubbletea goroutine, and sends it on stdin
as above. The fixer's lines, and for a remote Mac the ssh output (escape sequences and carriage
returns stripped, ssh in `BatchMode`), go to a log in the result view instead of the screen, and
are printed again after the app quits.

## Fixing another Mac

The other Mac needs an `agi` that has `agi run`, and the item `fix-claude-code-permissions`. `macfix.Launcher`
locates its CLI: `${AGENT_CONFIG_BIN_DIR:-$HOME/.local/bin}/agent-config` first, then `agent-config`
or `agi` on the remote PATH widened with `/opt/homebrew/bin` and `/usr/local/bin`. Two probes run
before the command, and before the password leaves this machine:

1. `--version` must print a bare semver. Otherwise the message says to install agent-config there.
2. A bare `agi run` must exit 0 and list `fix-claude-code`. Exit 2 is an unknown command, so that
   `agi` is too old, and the message gives the command to update it: `agi self-update`. The version
   number is not compared, because a development or branch build carries the number of an older
   release. When the list lacks the command, the message gives `agi install
   fix-claude-code-permissions`. Any other failure stops
   too, with its exit code and output. Only when that `agi` could not read which items are installed
   does the command run anyway, as `agi run` itself does.

A Mac with TypeScript 0.26, or an `agi` without `agi run`, calls the old top-level name, so it cannot
fix a Mac with this version.
