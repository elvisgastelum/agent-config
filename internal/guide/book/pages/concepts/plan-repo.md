---
title: Plan repo
summary: One git repository for the plans, specs and sprints of a whole team
order: 25
---

A [plan](../start/glossary.md#plan) in `.plans` belongs to one code repository. When a team has several, a ticket in one often waits for a ticket in another, and nobody sees it. A plan repo solves this: one git repository that holds the plans, the [PRDs](../start/glossary.md#prd) and the sprint pages for all of them.

There is no server to run. agi keeps a copy of the plan repo on each computer, fetches what is new and pushes what you changed. Nobody types a git command for it.

![Two people work in different code repositories, and agi keeps their copies of the plan repo the same](plan-repo.svg)

## When to use one

Use it when a team has several code repositories, or when you want `/prd` and `/sprint`, which write only there. For one repository, the mode `shared` of [track](../items/track.md) is simpler. Alone, you need neither.

## Before you start

- Every computer, and your automatic checks (CI), need agi v0.37.0 or newer. Older versions stop at the settings file that names a plan repo.
- You need git 2.34 or newer, and an `https` or `ssh` address that git reaches without asking for a password.
- Each person needs a short name, which agi writes beside their changes. If your git `user.name` is a full name with spaces, set a short name that fits it. For Ana Lopez that is `git config --global agi.actor ana-lopez`, or the part of the git email before the `@`. If your name has letters such as `é`, use that part of the email. With any other name, your teammates see `AUTHOR MISMATCH` beside your decisions.
- Whoever can read the plan repo reads all of it. Whoever can push to it can change every plan in it.

## Set it up

| Who | Does what |
|---|---|
| Everyone, on each computer | Runs `agi install track --tracking plan-repo` |
| One person, once | Makes an empty repository on the git server, without a README, and turns it into the plan repo |
| The same person | Forbids force pushes and deletion for its main branch, but lets the team push to it |
| One person, in each code repository | Connects it, then commits `.plans/settings.json` and merges that into the default branch |
| Everyone else, on each computer | Pulls a code repository and runs `agi run plan repo connect` in it, once, in a terminal of their own. Until then the plan commands of agi stop there |

These are the two commands of the one person. The second one runs in the folder of the code repository. `web` is the id of a [product](../start/glossary.md#product):

```sh
agi run plan repo create git@github.com:team/plans.git --product web
agi run plan repo connect git@github.com:team/plans.git --product web
```

Run them in a terminal of your own. The first time, agi asks if you trust the address, and it never asks an agent. [Set up the plan branch](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#set-up-the-plan-branch) shows the protection for GitHub, GitLab and Gitea.

## Bring what you have

```sh
agi run plan move --dry-run
agi run plan move
```

This copies the plans in `.plans` of the branch you are on, so go to the default branch and pull first. Let one person do it for each repository. agi leaves the old files as they are and writes over nothing in the plan repo.

From then on agi uses the copy in the plan repo, and warns as long as `.plans` has the same plan. When the whole team is connected, delete its folder from `.plans` and commit that.

PRDs and sprint pages from an older agi are in folders of their own. `agi run plan move --pages` copies them, for every product that agi knew on your computer, also one of another team. So read its `--dry-run` first. With `--product <id>` it copies only the PRDs of that product, and no sprint pages.

## A day with it

You work with the same commands and actions as before. This is new:

- **You claim a ticket before you start.** `/continue` does it for you, or you run `agi run claim <ticket>`. The first [claim](../start/glossary.md#claim) that reaches the plan repo wins.
- **Your agent reads the [inbox](../start/glossary.md#inbox).** It shows what your team changed: blockers, decisions and claims you lost. In Claude Code it comes by itself.
- **A ticket can name its code repository.** `/continue` then offers it only there.
- **A decision never changes.** A new one replaces it, and both stay readable.

To see who has which ticket, run `agi run claim`. Shortened output:

```output
ticket          state    who  plan                     title
--------------  -------  ---  -----------------------  -------------
1mb4kck6362vsz  claimed  ana  12-2026/bookings-export  Export button
1mb4kck6yc2304  claimed  ben  12-2026/bookings-export  Bookings file
```

`pending` in the second column means that the claim has not reached the plan repo and does not count yet. `stale` means that nothing came from its owner for 24 hours. Ask them first. Then `agi run claim <ticket> --take-over` makes the ticket yours, and `--release` gives your own claim up.

## When things travel

Most agi commands in a connected repository first fetch, and then push what changed. Nothing runs in between. So a change reaches your teammates with the next agi command that they or their agents run.

Without internet you go on as usual. agi says that it could not reach the plan repo, keeps your changes and sends them later.

In Claude Code, a `/planning` session pushes nothing. The next agi command after it does.

## When agi warns you

A line that starts with `warning:` tells you what was not shared, and why. Your command still ran.

| It says | What you do |
|---|---|
| It could not reach the plan repo | Nothing. A later command sends your changes. |
| A file was changed on this machine and in the plan repo | Two people changed the same lines of a text, or the same PRD or sprint page. Open the file it names, keep the right text and delete the three marker lines. |
| A file holds what looks like a secret | Take the value out of the file. Until then agi shares nothing of yours and takes nothing in. |
| A file is not one that agi shares, or it is a new page that nobody has added to git | You made it by hand. Move it out of the folder, run `agi run prd new` or `agi run sprint new`, and put your text into the new file. You need no git for it, also when the line names a git command. |
| A plan is in both places | agi uses the one in the plan repo. See [bring what you have](#bring-what-you-have). |

When a command itself holds what looks like a password or a key, agi refuses it and writes nothing. If it is no secret, put the text into a file and run `agi run plan repo allow-secret <file>` in your own terminal. An agent cannot allow it. agi knows only the forms of common keys, so never write a password in a plan.

If a real secret was pushed, first make it worthless where it was issued. Then follow [these steps](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#when-a-secret-was-pushed).

## What not to do

- **Do not run git in the copy of agi, and do not delete or move files there.** You may edit the text of a page. To remove something, use agi, for example `agi run prd remove <id>`. A PRD, a sprint page or a description that you delete by hand is deleted for your whole team with the next agi command.
- **Do not delete the folder `~/.local/share/agent-config/plan-repos` while you use agi.** Changes that were not pushed yet are only there. Before you remove agi, [look first](../start/changes.md#what-stays).

If the copy on one computer is broken, [make a new one](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#start-over-with-a-fresh-clone).

## Settings of the team

The file `plan-repo.json` in the plan repo holds the products, the kind of each git server, the length of a sprint and the oldest agi that may use it. Change it in a copy that you clone yourself, and push it. [The reference](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo-reference.md#settings-file) lists every key.

A plan that is used for months collects many small files. `agi run plan compact --plan <name>` folds them together, and the plan reads the same. `--dry-run` shows what it would do.
