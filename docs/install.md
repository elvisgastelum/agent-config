# Installing agi

`install.sh` installs `agi` from GitHub releases on Linux and macOS. The same
script is the path `agi` uses to self-update (RIG-51). `install.sh` does not
support Windows; on Windows use `install.ps1` (see
[Windows (install.ps1)](#windows-installps1)), install with Scoop, or build from a clone (see the matrix and
[windows.md](windows.md)).

| Platform | `git clone` + `make install` | Homebrew cask | Scoop | `install.sh` / `install.ps1` |
| --- | --- | --- | --- | --- |
| Linux | yes | no | no | yes |
| macOS | yes | yes | no | yes |
| Windows | yes, from Git Bash: `agi.exe` plus hard-linked `.exe` aliases, no hook launcher and no `PATH` change (RIG-62) | no | yes | yes, `install.ps1` (RIG-67) |

Building from source needs Go (1.27+, from `go.mod`), `git` and `make`.

The script needs `sh`, `curl` or `wget`, `tar`, `awk`, `mktemp` and `sha256sum`
or `shasum`. It never uses `sudo`.

## Usage

Install the newest stable release:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh
```

Install the newest development release (`--pre` is the same as
`--channel development`; `--channel experimental` follows the experimental
releases):

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh -s -- --channel development
```

Run `install.sh --help` for the options. To see what would happen without
changing anything, add `--dry-run`.

These commands install the main line. For the gueyp line, see
[The gueyp line](#the-gueyp-line).

## Windows (install.ps1)

`install.ps1` is the Windows installer. It runs on Windows PowerShell 5.1 and
PowerShell 7+, needs no admin rights and never uses `Invoke-Expression`. It
installs the `windows_amd64` or `windows_arm64` zip of a release with the same
version selection, checksum and signature checks as `install.sh`. Every message
goes to stderr and starts with `install.ps1: `.

Download the script, read it, then run it:

```powershell
irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1 -OutFile $env:TEMP\install.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File $env:TEMP\install.ps1
```

To run it in one line, following the development channel:

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1))) -Pre
```

Run `install.ps1 -Help` for the options. To see what would happen without
changing anything, add `-DryRun`.

| Parameter | Meaning |
| --- | --- |
| `-Channel <name>` | Follow `stable` (default), `development` or `experimental`. See [Release selection](#release-selection). |
| `-Pre` | The same as `-Channel development`. Only one of `-Channel` and `-Pre` may be given. |
| `-Version <ver>` | Install this version. Default from `AGI_VERSION`. |
| `-BinDir <dir>` | The install directory. Default from `AGENT_CONFIG_BIN_DIR`, else `%USERPROFILE%\.local\bin`. It must be an absolute path; spaces are allowed. |
| `-RequireSignature` | Fail unless `cosign` (v3+) or a signed-in `gh` verifies the signature. |
| `-DryRun` | Print what would happen and change nothing. |
| `-Uninstall` | Remove what `install.ps1` installed. |
| `-Help` | Print the usage and exit 0. |

The release selection, `AGI_RELEASE_BASE_URL` (test only), `GH_TOKEN` and
`GITHUB_TOKEN` work as for `install.sh`.

What gets installed:

- `<bin dir>\agi.exe` and `<bin dir>\agi.receipt.json`. `install.ps1` and
  Scoop install no `agent-config` or `model-ladder` aliases (only `make install`
  from Git Bash does, as hard links): a symlink needs Developer Mode or an
  administrator, and a copy would go stale when `agi self-update` replaces
  `agi.exe`. `install.ps1` takes over a TypeScript install made under Git Bash
  first, see [Taking over a TypeScript install](#installps1-on-windows).
- The hook launcher `<data dir>\bin\agi.exe`, a copy of `agi-hook-shim.exe` from
  the zip, and `<data dir>\bin\agi.target`, one line with the full path of
  `<bin dir>\agi.exe`. The data dir is `%XDG_DATA_HOME%\agent-config` when
  `XDG_DATA_HOME` is set, else `%USERPROFILE%\.local\share\agent-config`. The bin
  dir must not be the launcher dir. The last channel to install (`install.ps1` or
  Scoop) owns `agi.target`: each one rewrites it to name its own `agi.exe`.
- A running `agi.exe` cannot be overwritten on Windows. The script first takes
  the `agi.exe.updating` lock that `agi self-update` uses (an `agi` started
  mid-swap then skips its start-up clean-up; a lock older than 10 minutes is taken
  over, a fresher one stops the install), then stages
  both binaries as `.new` files, renames the old ones to `.old` and puts the new
  ones in place. If the old `agi.exe` is still running, `agi.exe.old` stays and
  `agi` removes it at its next start. When a binary is locked and cannot be
  renamed (after retrying for 3 seconds), the script rolls back, changes
  nothing and asks you to close agi and run the installer again; the receipt,
  `agi.target` and `PATH` are written only after both binaries are in place.
- The architecture is the native one of the machine, so an emulated x64 shell on
  ARM64 gets the `windows_arm64` build.

The script checks the SHA-256 of the zip against `checksums.txt` on every run,
and the signature as `install.sh` does. It runs the downloaded `agi.exe
--version` only after the checksum matched, and requires the version it
selected. Nothing is installed when a check fails.

It adds the bin dir to your user `PATH` (the registry value `Path` under
`HKCU\Environment`, keeping its type) unless an equal entry is already there,
and tells Windows about the change. Open a new terminal to use `agi`.

The receipt has the same fields as below, with `method` set to `install.ps1`,
and `asset` naming the zip.

`install.ps1 -Uninstall` needs a receipt in the bin dir whose `method` is
`install.ps1`, else it refuses and removes nothing. It removes `agi.exe`, its
`.old` and `.new` leftovers and the receipt, removes the bin dir from the user
`PATH`, and removes the hook launcher and `agi.target` only when `agi.target`
names that `agi.exe`. Another channel may own the launcher; otherwise the script
leaves it and says so. It keeps the directories and every other file. With
`-DryRun` it lists what it would remove.

## From a git clone

Stable releases are published, so the stable channel installs the newest one: use
`install.sh` (the default, see [Usage](#usage) above), the Homebrew cask or Scoop.
`--channel development` above installs a development release instead. To build from source, use the clone
below, which needs Go (the version in `go.mod`), `git` and `make`:

```sh
git clone https://github.com/elvisgastelum/agent-config
cd agent-config
git checkout <tag or main>
make install
```

This puts `agi` in `~/.local/bin` and links `agent-config` and `model-ladder` to
it. The details, including the other `make` targets, the variables and how the
version is derived, are in [build.md](build.md#make).

`make install` writes no receipt, so `agi` treats the binary as an unknown-channel
install for self-update, unless an earlier `install.sh` install left a receipt in the
same directory: `make install` and `make uninstall` leave that receipt as it is. To update, run `git pull && make install`. Use `install.sh` to
install from releases instead.

## Scoop (Windows)

Scoop installs the Windows zip of the newest stable release from the
`elvisgastelum/scoop-bucket` bucket:

```powershell
scoop bucket add elvisgastelum https://github.com/elvisgastelum/scoop-bucket
scoop install elvisgastelum/agent-config
```

It shims `agi.exe` and `agi-hook-shim.exe` and sets up the same hook launcher
as `install.ps1`: `<data dir>\bin\agi.exe` and `agi.target` beside it, here naming
`...\scoop\apps\agent-config\current\agi.exe` ([windows.md](windows.md#scoop)).
The last channel to install owns `agi.target`. Update with `scoop update agent-config`;
`agi self-update` detects Scoop and prints that command. The `agent-config` and
`model-ladder` aliases are not shimmed. See [release.md](release.md#scoop).

To uninstall, run `agi uninstall` first, then `scoop uninstall agent-config`.
Scoop's uninstall leaves the launcher and `agi.target`, now naming a removed
`agi.exe`, so hook and status line entries that `agi uninstall` did not remove
fail closed: the launcher exits 2 and guarded tool calls are blocked.

## Options

| Option | Meaning |
| --- | --- |
| `--channel <name>` | Follow `stable` (default), `development` or `experimental`. Also `--channel=<name>`. See [Release selection](#release-selection). |
| `--pre` | The same as `--channel development`. Only one of `--channel` and `--pre` may be given. |
| `--version <v>` | Install exactly this version. Also `--version=<v>` or `AGI_VERSION`. |
| `--bin-dir <dir>` | Install into `<dir>`. Also `--bin-dir=<dir>` or `AGENT_CONFIG_BIN_DIR`. Default: `$HOME/.local/bin`. |
| `--require-signature` | Fail unless cosign or `gh` verifies the signature. |
| `--dry-run` | Show what would be installed; change nothing. |
| `--json` | Print one JSON document to stdout. Progress goes to stderr. |
| `--uninstall` | Remove `agi`, its aliases and the install receipt. |
| `-h`, `--help` | Show the help text. |

The install directory must be an absolute path. It must not contain whitespace
or any of `*`, `?` and `[`. A trailing `/` is dropped.

`AGI_RELEASE_BASE_URL` is for tests only. It replaces `https://github.com` and
`https://api.github.com` with a base URL. The value must be an `https://` URL
or a loopback `http://` URL with a port, such as `http://127.0.0.1:<port>`.
Production never sets it. See [release.md](release.md).

## Release selection

Each script installs one release line, set by the `AGI_LINE` assignment in
`install.sh` and the `$script:AgiLine` assignment in `install.ps1`; no
command-line flag changes it. The scripts of the `gueyp` branch install
the gueyp line; those of `main` and `next` install the main line. They list
the releases of `elvisgastelum/agent-config` once and pick by the tag forms of
their line, the same rule as `agi self-update` (`internal/selfupdate`). A tag counts only
when it is `v` plus well-formed semver at or above 0.30.0; older tags are the
TypeScript CLI and are never installed.

| Channel | Main line takes | Gueyp line takes |
| --- | --- | --- |
| `stable` (default) | `vX.Y.Z` | `vX.Y.Z-gueyp.N` |
| `development` (`--pre`) | `vX.Y.Z-dev.N`, or a newer `vX.Y.Z` | `vX.Y.Z-gueyp.dev.N`, or a newer `vX.Y.Z-gueyp.N` |
| `experimental` | `vX.Y.Z-exp.N`, or a newer `vX.Y.Z` | `vX.Y.Z-gueyp.exp.N`, or a newer `vX.Y.Z-gueyp.N` |

The newest qualifying tag wins, and a stable build outranks every development
and experimental build of the same `X.Y.Z`: on the main line `X.Y.Z` outranks
`X.Y.Z-dev.N` and `X.Y.Z-exp.N`, and on the gueyp line `X.Y.Z-gueyp.M`
outranks `X.Y.Z-gueyp.dev.N` and `X.Y.Z-gueyp.exp.N`. A follower of a
pre-release channel is therefore not left behind once the stable ships.

Development never takes an `-exp` tag and experimental never
takes a `-dev` tag. Every other form is picked by no channel: the other
line's tags, `-alpha`, `-rc`, a marker without a counter, and build metadata.

If the channel has no release, the script exits non-zero; on `stable` the
message names `--channel development`.

A pinned version (`--version` or `AGI_VERSION`) is installed as given, from
`elvisgastelum/agent-config`, whatever its form; a leading `v` is allowed and a
version below 0.30.0 is refused. It is still verified against the identities
of the script's line. The receipt records the channel given with `--channel`
or `--pre`; without one, a tag form of the script's line records its channel
(on the gueyp line `-gueyp.N` is `stable`), and any other version records
`stable` without a pre-release part, `experimental` for `-exp.N` and
`development` for any other pre-release.

`install.ps1` takes the same channels as `-Channel` and `-Pre`.

Which tags each line uses, which branch releases it and which installer
carries it are in
[release.md](release.md#channels-and-lines): Homebrew and Scoop get main
stable releases only.

An install made with `--pre` by a `v0.30.0` to `v0.33.0` binary (receipt `"channel": "pre"`
without `channel_name`) cannot update itself onto a `-dev` or `-exp` release,
which `release.yml` signs on `next`; reinstall with `--channel development`.
After that the receipt carries `"channel_name": "development"` beside the legacy `"channel": "pre"`. See
[release.md](release.md#old-030x-binaries-on-the-pre-channel).

To roll back, pin an earlier version with `--version` (`-Version` for
`install.ps1`); bad releases are fixed by a newer release, never deleted
([release.md](release.md#rollback)).

### Release listing

The install scripts and `agi self-update` read the release list the same way,
because both lines publish in it: newest first, 100 releases at a time, until a
page holds a release of exactly the wanted line and channel, up to the newest
1000. They then pick among everything they read. A page that cannot be read is
an error.

The release listing comes from the GitHub API, which limits anonymous requests
per IP address; shared CI runners often hit that limit (HTTP 403). When
`GH_TOKEN` (or else `GITHUB_TOKEN`) is set, the script sends it as a bearer
token on the release listing requests to `https://api.github.com` only, which
raises the limit. It never sends the token with a download, follows no redirect
with it, never sends it to `AGI_RELEASE_BASE_URL`, and never prints it. If
GitHub rejects the token (HTTP 401), the script warns and lists the releases
anonymously. A pinned version lists nothing, so it needs no token.

## Verification

Every download is checked in this order:

1. The signature is checked first, when a tool is available:
   - cosign v3 or later verifies the signed `checksums.txt` with
     `cosign verify-blob`. The bundle is `checksums.txt.sigstore.json`. An
     older cosign is not used; a warning says it is not v3 or later.
   - Otherwise `gh attestation verify` checks the archive, only when `gh` is
     signed in. The bundle is `attestation.sigstore.json`. A `gh` that is not
     signed in is not used; a warning says so, and a missing login is not
     treated as a bad signature.
   - Otherwise the script prints a warning. Only the checksum is checked.
2. The SHA-256 checksum is always checked after that. `checksums.txt` must
   list the archive exactly once, and the archive must match that entry. The
   entry is two fields, a 64-character hex hash (either case) and the archive
   name, which may carry a leading `*` binary marker. A duplicate line, a line
   with CRLF endings or a malformed line makes the entry invalid.

The certificate identities and the OIDC issuer are the ones listed in
[verify.md](verify.md) for the script's line: on the main line the
`agent-config` `release.yml` workflow on branch `main` for a stable release, and
on `next` only for `-dev.N` and `-exp.N` releases; on the gueyp line that
workflow on branch `gueyp` only. The scripts pass the identity to cosign
(`--certificate-identity-regexp`) and `gh` (`--cert-identity-regex`) as an
anchored regular expression that matches nothing else, so a
gueyp-line script refuses a release signed on `main` or `next`.

`--require-signature` turns the warning into a failure. A signature that fails
to verify is always a failure.

When the download uses `wget` because `curl` is missing, the script warns that
`wget` cannot refuse a redirect to plain `http`. Install cosign or `gh`, or
pass `--require-signature`, for a signed download.

Any failed check aborts the install. Nothing is installed, and the temporary
directory `${TMPDIR:-/tmp}/agi-install.*` is removed.

## What gets installed

- `agi` is written to the install directory. It is staged in that directory
  and moved into place with an atomic rename. An existing regular `agi` file
  is replaced.
- An existing `agi` symlink, such as a TypeScript `agent-config` install, is
  replaced by the rename, not followed: the link's old target is not changed.
  A warning says "replacing the symlink" and points to `agi finish-upgrade`.
  When install.sh finds a TypeScript install it takes it over first, see
  [Taking over a TypeScript install](#taking-over-a-typescript-install).
- The receipt is written right after `agi` and before the aliases, so
  `--uninstall` can always clean up.
- `agent-config` and `model-ladder` are symlinks to `agi`.
- An alias path is replaced only when it is missing or is already a symlink to
  `agi`. Any other file at that path is left in place, and a warning says so.
  After a TypeScript install, `agi finish-upgrade` takes over; install.sh
  runs it itself.
- If `agi` or `agi.receipt.json` exists and is neither a regular file nor a
  symlink (for example a directory, or a symlink to one), the install stops
  before it changes anything. Remove it or pass another `--bin-dir`.
- The script never uses `sudo`. If the install directory is not writable, it
  stops.
- If the install directory is not on `PATH`, the script prints the line to add
  to your shell profile.

## Taking over a TypeScript install

`install.sh` takes over an existing TypeScript agent-config install itself. It
finds the install in this order:

1. through an `agent-config` wrapper on `PATH`, using the
   `AGENT_CONFIG_HOME` and `AGENT_CONFIG_BIN_DIR` the wrapper exports,
2. else through `AGENT_CONFIG_HOME` and `AGENT_CONFIG_BIN_DIR`,
3. else `~/.local/share/agent-config` and `~/.local/bin`.

Without `--bin-dir` or `AGENT_CONFIG_BIN_DIR`, it installs into the TypeScript
bin directory. With one, that directory wins.

The Go hook shim finds `agi` only through `PATH` and a fixed list of
directories (`~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin`,
`/home/linuxbrew/.linuxbrew/bin`, `/usr/bin`), so when the bin directory is in
neither, the script stops before it changes anything (`--dry-run` only warns).

The script stages `agi` in the bin directory, then backs up the wrappers and runs the downloaded `agi`'s `finish-upgrade --yes` from its
temporary directory, with stdin from `/dev/null`. It links `agi`,
`agent-config` and `model-ladder` only after that succeeded.

- If `finish-upgrade` fails, the script deletes the downloaded `agi`, puts back
  any wrapper that went missing and exits 1. The TypeScript install keeps
  working.
- If `finish-upgrade` took over the hooks but could not remove the checkout or
  the wrappers, the script installs `agi` anyway, because the hooks need it,
  and exits 1. It asks you to run the printed commands and `install.sh` again.
- If the final rename of the staged `agi` fails after the hand-off, the script
  keeps the staged file and says so: run `mv -f '<stage>' '<bin dir>/agi'`.

`--json` adds `"handoff": <TypeScript home>` to the install document. See
[handoff.md](handoff.md) for what `finish-upgrade` does.

### install.ps1 on Windows

`install.ps1` takes over a TypeScript install made with the TypeScript
`install.sh` under Git Bash. It skips the detection for `-Uninstall` and runs it
on Windows only. It finds the install in this order:

1. an `agent-config` or `model-ladder` wrapper (the `#!/bin/sh` script the
   TypeScript `install.sh` writes: it exports `AGENT_CONFIG_HOME`, mentions
   `dist/cli.mjs`, is not a link and is at most 64 KiB) in a `PATH` directory,
   else in `%USERPROFILE%\.local\bin`. The Git Bash paths the wrapper exports
   (`/c/Users/...`) are read as Windows paths (`C:\Users\...`). Its
   `AGENT_CONFIG_BIN_DIR`, else the wrapper's directory, is the TypeScript bin
   directory,
2. else the default checkout `%USERPROFILE%\.local\share\agent-config` with bin
   directory `%USERPROFILE%\.local\bin`.

The install is found when the checkout has `dist\cli.mjs`. Unlike `install.sh`,
the script does not read `AGENT_CONFIG_HOME` or `AGENT_CONFIG_BIN_DIR` from the
environment, and `agi`'s own detection does not either. Without `-BinDir` or
`AGENT_CONFIG_BIN_DIR`, it installs into the TypeScript bin directory.

There is no `PATH` check like the one in `install.sh`: the Windows hooks run
the launcher, which reads `agi.target`, not `PATH`. `-DryRun` logs that it would
run `agi finish-upgrade`.

The script stages `agi.exe` and the launcher as `.new` files, backs up the
`agi`, `agent-config` and `model-ladder` entries of the TypeScript bin directory
and of the install directory, and runs the downloaded `agi.exe`'s
`finish-upgrade --yes` from its temporary directory, with the TypeScript bin
directory moved to the front of `PATH`. Then it swaps the binaries and writes the receipt and
`agi.target`.

- If `finish-upgrade` fails, the script removes the staged files, puts back any
  wrapper that went missing and exits 1. The TypeScript install keeps working.
- If `finish-upgrade` took over the hooks but could not remove the checkout or
  the wrappers, the script installs `agi` anyway, because the hooks need it,
  and exits 1. It asks you to run the printed commands and `install.ps1` again.
- If the swap or the write of the receipt or `agi.target` fails after the
  hand-off, the error says the TypeScript install was already taken over and
  asks you to run `install.ps1` again.

There are still no `agent-config` or `model-ladder` aliases on Windows.

## Receipt

The install writes `agi.receipt.json` next to `agi`, after `agi` and before
the aliases. The file looks like this:

```json
{
  "schema": 1,
  "method": "install.sh",
  "channel": "stable",
  "channel_name": "stable",
  "line": "main",
  "version": "0.30.0",
  "repo": "elvisgastelum/agent-config",
  "asset": "agent-config_0.30.0_linux_amd64.tar.gz",
  "sha256": "<64 hex characters>",
  "signature": "cosign",
  "installed_at": "2026-01-01T00:00:00Z"
}
```

| Field | Meaning |
| --- | --- |
| `schema` | Receipt format version. Always `1`. |
| `method` | `install.sh`, or `install.ps1` on Windows. `--uninstall` (`-Uninstall` for `install.ps1`) only removes a receipt written by its own script. `agi self-update` replaces only binaries whose receipt says `install.sh` or `install.ps1`. |
| `channel` | `stable` or `pre`, the legacy channel field that older `agi` binaries and the install scripts read. `pre` stands for every channel but `stable`: `development` and `experimental` both write `pre`. |
| `channel_name` | `stable`, `development` or `experimental`: the channel `agi self-update` follows. Absent in receipts written by older scripts and binaries. |
| `line` | `main` or `gueyp`: the release line of the installed binary; each install script writes its own line, `gueyp` for the scripts of the `gueyp` branch. Absent in older receipts. |
| `version` | The installed version, without a leading `v`. |
| `branch`, `checkout`, `commit` | Only for a [branch build](#branch-builds): the branch, the local checkout it came from (absent for the managed clone), and the full hash of the commit. `channel`, `channel_name` and `line` then keep the release channel to go back to. |
| `repo` | The release repository the archive came from. Empty for a build from a local checkout. |
| `asset` | The archive name. Empty for a branch build. |
| `sha256` | The SHA-256 of the downloaded archive, or of the binary of a branch build. |
| `signature` | `cosign`, `gh` or `none`, for the check that ran; `sigstore` after `agi self-update`, which verifies the bundle natively (internal/verify); `unsigned` for a branch build. |
| `installed_at` | The install time in UTC, as `YYYY-MM-DDTHH:MM:SSZ`. |

The install scripts and `agi self-update` write `channel_name` and `line`
after `channel`, and keep `channel` so that an older `agi` can still read the
receipt. After
`agi self-update --channel experimental` on the main line the receipt starts:

```json
{
  "schema": 1,
  "method": "install.sh",
  "channel": "pre",
  "channel_name": "experimental",
  "line": "main",
  "version": "0.31.0-exp.1",
```

`agi self-update` reads both forms. It takes the channel from `channel_name`
when it is set, else from `channel`, where `pre` means `development`. A
receipt without `line` is on `main`. It refuses a receipt whose `channel` is
not `stable` or `pre`, or whose `channel_name` or `line` is unknown.

`agi self-update --channel stable|development|experimental` switches the
channel and rewrites the receipt; `--pre` is the same as
`--channel development` and `--stable` the same as `--channel stable`. Only
one of the three may be given. When the new channel has no newer release, the
switch only rewrites the receipt. Switching to a lower channel keeps the
installed items that the new channel hides. A self-update from the command line
that changes the version or the channel, and a switch in the Channel tab, print
one warning for each installed item the channel hides, naming the command to
switch back.

`agi self-update --line main|gueyp` switches the release line, alone (the
channel stays) or with a channel flag. Only this flag, or the [Channel tab](settings.md#channel-tab)
of the app, switches to another line: every other update stays in the line of the installed binary, also when `config.json` names
another one. `--restore` goes back to the line saved in the restore point.

- A line switch installs the newest release of that line and channel, also when
  its version is lower. In the same line, an older release needs `--force`:
  `agi self-update --channel stable --force`.
- The download must be signed by the target line's own release workflow
  ([verify.md](verify.md)).
- A switch to another line, and any downgrade, refuses a release older than the
  first one of its line that keeps the items and settings it does not know:
  an earlier one would drop them from `config.json`. That is v0.33.0 on the main
  line and v0.35.0-gueyp.exp.1 on the gueyp line. The running build must know that
  minimum: main v0.35.0 does not, and refuses the gueyp line
  ([The gueyp line](#the-gueyp-line)).
- A Homebrew, Scoop or `go install` copy has only stable main-line releases.
  Asked for anything else, it exits 1 and names the commands that remove it and
  install the wanted one. A line that is refused as above is refused here too.

A run with a channel, line or branch flag saves the choice in the global `config.json`
([settings.md](settings.md#release-channel)). Other updates leave the saved
channel as it is.

Every `agi self-update` that replaces the binary, a plain update, a switch, a
downgrade or a reinstall with `--force`, from the command line or the app, then
runs the new binary once as `agi install --yes` and waits for it. So the files,
hook entries and status line of every saved item, at user scope and in each
project whose folder still exists, match the new version before the command
returns.

- When that run fails, the new binary stays, a warning gives the reason and the
  command to run (`agent-config install`), and the next start tries again. The
  app also offers to try again at once.
- Nothing runs, and nothing is warned about, when no item is installed or
  `config.json` cannot be read, or on a TypeScript install not yet taken over.
  The same holds when the new version knows none of the saved items.
- `--dry-run`, a declined update and a run that only saves the channel start
  nothing.
- A package manager's upgrade cannot do this: the first `agi` command after it
  re-applies the items, or run `agi install`.

`agi self-update` reads the release list as the install scripts do
([release listing](#release-listing)).

### The gueyp line

The gueyp line has only the `experimental` channel. A new release comes out with every
merge into the `gueyp` branch. Install it with that branch's scripts:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/gueyp/install.sh | sh -s -- --channel experimental
```

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/gueyp/install.ps1))) -Channel experimental
```

Without `--channel experimental` they look for a stable gueyp release, and there is none.
`agi self-update` then stays on the gueyp line.

To the main line, from v0.35.0-gueyp.exp.1 on:

```sh
agi self-update --line main --channel stable
```

An older gueyp build has no `--line`: update it first. The switch saves a
[restore point](#restore-point), so `agi self-update --restore` goes back to the gueyp
build it came from.

From the main line to the gueyp line, with a main build that knows the gueyp minimum:

```sh
agi self-update --line gueyp --channel experimental
```

Main v0.35.0 does not know it yet, and says that the gueyp line has no release that keeps
your settings. Use the gueyp branch's script above there. The Channel tab of the app
offers the same switches.

`prd` and `sprint` are `experimental` items on the gueyp line and `stable` ones on the main
line ([Item maturity](release.md#item-maturity)). They stay installed in both directions.

### Branch builds

`agi self-update --branch <name>` builds `agi` from the head of a git branch on
this machine and installs it over a copy that `install.sh` or `install.ps1` installed.
Nobody signed such a build, and it runs with your rights in every hook, so use a
branch you trust.

```sh
agi self-update --branch feat/x                          # from the official repository
agi self-update --branch feat/x --checkout ~/src/agent-config   # from your own checkout
```

- **Needs** git and Go 1.21 or newer. When one is missing or Go is too old, the run stops and
  says how to install it. Go may download modules and the Go version the branch asks for.
- **Asks first:** the question shows the commit and says that the build is
  unsigned. Outside a terminal it needs `--yes`. `--dry-run` only checks.
- **What is built:** exactly the commit that was shown, never uncommitted files.
  With `--checkout` it is the local branch of that name; the checkout is not
  changed. Without it, `agi` keeps a clone of the official repository in
  `source.git` in its data folder (`~/.local/share/agent-config/source.git`), which every check
  refreshes. You may delete it.
- **Updating:** while a branch build is installed, a plain `agi self-update`
  builds the new head of the same branch, or says that it is up to date.
- **The version** is the newest release in the history of the branch with the commit,
  such as `0.34.0+branch.g0123456789ab`. The items shown are those of the experimental channel.
- **Going back:** `agi self-update --channel stable` (or another channel) installs the newest release of that
  channel, verified as always, also when its version is lower. On the gueyp line that is
  `--channel experimental`, its only channel with releases. `--restore` brings
  back what was there before the build.
- **The branch `gueyp`** always builds a gueyp-line `agi`, also when a main-line install
  builds it. That build then follows the gueyp line. Go back with `--restore`, or with
  `agi self-update --line main --channel stable`.
- **The same as for every update:** a restore point comes first, a build that
  fails or does not run changes nothing, and the new binary re-applies the
  installed items.
- **Refused:** a branch without a release of the installed line in its history that keeps
  saved settings (v0.33.0 or newer on the main line, v0.35.0-gueyp.exp.1 or newer on the gueyp line); a repository that is not agent-config; and `--branch`
  together with `--channel`, `--line`, `--pre`, `--stable` or `--restore`.
- **Only this command or the Channel tab of the Configuration screen starts one.** No file of a repository can, and neither can the saved
  `channel` alone. `agi doctor` warns as long as a branch build is installed.

With `--json`, `check` has `branch` with `name`, `checkout` when there is one,
`commit` and `"signed": false`, and `channel` is `branch`.

### Restore point

Before it changes anything, `agi self-update` saves a restore point. It does so
for every run that replaces the binary (a plain update, a switch, a downgrade or
a reinstall) and for a channel switch that only rewrites the receipt. When the
restore point cannot be saved, the run stops with nothing changed.

`agi self-update --restore` brings that state back, without a download. In the
app it is the entry "Restore the previous version", which shows once a restore
point is saved and says so when that one cannot be used.

- **What is saved:** the binary, the receipt, the global `config.json` and the
  `migrations.json` beside it, the install records (`manifest.json`) and the
  start-up marker, with a SHA-256 checksum of each in `point.json`. A file that did
  not exist is saved as absent. `products.json` and `credentials.json` are not
  saved or changed.
- **Where:** `restore/current` in the state folder
  (`~/.local/state/agent-config/restore/current`). `config.json` may hold private
  values, so only you can read the folder: on Linux and macOS folders are `0700` and files
  `0600`; on Windows the folder has an access list with your user alone, which
  its files inherit. `agi` never prints the saved contents.
- **How many:** one, the state before the last run. It takes the size of the
  binary, about 26 MB, and twice that while a run replaces it. A run that fails keeps the
  earlier one. It replaces the `agi.old` copy that earlier versions left beside
  the binary, and the next update removes that copy. `backup` in the `--json` output of
  an update is the binary in the restore point.
- **What a restore does:** it checks every file against its checksum, runs the saved
  binary once with `--version`, swaps it in, and writes the receipt and the
  configuration back as they were. Changes made to `config.json` since then are undone
  too. Then the restored binary re-applies its items, as after an update, and
  what is left of the replaced version is removed. So hook entries and files that
  only that version wrote are gone. The records are the ones the re-apply writes;
  the saved records are used only when the current ones are missing or cannot be
  read.
- **Items installed since** the restore point was saved are removed, also ones
  that only the replaced version knows, and items uninstalled since come back. A
  file you edited stays, with a note.
- **A second restore** undoes the first: the state a restore replaces becomes the
  new restore point.
- **Refused, with nothing changed:** a restore point that is missing, damaged, saved
  by a newer format or taken from an `agi` in another folder. The minimum
  version of a switch does not apply.
- **When it fails**, the installed version and files come back. When it is stopped
  half way, run it again to finish it; until then the next `agi` command
  re-applies the items that are configured. A `config.json` that
  changed in between is kept as `config.edited-1.json` in the restore point
  until the next update or restore. When only the re-apply fails, the
  restored version stays and the warning names the command to run.
- `--restore` cannot be combined with `--channel`, `--line`, `--branch`,
  `--checkout`, `--pre`, `--stable` or `--force`. `--dry-run` only checks the restore point. Outside a terminal it
  needs `--yes`. A Homebrew, Scoop or `go install` copy has no restore point and
  gets its package manager's command, as for an update.
- A version from before this command (v0.34.0 and older) saves no restore point
  and has no `--restore`. After a downgrade to one, run `agi self-update` to go forward again.
  After an update from one there is nothing to restore yet:
  [Going back from v0.35.0](upgrading.md#going-back-from-v0350) has the commands.
- `agi uninstall` and the uninstall scripts leave the folder. Delete `restore` in the state folder to
  remove the copy of your configuration.

With `--json`, `--restore` prints `restore` (`restorable`, `method`,
`executable`, `reason` or `upgrade_command` when there is one, `current`, and
`saved` with `version`, `channel`, `line` and `saved_at`) and `restored`. After a
restore it adds `version`, `channel`, `message` and, when items were re-applied,
`reapplied`.

## JSON output

With `--json`, stdout carries only the JSON document. Each document is printed
with its keys in the order shown.

Install:

```json
{
  "ok": true,
  "action": "install",
  "dry_run": false,
  "version": "0.30.0",
  "channel": "stable",
  "channel_name": "stable",
  "line": "main",
  "repo": "elvisgastelum/agent-config",
  "asset": "agent-config_0.30.0_linux_amd64.tar.gz",
  "bin_dir": "/home/user/.local/bin",
  "binary": "/home/user/.local/bin/agi",
  "aliases": ["/home/user/.local/bin/agent-config", "/home/user/.local/bin/model-ladder"],
  "receipt": "/home/user/.local/bin/agi.receipt.json",
  "signature": "cosign"
}
```

`aliases` lists only the links that were created. An alias that was left in
place is not listed.

Dry run:

```json
{
  "ok": true,
  "action": "install",
  "dry_run": true,
  "version": "0.30.0",
  "channel": "stable",
  "channel_name": "stable",
  "line": "main",
  "repo": "elvisgastelum/agent-config",
  "asset": "agent-config_0.30.0_linux_amd64.tar.gz",
  "bin_dir": "/home/user/.local/bin"
}
```

Uninstall:

```json
{
  "ok": true,
  "action": "uninstall",
  "dry_run": false,
  "removed": ["/home/user/.local/bin/agent-config", "/home/user/.local/bin/model-ladder", "/home/user/.local/bin/agi", "/home/user/.local/bin/agi.receipt.json"]
}
```

With `--dry-run`, `dry_run` is `true` and nothing is removed. `removed` still
lists the paths that would be removed.

Error:

```json
{
  "ok": false,
  "error": "<message>"
}
```

An error also prints `install.sh: error: <message>` to stderr and exits with
status 1. The message names the failed check. A failed check always leaves
nothing installed.

## Uninstall

`install.sh --uninstall` needs the receipt in the install directory. If the
receipt is missing, or it was not written by `install.sh`, the script refuses
and removes nothing.

With a valid receipt, the script removes:

- `agent-config` and `model-ladder`, only when they are symlinks to `agi`,
- `agi`, when it is a regular file,
- `agi.receipt.json`.

Use `--bin-dir` or `AGENT_CONFIG_BIN_DIR` to point at the same directory that
the install used. Add `--dry-run` to see the list first.

## Tests

The install tests are a Go harness in `tests/install/`. It runs `install.sh`
against `tools/releaseserver`, a loopback release server, serving synthetic
GoReleaser-shaped dists whose `agi` is a small shell script. The harness sets
`AGI_RELEASE_BASE_URL` to that server.

`.github/workflows/install.yml` runs only by hand, before a release
(`gh workflow run install.yml --ref <branch>`; pull requests run only `ci.yml`
job `test`, RIG-160). Its `snapshot-linux` job runs the harness on the
self-hosted homelab runner, and also installs the
real snapshot of the branch twice, each into its own bin
directory and `HOME`, checking that `agi --version` prints the snapshot
version. The `snapshot-macos` job does the same install on GitHub-hosted
`macos-latest`. Snapshot versions are picked by no
channel (see [Release selection](#release-selection)), so both installs pin
them: `install.sh --pre --version <v>` installs the GoReleaser snapshot
(`0.30.0-0.snapshot+<commit>`) from the release server, and
`install.sh --version <v>` installs a rebuild of the same commit versioned
`0.30.0+snapshot.<commit>`, served by a second release server started with
`-stable`. Channel picking itself is covered by the harness's fixture release
lists (`TestChannelSelection`). The ranking of `agi self-update` is covered by
`TestCompareRelease` and `TestResolveByLineAndChannel` in
`internal/selfupdate/source_channel_test.go`. The default `source=snapshot` runs all three
snapshot jobs. The `published-pre` source runs only by hand
(`gh workflow run install.yml --ref <branch> -f source=published-pre`): it installs the newest
development release (or a newer stable) on `ubuntu-latest` and `macos-latest` and checks the
signature with `--require-signature`.

All three snapshot jobs also install the tag forms of the installers' line with real
signatures: the gueyp list below on `gueyp`, the main list on `main`. `TestStageSignedReleases` rebuilds agi into the host
snapshot archive as each version and signs it; a test cosign verifies them
against a local trust root. `tests/install/tagforms.sh` (and
`tests/install-windows/tagforms.ps1` on Windows, under PowerShell 7 and
Windows PowerShell 5.1) reads the line from the installer and runs
`--require-signature` installs:

- Main line: `0.30.1`, `0.31.0-dev.1`, `0.31.0-exp.1` and `0.30.0` are signed
  under the main-line identities. No channel installs `0.30.1`, `--channel
  development` and `--pre` install `0.31.0-dev.1`, `--channel experimental`
  installs `0.31.0-exp.1`, and `--version 0.30.0` pins an earlier main tag
  while `0.30.1` is newest. `0.31.0-dev.2`, signed for `refs/heads/gueyp`, and the
  stable `0.30.2`, signed for `refs/heads/next`, are refused and leave nothing
  installed.
- Gueyp line: `0.30.1-gueyp.1`, `0.31.0-gueyp.dev.1`, `0.31.0-gueyp.exp.1`,
  `0.30.0-gueyp.exp.1` and `0.30.0-gueyp.1` are signed under the gueyp identity and
  picked the same way; `--version 0.30.0-gueyp.1` pins an earlier gueyp tag.
  The rollback pin `--version 0.30.0-gueyp.exp.1` installs that tag, and
  `agi self-update --channel experimental --dry-run` on it then finds
  `0.31.0-gueyp.exp.1` ([Release](release.md#rollback)).
  `0.31.0-gueyp.dev.2`, signed for `refs/heads/main`, is refused and leaves
  nothing installed.

Every verification line names the identity it checks against, for example
`verifying the signature of checksums.txt with cosign (identity
release.yml@refs/heads/gueyp)`; the tag-form scripts assert it.

After the tag forms, all three jobs run `TestUpdateAndRestore` in `tests/install/`
with a real `agi` in a temporary home. The install script installs `0.30.0`
(`0.30.0-gueyp.1` on the gueyp line), that
binary updates itself to `0.30.1` (`0.30.1-gueyp.1`) with `agi self-update`, and
`agi self-update --restore` runs twice. After each step the test checks the version,
the receipt and the installed items, on Windows also the version the hook launcher
starts, and after a restore that `config.json` is back byte for byte. The staged
binaries are built with the tag `agi_test_trust_root`: they trust the local root named
by `AGI_TEST_TRUSTED_ROOT` and do not ask for a certificate timestamp (SCT), which the
test signer cannot issue. No release is built with that tag, and
`TestReleasesUseThePublicTrustRoot` in `tools/release` keeps it so.

The `published-stable` source of `install.yml` runs only by hand
(`gh workflow run install.yml --ref <branch> -f source=published-stable -f
version=<x.y.z>`, the input `version` defaults to `0.30.0`). Its `published-stable`
job runs `install.sh --version V --require-signature` on `ubuntu-latest` and
`macos-latest`, and its `published-stable-windows` job runs
`install.ps1 -Version V -RequireSignature` on `windows-latest` under PowerShell 7
and Windows PowerShell 5.1. Each asserts that `agi --version` prints `V`.

The `published-gueyp-rollback` source of `install.yml` runs only by hand too
(`gh workflow run install.yml --ref gueyp -f source=published-gueyp-rollback -f
rollback-from=<x.y.z-gueyp.exp.n>`, default `0.30.0-gueyp.exp.1`). Its
`published-gueyp-rollback` job (`ubuntu-latest`, `macos-latest`) and
`published-gueyp-rollback-windows` job (`windows-latest`, PowerShell 7) pin that
published experimental tag with `--version` / `-Version` and
`--require-signature`, then run `agi self-update --channel experimental`: it
must find a newer `-gueyp.exp.N` tag, install it, and `agi --version` must
print it ([Release](release.md#rollback)).

The `published` source of `packages.yml` also runs only by hand
(`gh workflow run packages.yml --ref <branch> -f source=published -f
version=<x.y.z>`). Its `homebrew-published` job runs
`brew install --cask elvisgastelum/tap/agent-config` on `macos-latest`. Its
`scoop-published` job runs `scoop bucket add elvisgastelum
https://github.com/elvisgastelum/scoop-bucket` and then
`scoop install elvisgastelum/agent-config` on `windows-latest`, then checks
`agi --version`.

The `snapshot-windows` job tests `install.ps1` on GitHub-hosted `windows-latest`,
when `install.yml` is dispatched with the default `source=snapshot`. It builds the snapshot and the stable rebuild the
same way, lints `install.ps1` and `tests/install-windows/` with PSScriptAnalyzer,
and runs `tests/install-windows/unit.ps1` (pure functions: versions, URLs,
checksums, receipt, PATH helpers) and `tests/install-windows/e2e.ps1`, each under
PowerShell 7 and Windows PowerShell 5.1. `e2e.ps1` starts the release servers and
installs the pre and stable snapshots pinned with `-Version`, checks the receipt, the hook
launcher, the user `PATH`, the checksum and `-RequireSignature` failures, the
one-line `[scriptblock]::Create` form and the uninstall cases. `unit.ps1` also
covers the take-over helpers: `ConvertFrom-AgiShellPath`, `Read-AgiTsWrapper`,
`Test-AgiHandoffPartial`, the wrapper backup and restore, and `Find-AgiTsInstall`
(on Windows only).

The TypeScript hand-off is no longer run in CI. `handoff.yml` (jobs `takeover`,
`takeover-windows`, `published-takeover` and `published-takeover-windows`) and
the hand-off steps of `packages.yml` were removed in RIG-160, together with the
`TS_REF` install they used. The hand-off tests still exist and run locally:
`tests/install/handoff` (after `goreleaser release --snapshot --clean
--skip=sign`, run `go test ./tests/install/handoff/ -v -count=1 -handoff`, with
Node 22.13+, `git` and network access, or `-ts-repo <local clone>`),
`tests/install-windows/handoff.ps1` on Windows, and
`tests/packages/*/handoff_test.go` with `-handoff`. They install TypeScript
agent-config with its `install.sh`, take it over with the Go installer or
package, and check the swapped hooks, the removed checkout and wrappers and
`agi doctor`. A forced `finish-upgrade` failure must leave the TypeScript CLI
working.

`.github/workflows/cutover.yml` and `scripts/cutover/merge-rehearsal.sh` existed
only for the cutover (RIG-76) and were removed after it, so no workflow
rehearses the merge any more. The rehearsal ran on pull requests on
GitHub-hosted `ubuntu-latest` and `macos-latest`. The script cloned TypeScript
agent-config read-only, merged its `main` with this repository
(`git merge --allow-unrelated-histories`), removed every Node file and pushed
the result without `--tags` to a local bare remote only, never to GitHub. It
checked that the remote listed only `v0.26.x` tags until `v0.30.0` was tagged
on the merged `main`, that neither the Go tree nor the `v0.30.0` tree held any
Node file, and that a TypeScript 0.26 install that followed `main` ran
`agent-config self-update --yes`, reported "the previous version is still
installed and working" and kept running. Finally the `v0.26.0` `install.sh`
installed TypeScript 0.26.0 with `AGENT_CONFIG_REF=v0.26.0`, and the Go
`install.sh` one-liner took it over. The script remains in git history at tag
`v0.30.0`.
