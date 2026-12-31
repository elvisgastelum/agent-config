# Agent Config - proven workflows for your AI coding agents

`agi` is a command-line tool that installs a catalog of tested, opinionated workflows into your AI coding agents: **Claude Code, OpenCode, Codex and Pi**. One command sets up the skills, sub-agents, slash commands, guard hooks and instructions that make an agent work the way you want, and one command takes them back out.

**New here? Read the guide first.** It says why you would use agi, takes one idea from the first note to a merged pull request, and has a page for every workflow, item and command:

- `agi guide --serve` opens it in your browser, on your computer only and without internet.
- `agi guide --epub` writes it as a file for an e-reader.
- https://elvisgastelum.github.io/agent-config/ has it online.

All three need agi v0.37.1 or newer; the website shows the latest stable release.

## What problem it solves

A coding agent is only as good as the setup around it. Without one, every session burns the most expensive model on reading files, commit messages drift, tickets get half-planned, and each teammate configures their agent differently.

Agent Config keeps that setup in one place:

- **Opinionated, not blank.** Each catalog item is a workflow that has been tried and tuned, not a template to fill in.
- **Instructions, not a framework.** There is no runtime or SDK to adopt. An item is plain text your agent already knows how to follow (skills, agent definitions, instruction blocks) plus small guard hooks that enforce the rules that must not be skipped.
- **One setup, four runtimes.** The same item is rendered for each runtime you use.
- **Reversible and inspectable.** `agi install --dry-run` shows the plan before it writes, `agi status` shows what changed since, and `agi uninstall` restores what it replaced.

## The catalog

| Item | What it gives your agent |
| --- | --- |
| `model-ladder` | Sends reads and edits to the cheapest capable model (fast → balanced → deep) so the expensive session keeps the reasoning. Ladder agents, a skill, instructions and a read guard. |
| `commit` | Title-only commits with no AI attribution, drafted by a cheap agent, plus a commit guard. |
| `planning` | `/planning` interviews you about a project, epic, feature or fix, finds gaps and red flags, and keeps the plan as JSON under `.plans`. |
| `brief` | `/brief` checks what an epic or ticket is missing and writes a brief a fresh session can run. |
| `continue` | `/continue` works the next ticket (or several in parallel worktrees) end to end, handing reads, edits and commit titles to cheap agents. |
| `t3-code-integration` | Routes agents, background work, worktrees and questions through the T3 Code MCP tools when a session runs inside T3 Code. Does nothing outside it. |
| `design-source-of-truth` | Makes your designs (Figma or FigCraft) the source of truth for planning, briefs and continues: every requirement traces to a design node. Designs are only read. |
| `prd` | `/prd` interviews you about what a partner asked for and writes the PRD into the plan repo of your team, which agi shares, with a guard that limits its writes. Ready PRDs feed `/planning`. |
| `sprint` | `/sprint` plans a sprint from the ready PRDs, reports its progress from the tickets of the plan repo and closes it with its velocity, in pages that agi shares, with a guard that limits its writes. |
| `track` | Sets [where progress is tracked](docs/settings.md#the-track-progress-item): solo, shared in the repository, the [plan repo](docs/plan-repo.md) of a team, or [Kaneo](docs/kaneo.md#the-kaneo-mode). Always-on rules for that mode; for a plan repo also hooks that show Claude Code what the team changed, and the MCP server; for Kaneo a skill, the `kaneo` MCP server and a cheap agent that saves tickets. |
| `mcp-server` | Shows your agent what the team changed in the [plan repo](docs/plan-repo-agents.md#the-mcp-server) and which tickets are free, and lets it claim tickets and record progress, decisions and blockers for the team, through a local MCP server. The item approves no tool that writes in advance. Does nothing in a repository without a plan repo. |
| `guide` | The skill `agi` and a short always-on block, so your agent knows agi's commands, items and workflows. The same text as `agi guide`. See [Guide](docs/guide.md). |

`agi catalog` lists them and where each one is installed. Items install for your user, or into one repository with `--project <dir>` so a team shares them.

Beyond the catalog, `agi` also manages **plans**: JSON plans in `.plans` that are committed with the code, queried with `agi run query`, tracked in a TUI with `agi run plan`, and linked to Kaneo, git or local progress. See [Plans](docs/plans.md). A team with several repositories can keep them all in one [plan repo](docs/plan-repo.md).

`agi run` lists the commands of your installed items, and `agi run <command>` runs one.

`/prd` keeps the PRDs in the [plan repo](docs/plan-repo.md#prds) of your team, whose settings list the products. `/sprint` keeps its [sprint pages](docs/sprint.md) there too. See [Products and company](docs/products.md).

## Quick start

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh
agi guide --serve        # read the guide in your browser (v0.37.1 or newer)
agi                      # open the TUI and pick what to install
agi install model-ladder # or install one item directly
agi doctor               # check runtimes and prerequisites
```

On Windows, use `install.ps1` (below). Every command is listed in `agi --help`.

## Install

### Linux and macOS

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh
```

`agi doctor` prints this line and the link below. The script installs the newest stable release. `--channel development` (or `--pre`) follows the development releases and `--channel experimental` the experimental ones.

https://github.com/elvisgastelum/agent-config#install

### Windows

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1)))
```

Pass `-Channel development` (or `-Pre`) or `-Channel experimental` to follow pre-releases.

### Homebrew, Scoop and source

Homebrew (macOS) and Scoop (Windows) get stable releases only. To build from source you need Go (the version in `go.mod`), `git` and `make`:

```sh
git clone https://github.com/elvisgastelum/agent-config
cd agent-config
git checkout <tag or main>
make install
```

The version comes from the git tag, so a clone needs its tags (`git fetch --tags`). The [Install](docs/install.md) page has the platform matrix and every channel, [Build](docs/build.md) the build details, and [Release](docs/release.md) the release flow.

## Updating

```sh
agi self-update             # newest release of your channel; re-applies the installed items
agi self-update --restore   # undo the last update or switch, without a download
```

`--channel stable|development|experimental` switches the channel, `--line` the release line, and `--branch <name>` builds an unsigned `agi` from a git branch. The Channel tab of the app's Configuration screen does the same. With Homebrew or Scoop, upgrade with the package manager, then run `agi install`. See [Receipt](docs/install.md#receipt), [Restore point](docs/install.md#restore-point) and [Branch builds](docs/install.md#branch-builds).

From v0.34.0 or older, update to v0.35.0 before any later release: see [Update through v0.35.0](docs/upgrading.md#update-through-v0350).

## Upgrading from the TypeScript CLI

This project began as a TypeScript CLI. `agi` is its Go rewrite and reads the same catalog. Run the install command above once per machine: it installs `agi` and, when it finds a TypeScript 0.26 install, runs `agi finish-upgrade --yes` itself.

`agi` refuses a layout older than 0.26. Update TypeScript first, then run the Go installer:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/v0.26.0/install.sh | AGENT_CONFIG_REF=v0.26.0 bash
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh
```

This is a breaking change: 0.26 cannot read the rewritten records, so teammates upgrade `agi` before re-applying a repository, because project hooks call `agi`. See [Upgrading](docs/upgrading.md).

## Docs

- [Install](docs/install.md), [Upgrading](docs/upgrading.md), [Uninstalling items](docs/uninstall.md), [Windows](docs/windows.md)
- [Guide](docs/guide.md): `agi guide` for agents and for people, its item, and how to add a page
- [Plans](docs/plans.md), [Querying a plan](docs/plan-query.md), [Settings and channels](docs/settings.md), [Plan progress](docs/progress.md)
- [Plan repo](docs/plan-repo.md): set one up for a team ([moving into it](docs/plan-repo-moving.md), [agents](docs/plan-repo-agents.md), [reference](docs/plan-repo-reference.md))
- [Kaneo](docs/kaneo.md)
- [Products and company](docs/products.md), [PRDs](docs/prd.md) ([check](docs/prd-check.md), [scan](docs/prd-scan.md), [template](docs/prd-template.md)), [Sprints](docs/sprint.md)
- Guards: [planning](docs/planning-guard.md), [prd](docs/prd-guard.md), [sprint](docs/sprint-guard.md)
- [Build](docs/build.md), [CI](docs/ci.md), [Release](docs/release.md), [Verifying a release](docs/verify.md)
- [Golden recorder](docs/golden.md), [Intentional differences](docs/intentional-differences.md)
- [Changelog](CHANGELOG.md)

## Contributing

The Go module path is `github.com/elvisgastelum/agent-config`. The TypeScript CLI is the reference for every port, and goldens recorded from it are the parity test. Work is tracked in the Kaneo project RIG: each ticket branch is `RIG-<n>/<short-kebab-description>` from `origin/main`, merged by PR into `main`, and commits are one title line. Plans live as JSON under `.plans`; SQLite files are never committed. To reach Kaneo from an agent in a clone, run `cp .mcp.json.example .mcp.json` (`.mcp.json` is ignored by git).

The Go rewrite was developed in the temporary repository elvisgastelum/agent-config-binary and merged here at the cutover (RIG-76); that repository is archived.
