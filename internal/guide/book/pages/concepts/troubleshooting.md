---
title: Troubleshooting
summary: What to check when agi or an item does not work
order: 50
---

Start with two commands. `agi doctor` checks your agents and what agi needs. `agi status` shows each installed file and whether it changed. Both are for looking and repair nothing. Only the first command after an update of agi may also write the installed items again: see [updates](../concepts/updates.md).

Then find what you see below.

## agi: command not found

The install script puts the program in `~/.local/bin`, and your terminal does not look there. Add the folder to your PATH with the line below, then sign in again. In zsh, the default on macOS, write `~/.zprofile` instead of `~/.profile`. On Windows the installer adds the folder, so a new terminal is enough.

```sh
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.profile
```

If `~/.local/bin/agi` does not exist, install agi again with the [quick start](../start/quick-start.md).

## Claude Code refuses steps with agi: not found

A [guard](../start/glossary.md#guard) cannot find agi, so it refuses the step to be safe. Fix the PATH as above, or install agi again. Then restart the session.

## A step is refused

That is a guard at work. See [guards](../concepts/guards.md).

## A skill or an action is missing

1. Restart the session. A running one keeps what it started with.
2. Run `agi catalog`. It shows for which agents and where the item is installed. In a project, it counts only there.
3. In Codex, type `$planning`, not `/planning`.
4. If you added another agent after the install, agi keeps to the agents it saved. Name all the ones you want, because an agent you leave out loses the item.

```sh
agi install commit --runtime claude --runtime opencode
```

## agi says that a command needs an item

For example, `agi run sprint next` needs the item `sprint`. The message names the install command. Some old names moved under `run`: `query` is now `agi run query`. The message says the new name.

## agi says that the repository is not connected to a plan repo

`agi run sprint`, `agi run claim`, `agi run inbox` and new PRDs work only with a [plan repo](../concepts/plan-repo.md). [Set one up](../concepts/plan-repo.md#set-it-up), or connect to the one of your team. If your team has one already, you may be on a branch without its settings file: update the branch.

## agi says unknown field or unknown value

A settings file was written for a newer agi. Update agi on this computer. See [updates](../concepts/updates.md#with-a-team).

## A line starts with warning

Your command still ran. The line says what agi left out or could not share, and mostly what to do. See [when agi warns you](../concepts/plan-repo.md#when-agi-warns-you) for a plan repo, and [plans](../concepts/plans.md#when-agi-warns-about-a-plan) for plans in your repository.

## The status shows drifted or missing

`drifted` means someone changed the file after the install, and `missing` means it is gone. `agi install --dry-run` shows what would be put back, and `agi install` does it.

A changed whole file is saved first in `~/.local/state/agent-config/backups`, and agi prints where. Keep your own rules outside the marker lines in `CLAUDE.md` or `AGENTS.md`.

## A problem after an update

Restart open sessions and run `agi install`. If the problem stays, `agi self-update --restore` goes back. See [updates](../concepts/updates.md).

## An uninstall kept a file

You changed the file, so agi left it and reports `kept-modified`. Keep it, or run the uninstall again with `--force`.

## Still stuck

Report it at [the issue page](https://github.com/elvisgastelum/agent-config/issues) with the output of `agi doctor` and `agi --version`. Read the output first, since it can show folder names.
