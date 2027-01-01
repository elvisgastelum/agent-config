# Agent Config

`agi` gives the coding agent you already use a set of tried workflows: plan the work, build it ticket by ticket, commit cleanly, spend less on simple steps, and see what your team does. It works with **Claude Code, Codex, OpenCode and Pi**. One command adds a workflow, and one command takes it out again.

## Read the guide

**[elvisgastelum.github.io/agent-config](https://elvisgastelum.github.io/agent-config/)** is written for people who are new here. It is also [in Spanish](https://elvisgastelum.github.io/agent-config/es-MX/).

| You want to | Read |
| --- | --- |
| know whether agi is for you | [Why agi](https://elvisgastelum.github.io/agent-config/start/why.html) |
| try it in a few minutes | [Quick start](https://elvisgastelum.github.io/agent-config/start/quick-start.html) |
| see one idea become a merged pull request | [Zero to hero](https://elvisgastelum.github.io/agent-config/start/zero-to-hero.html) |
| find the workflow for your problem | [Choose a workflow](https://elvisgastelum.github.io/agent-config/start/choose.html) |
| look something up | [Items](https://elvisgastelum.github.io/agent-config/items/index.html), [commands](https://elvisgastelum.github.io/agent-config/commands/index.html), [glossary](https://elvisgastelum.github.io/agent-config/start/glossary.html) |

The same guide is in `agi` from v0.37.1 on: `agi guide --serve` opens it in your browser without internet, and `agi guide --epub` writes it for an e-reader. From v0.38.0 on, `--lang=es-MX` gives you both in Spanish.

## Goals

- **Keep what you decided.** Plans and tickets are files in your repository, so a fresh session goes on where the last one stopped.
- **Save the expensive model for thinking.** Cheaper helper agents read files and make the simple edits.
- **Hold the rules that matter.** In Claude Code, guards stop a step that breaks a rule. The other agents get the same rules as text.
- **One setup for every agent and teammate.** agi writes each workflow in the form your agent expects, for you or for one repository.
- **Always a way back.** You see every change before it is made, and an uninstall restores what agi replaced.
- **No framework.** Workflows are plain text files that your agent already knows how to read.

## How it works

```mermaid
flowchart TB
    subgraph install["agi install"]
        direction LR
        catalog["<b>Catalog</b><br/>the workflows"] --> plan["<b>Plan</b><br/>which files<br/>change"]
        plan -->|you agree| write["<b>Write</b><br/>with backups<br/>to undo it"]
    end

    subgraph agent["Your agent: Claude Code, Codex, OpenCode or Pi"]
        direction LR
        rules["<b>Skills, rules</b><br/>what to do,<br/>as text"] ~~~ helpers["<b>Helpers</b><br/>cheaper agents,<br/>simple steps"]
        helpers ~~~ guards["<b>Guards</b><br/>stop a step<br/>(Claude Code)"]
    end

    subgraph run["agi run"]
        direction LR
        check["<b>Checks</b><br/>is this step<br/>allowed?"] ~~~ work["<b>Plans</b><br/>read, claim,<br/>update tickets"]
        work ~~~ mcp["<b>MCP server</b><br/>news of<br/>the team"]
    end

    subgraph kept["Where the work is kept"]
        direction LR
        local["<b>.plans</b><br/>in your<br/>repository"] ~~~ repo["<b>Plan repo</b><br/>shared by<br/>a team"]
        repo ~~~ kaneo["<b>Kaneo</b><br/>a ticket<br/>board"]
    end

    install -->|writes the agent's own files| agent
    agent -->|calls agi while it works| run
    run <--> kept
```

1. **You install a workflow.** agi works out which files your agents need, shows you the list, and writes them after you agree.
2. **Your agent reads them** when a session starts, and calls `agi` while it works: to check a step, to read a plan, or to update a ticket.
3. **Your plans stay yours.** They are files in `.plans` that you commit. A team can keep them in one [plan repo](docs/plan-repo.md) instead, or track the work in [Kaneo](docs/kaneo.md).

agi is not a coding agent and needs no server or account of its own.

## What is in the catalog

| For | Items |
| --- | --- |
| Planning and building | [`planning`](https://elvisgastelum.github.io/agent-config/items/planning.html), [`brief`](https://elvisgastelum.github.io/agent-config/items/brief.html), [`continue`](https://elvisgastelum.github.io/agent-config/items/continue.html), [`design-source-of-truth`](https://elvisgastelum.github.io/agent-config/items/design-source-of-truth.html) |
| Lower cost and clean commits | [`model-ladder`](https://elvisgastelum.github.io/agent-config/items/model-ladder.html), [`commit`](https://elvisgastelum.github.io/agent-config/items/commit.html) |
| Teams | [`track`](https://elvisgastelum.github.io/agent-config/items/track.html), [`mcp-server`](https://elvisgastelum.github.io/agent-config/items/mcp-server.html), [`prd`](https://elvisgastelum.github.io/agent-config/items/prd.html), [`sprint`](https://elvisgastelum.github.io/agent-config/items/sprint.html) |
| Your agent and its tools | [`guide`](https://elvisgastelum.github.io/agent-config/items/guide.html), [`statusline`](https://elvisgastelum.github.io/agent-config/items/statusline.html), [`t3-code-integration`](https://elvisgastelum.github.io/agent-config/items/t3-code-integration.html), [`bypass-permissions`](https://elvisgastelum.github.io/agent-config/items/bypass-permissions.html), [`fix-claude-code-permissions`](https://elvisgastelum.github.io/agent-config/items/fix-claude-code-permissions.html) |

`agi catalog` lists them and shows where each one is installed.

## Install

Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh
```

Windows (PowerShell):

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1)))
```

Homebrew: `brew install --cask elvisgastelum/tap/agent-config`. For Scoop, pre-releases and a build from source, see [Install](docs/install.md).

Then:

```sh
agi                      # pick what to install from a menu
agi install model-ladder # or install one item directly
agi doctor               # check that your agents are ready
agi self-update          # later: update agi and what it installed
```

`agi self-update --restore` goes back to the version before. With Homebrew or Scoop, update with the package manager and then run `agi install`.

When a guard or `agi doctor` cannot find `agi`, it points here:

https://github.com/elvisgastelum/agent-config#install

<details>
<summary>Coming from an old version</summary>

- **v0.34.0 or older:** update to v0.35.0 before any later release. See [Update through v0.35.0](docs/upgrading.md#update-through-v0350).
- **The TypeScript CLI 0.26:** the install command above takes it over. See [Upgrading](docs/upgrading.md#from-the-typescript-cli).
- **Older than 0.26:** update TypeScript first, then install `agi`:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/v0.26.0/install.sh | AGENT_CONFIG_REF=v0.26.0 bash
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh
```

</details>

## Reference

The details, for when the guide is not enough:

- **Use:** [install](docs/install.md), [upgrading](docs/upgrading.md), [uninstalling items](docs/uninstall.md), [Windows](docs/windows.md), [settings and channels](docs/settings.md), [guide](docs/guide.md), [changelog](CHANGELOG.md)
- **Plans:** [plans](docs/plans.md), [querying a plan](docs/plan-query.md), [progress](docs/progress.md), guards for [planning](docs/planning-guard.md), [prd](docs/prd-guard.md) and [sprint](docs/sprint-guard.md)
- **Teams:** [plan repo](docs/plan-repo.md) ([moving in](docs/plan-repo-moving.md), [agents](docs/plan-repo-agents.md), [reference](docs/plan-repo-reference.md)), [Kaneo](docs/kaneo.md), [products](docs/products.md), [PRDs](docs/prd.md) ([check](docs/prd-check.md), [scan](docs/prd-scan.md), [template](docs/prd-template.md)), [sprints](docs/sprint.md)
- **Develop:** [build](docs/build.md), [CI](docs/ci.md), [release](docs/release.md), [verifying a release](docs/verify.md), [golden recorder](docs/golden.md), [differences from the TypeScript CLI](docs/intentional-differences.md)

## Contributing

`agi` is written in Go. The parts of the diagram are in these packages:

| Part | Packages in `internal/` |
| --- | --- |
| Commands and menu | `cli`, `tui` |
| Catalog | `catalog`, `items` |
| Plan and write | `app`, `ops`, `manifest` |
| `agi run` | `hookrun`, `planstore`, `planrepo`, `mcpserver`, `kaneo` |
| Guide | `guide` |

- The TypeScript CLI is the reference for every port, and goldens recorded from it are the parity test.
- Work is tracked in the Kaneo project RIG. Each ticket has a branch `RIG-<n>/<short-kebab-description>` from `origin/main` and is merged by pull request. A commit is one title line.
- Plans are committed as JSON under `.plans`; SQLite files never are.
- To reach Kaneo from an agent in a clone, run `cp .mcp.json.example .mcp.json`. Git ignores `.mcp.json`.
