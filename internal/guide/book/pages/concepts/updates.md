---
title: Updates
summary: New versions, release channels and how to go back
order: 40
---

An update has two halves: the program, and the texts it installed. A new version can bring better skills and [guards](../start/glossary.md#guard), so after an update agi writes the installed [items](../start/glossary.md#item) again. It does so for your user and in every repository where you installed some.

## Getting a new version

agi never looks for a new version by itself and shows no notice. You ask.

```sh
agi self-update --dry-run
agi self-update
```

The first command says if there is a new version and changes nothing. The second shows it, asks you, replaces the program and writes the items again. Then restart open sessions.

From v0.34.0 or older, [go through v0.35.0 first](https://github.com/elvisgastelum/agent-config/blob/main/docs/upgrading.md#update-through-v0350). If you skipped that and guards refuse everything, run `agi install` and restart open sessions.

If you installed with Homebrew or Scoop, update with that tool and then run `agi install`.

With Homebrew:

```sh
brew upgrade --cask elvisgastelum/tap/agent-config
agi install
```

With Scoop:

```sh
scoop update agent-config
agi install
```

## What agi does by itself

At the start of most commands, such as `agi status`, agi checks if the program is newer than the installed files. If so, it writes them again and says so:

```output
agent-config: re-applied the configuration for 0.36.0 after an upgrade: user scope
```

A whole file you changed goes to the backups first. In a repository connected to a [plan repo](../concepts/plan-repo.md), agi also fetches and shares the plans of the team. Nothing runs in the background.

In a repository, the new files show up as changes in git. Let your teammates update agi first, then commit them.

## With a team

An older agi stops at a settings file or a plan that uses something it does not know. So update every computer, and your automatic checks (CI), before the team starts to use something new. A [plan repo](../concepts/plan-repo.md) is an example: it needs v0.37.0 everywhere.

You can write down the oldest version that fits, for example `"minAgiVersion": "0.37.0"` in `.plans/settings.json` of a repository. `agi doctor` then warns on a computer that is older. The file `plan-repo.json` of a plan repo has the same setting, and there an older agi refuses to work until it is updated. Nothing is lost: changes that wait on that computer go out after the update.

## Channels

A [channel](../start/glossary.md#channel) decides which versions you get.

| Channel | What you get |
|---|---|
| `stable` | Finished versions. This is the default. |
| `development` | Test versions of what comes next, before it is in stable |
| `experimental` | Test versions for trying out new things |

The two test channels can have items that stable does not have yet.

To switch, run `agi self-update --channel development`. Later updates follow that channel. `agi self-update --stable` takes you back to stable. If your version is newer than the newest stable one, you keep it until a newer stable one comes out.

Homebrew and Scoop have only stable.

## Going back

Every update first saves one restore point: the program, your settings and the items. Going back needs no download. It also undoes settings you changed since then.

```sh
agi self-update --restore --dry-run
agi self-update --restore
```

The first command only shows what would happen. There is only one restore point, so a second restore brings back the newer version. This does not work with Homebrew or Scoop.
