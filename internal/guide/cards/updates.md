# Updates: new versions, channels and going back

Never update, switch the channel or restore on your own. Each one can replace the program
and rewrite installed files. Tell the user which command fits and run it only when they say so.
Outside a terminal the real run needs `--yes`, as in `agi self-update --yes`.
Checking changes nothing: `agi self-update --dry-run`.

## Two ways to update

- Installed with the install script: `agi self-update` replaces the program.
- Installed with a package manager: that manager updates it, for example
  `brew upgrade --cask elvisgastelum/tap/agent-config` or `scoop update agent-config`.
  `agi self-update` changes nothing there and prints the command to use.

## Channels

`stable` is the default. `development` and `experimental` get versions earlier and may have
items that are not in stable yet. Switch with `agi self-update --channel development`; later
updates follow that channel. Homebrew and Scoop have stable only: a switch is refused there and
the message says how to reinstall.

## What is re-applied

After an update the new version writes the installed items again, in the user config and in every
project where agi installed some.

- `agi self-update` does it before it returns.
- After a package manager upgrade, run `agi install --yes`. Otherwise a later command such as
  `agi status` does it; `agi catalog`, `agi run plan`, `agi run query` and dry runs do not.

Then ask the user to restart running agent sessions, which still hold the old texts and hooks.
A team updates every machine before it uses something new, such as a plan repo: an older agi refuses it.

## Go back

`agi self-update --restore` brings back the version, configuration and items from before the last
update or switch, without a download. There is one restore point, so a second restore undoes the
first. Settings changed since then are undone too. Package manager installs have no restore point.
Look first with `agi self-update --restore --dry-run`.
