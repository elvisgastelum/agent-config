# Changelog

Notable changes to the Go `agi` CLI; this file records milestones. The GitHub
release notes for a tag are that tag's section below, passed to GoReleaser by
the release workflow.

## v0.41.0

agi now makes your short name from a full git `user.name`, so a plan repo no longer asks you to set one.

### Your name in a plan repo

- A full name is converted to a handle: `Ana M. López` is recorded as `ana-m-lopez`. A name that already is a handle stays as it is. A full name in `git config agi.actor` is converted the same way.
- The `AUTHOR MISMATCH` check accepts the converted form of a commit author's name.
- An email address is still never recorded, and a name with letters that are not Latin still needs `git config --global agi.actor <handle>`.

### After the update

There is nothing to do. Have your whole team update: agi v0.40.0 and older shows `AUTHOR MISMATCH` beside records of people whose names have accents or apostrophes.

## v0.40.0

This release redesigns the guide for people, on the website and in `agi guide --serve`, in English and Spanish. Nothing else in `agi` changes, and there is nothing to do after the update.

### The guide

- A new homepage: what agi does, the install commands as tabs, the features, how it works and the sections of the guide.
- Guide pages have an "On this page" list, links on the headings, a reading progress bar and a highlight on the current heading.
- Search forgives typos, jumps to a heading and groups its results by section.
- A new top bar, phone menu and footer, with a dark style first and a light one. The fonts, Inter and JetBrains Mono, come with the guide, and their licenses are in the release archives.
- The EPUB does not change.

## v0.39.0

This release removes Gentle AI from agi. agi no longer installs, configures, checks or recommends it, and the first run after the update undoes what older versions wrote for it. agi does not uninstall Gentle AI itself.

### Upgrade notes

- **`review-models` is gone.** The part of the model ladder that set the models of Gentle AI's review agents, and its `reviewTiers` key in `config.json`, are removed. The first run of v0.39.0 restores the values that older versions wrote for Claude, OpenCode and Pi, also for a runtime that is no longer on your ladder. A value that you changed afterwards stays as you left it. The two names are then dropped from `config.json`; when that file cannot be written, they stay until agi can save it.
- **`--review` now fails.** `agi install --review` and `agi install --component=review-models` exit with status 2 and say that the option or the component was removed. Take them out of your scripts.
- **`gentle-pi` no longer counts as a Pi subagent extension.** `agi doctor` no longer counts that name in Pi's `settings.json`. It still passes when another `subagent` package is listed there or `subagents.json` exists, and otherwise asks you to install a subagent extension, which Pi needs to call the ladder agents.
- `agi doctor` has no `gentle-ai` line, and its JSON no longer has that check.

The ladder's own reviewer agents and `agi run delegate review` work as before.

## v0.38.0

This release gives the tickets, decisions and findings of a new plan short ids that you can say and search for, and brings the guide in Spanish. The plans that you have stay as they are, and v0.37.1 and v0.38.0 work side by side on them.

### Readable ids in plans

**Update `agi` on every machine before you make a new plan that others work on.** v0.37.1 and older cannot read a plan with the new ids: they change none of its records, and stop with `"prefix" is not a column of plan` or `needs agi 0.38.0 or newer`. A new plan repo lets in only v0.38.0 and newer. In one that you have, `agi run plan new` prints a hint until you raise `minAgiVersion`.

- Tickets, epics, decisions, facts and findings of a new plan have ids that you can read, say and search for, such as `RAG-7K2MX`: three letters of the plan and five random characters. The letters come from the name of the plan, or from `agi run plan new <kind> <name> "<request>" --prefix RAG`, and no other plan of the repository or of its plan repo has them. Plans that exist keep their ids, and their files do not change. See [Record ids](https://github.com/elvisgastelum/agent-config/blob/main/docs/plans.md#record-ids).
- `agi run find <id>` shows what an id is, which plan has it and its file. It looks in every plan of `.plans` and of the plan repo, also for the old ids and for the numbers of a tracker, and only reads, so `/planning`, `/prd` and `/sprint` can use it. `--json` prints it for programs. See [agi run find](https://github.com/elvisgastelum/agent-config/blob/main/docs/plans.md#agi-run-find-id---project-dir---json).
- In a new plan agi makes every id, and refuses one that an `INSERT` gives: end the insert with `RETURNING id` to read it. The ids of its decisions, facts and findings are text now, so they need quotes in SQL. Their order is in the new column `created_at`, and `ORDER BY rowid` lists them in it.
- `agi run claim` and the tools of the MCP server take the id of a ticket, an epic or a decision in any letter case.

### The guide

- The guide for people is now also in Spanish: every page, question and diagram, and the pages of the commands. `agi guide --serve --lang=es-MX` opens it, `agi guide --epub --lang=es-MX` writes it as `agi-guide.es-MX.epub`, and on the website a button on each page leads to the same page in the other language. English stays the default, and the addresses of the English pages stay the same. The guide for agents and the messages of `agi` are in English only. See [The guide for people](https://github.com/elvisgastelum/agent-config/blob/main/docs/guide.md#the-guide-for-people).
- The EPUB is now called "The Agent Config Guide" and reads like a book: it opens with its cover, which e-readers also show on the shelf, then an introduction and the contents. The file is still `agi-guide.epub`.

## v0.37.1

This release fixes three bugs and brings a guide to agi, for people and for agents. Plans and `.plans` settings stay as they are, so v0.37.0 and v0.37.1 work side by side in a team.

**On v0.37.0 and want to go back to v0.36.0? Do it before this update,** because the update replaces the restore point. The steps are in [Upgrading](https://github.com/elvisgastelum/agent-config/blob/main/docs/upgrading.md#from-the-kaneo-item).

### Fixes

- `agi self-update --restore` to v0.36.0 or older now also removes what `track` installed since. Before, the inbox hooks of the tracking `plan-repo` stayed, and the older `agi`, which does not know them, blocked every prompt in Claude Code. This works when you update from such a version straight to v0.37.1.
- `agi install a b` and `agi uninstall a b` now stop with an error and change nothing. Before, they took the first item and dropped the others without a word. Run the command once for each item.
- `agi install`, `agi uninstall`, `agi finish-upgrade` and Reset ladder choices stop when `config.json` is not valid JSON. Before, they saved the defaults over it, and the list of installed items was lost.

### The guide

- agi now has a guide for people. `agi guide --serve` opens it in your browser, on your computer only and without internet, and `agi guide --epub` writes it as `agi-guide.epub` for an e-reader (`--epub=<file>` names the file). It has a quick start, one idea taken from the first note to a merged pull request, a page for every workflow, item and command, and questions to check what you understood. From this release on it is also at https://elvisgastelum.github.io/agent-config/. See [The guide for people](https://github.com/elvisgastelum/agent-config/blob/main/docs/guide.md#the-guide-for-people).
- `agi guide` explains agi to coding agents: an overview, and one page for each workflow, concept, command and item, such as `agi guide delegation`. It only reads, and the guards of `/planning`, `/prd` and `/sprint` let it pass. A usage error of `agi` now ends with the page to read. See [agi guide](https://github.com/elvisgastelum/agent-config/blob/main/docs/guide.md).
- **Your next install or update adds the new item `guide`.** An install for your user, and an update of `agi` when you have items installed for your user, also write the skill `agi` and a short block in the instructions file (`CLAUDE.md` or `AGENTS.md`) of the agents they are for, so that they look up an `agi` command before they use one they do not know. The command says so once. `agi uninstall guide` takes it out, and agi remembers: no later install or update adds it to those agents again. When all your items are in repositories, an update does not add it, but a plain `agi install` does, for the agents it finds. See [When it comes on its own](https://github.com/elvisgastelum/agent-config/blob/main/docs/guide.md#when-it-comes-on-its-own).

## v0.37.0

This release lets a team track its work across repositories. The plans, PRDs and sprint pages live in one git repository, the plan repo, which every `agi` command keeps in sync: nobody pulls or pushes by hand. Agents claim tickets, and see what blocks them and what the team decided. Start with [The plan repo](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md).

The plan repo is off until you set one up: your plans stay in `.plans` and work as before. These change with the update itself: `/prd` needs a plan repo to write and `/sprint` needs one for everything; `agi run products add`, `set` and `remove` and `agi run company set` are gone; and an installed `kaneo` item moves to the new item `track`. The upgrade notes at the end say what to do.

**Update `agi` on every machine and in CI before you use any of these.** v0.36.0 and older refuse them:

- the tracking `plan-repo` in a settings file,
- `planRepo` in the committed `.plans/settings.json`,
- a plan whose tickets or decisions use the new fields.

### The plan repo

- A repository can name its team's plan repo and its product there with `planRepo` in the committed `.plans/settings.json`, and a plan repo has its own settings file, `plan-repo.json`. `agi run query`, `agi run plan` and the plan screens then use the plans in agi's clone of the plan repo together with those in `.plans`, and stop with a message on a machine without that clone. `agi` v0.36.0 and older do not know the key: `agi run plan new`, `agi run plan progress` and the Repository tab fail there with `planRepo: unknown field`, and `agi doctor` of v0.36.0 warns with the same text. Update every machine before you commit it. See [Plan repo](https://github.com/elvisgastelum/agent-config/blob/main/docs/settings.md#plan-repo).
- `agi run plan repo create <remote> --product <id>` turns an empty git repository into the plan repo of a team, and `agi run plan repo connect <remote> --product <id>` names it in the `.plans/settings.json` of a code repository, which you commit. On another machine, `agi run plan repo connect` alone makes the clone. A new remote is confirmed once per machine by a person in a terminal, never by an agent. See [Start](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#start).
- Every `agi` command in a repository connected to a plan repo now syncs it: it fetches before the command, and commits and pushes after it, with no git step by hand. Offline changes wait on the machine. A body that two people changed in the same lines, or a page that both changed, is named and keeps both texts until a person settles it. A planning session never pushes. `AGENT_CONFIG_SYNC_SECONDS` sets how long a command waits for the remote. See [Sync](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#sync).
- `agi run claim <ticket>` claims a ticket of the plan repo for your session. The first claim that is pushed wins: the command says after its push whether the ticket is yours, exits 1 when somebody was faster, and calls a claim that could not be pushed yet `pending`. `--release` gives a claim up, `--take-over` takes one whose session was not seen for 24 hours, and without a ticket the command lists the claims. See [Claiming a ticket](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#claiming-a-ticket).
- `agi` scans every change to a plan repo for secrets before it commits or pushes it, and refuses a write that holds one. The message names the file, the line and the kind of secret, never the value. A person can allow a text that is none with `agi run plan repo allow-secret <file>`. The docs say how to remove and rotate a secret that was pushed. See [Secrets](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#secrets).
- When a file was deleted by hand in agi's clone of the plan repo, a `warning:` line names it, what agi did with it and the `agi` command that removes such a thing on every machine. See [Removing things](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#removing-things).
- `agi run plan compact` folds the events of a plan of the plan repo into a snapshot, and deletes the files of events that were folded longer ago than `eventRetentionDays` (30 days by default). The plan reads the same before and after, also when two people compact at once or a change arrives late from a machine that was offline. Only this command starts a compaction, and `--dry-run` shows what it would do. See [Compacting a plan](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#compacting-a-plan).
- A plan repo says in `minAgiVersion` which version it needs. An older `agi` refuses to read or write its plans and names the version and the command that installs it; what was not pushed yet stays on the machine and goes out after the update. See [Which agi may use it](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo-reference.md#which-agi-may-use-it).

### Tracking and agents

- The new item `track` (Track progress) sets where progress is tracked with one setting: `agi install track --tracking solo`, `shared`, `plan-repo` or `kaneo`. It is the `tracking` that the Configuration screen shows, whose four presets are now these modes. The item installs always-on rules, for `plan-repo` also the inbox hooks of Claude Code and the MCP server, and for `kaneo` what the `kaneo` item installed; in a repository without a plan repo it names the commands that create or connect one. `agi` v0.36.0 and older refuse the new value `plan-repo` in a settings file: update every machine first. See [The Track progress item](https://github.com/elvisgastelum/agent-config/blob/main/docs/settings.md#the-track-progress-item).
- The item `kaneo` is now the mode `kaneo` of the item `track`: `agi install track --tracking kaneo --url <url>`. An installed `kaneo` item moves over with the update and keeps its skill, agent, rules and MCP server; `agi catalog` and `agi status` name `track` instead. When you had saved no tracking, `kaneo` becomes the tracking of your user, also for new plans. When you had saved another one, nothing changes until you choose, and `agi` prints the two commands. `agi install kaneo` and `agi uninstall kaneo` still work. See [From the kaneo item](https://github.com/elvisgastelum/agent-config/blob/main/docs/upgrading.md#from-the-kaneo-item).
- `agi run inbox` shows an agent session, once each, what its team changed in the plan repo: blockers in other repositories, decisions that cover its repository, and claims that it lost or that somebody took over. Text of teammates is quoted, cut and labelled with its author, and a record whose author is not the author of its git commit is flagged. See [The inbox](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo-agents.md#the-inbox).
- `inboxMode` in your `config.json` says when hooks show a Claude Code session its inbox: with each prompt (`deltas`, the default), at its start, at checkpoints or never. The item `track` installs these hooks, and the Global tab of the Configuration screen shows and saves the mode. The hook shim is rewritten by the next `agi install`. See [The inbox in Claude Code](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo-agents.md#the-inbox-in-claude-code).
- The new item `mcp-server` lets an agent work on the plan repo through an MCP server that runs on your machine over stdio, in Claude Code, OpenCode, Codex and Pi. Its tool `inbox` shows what the team changed, and `next` the tickets of this repository that are free to start. Four more tools write, for the whole team: `claim` a ticket, set its `progress`, `decide` and `block`. Each answer says whether the change was pushed, the item approves none of them in advance, and the guards of `/planning`, `/prd` and `/sprint` deny them. The server opens no port. See [The MCP server](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo-agents.md#the-mcp-server).
- `/continue`, `/brief` and `/planning` work with a plan repo: they read the inbox, claim a ticket before they start on it, and leave fetching and pushing to `agi`. The items `track`, in the mode `plan-repo`, and `mcp-server` add these rules to the actions of the same scope. `/continue` and `/brief` now offer only tickets of the current repository and those without a `repo`, in every tracking mode. See [What the actions do in a plan repo](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo-agents.md#what-the-actions-do-in-a-plan-repo).

### PRDs, sprints and products

- `/prd` now writes PRDs into the plan repo of your team, in `prds/<product>/<slug>.md`, and every `agi` command shares them: no per-product PRD repository, no commit or push by hand. `agi run prd new` makes a PRD and `agi run prd remove` removes one. When two people take one id, the PRD pushed later gets the next number. A repository must be connected to a plan repo for `/prd` to write; elsewhere the PRDs of `products.json` stay readable and untouched. See [PRDs](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#prds).
- `/sprint` now works on the plan repo of your team: the sprint pages and the roadmap are in `sprints/` there, and every `agi` command shares them, with no commit or push by hand. `agi run sprint` has new commands, `new`, `roadmap`, `backlog`, `take`, `drop` and `remove`, and `next` also prints the first and last day, from `sprintDays` of `plan-repo.json` (14 by default). `agi run sprint tally [<label>]` adds up the tickets of the plan repo: it no longer reads JSON on stdin or a tracker, and the Kaneo section of the action is gone. In a repository that is not connected to a plan repo, `agi run sprint` exits 2: the pages of the old company folder stay as they are until `agi run plan move --pages` copies them. See [The sprint commands](https://github.com/elvisgastelum/agent-config/blob/main/docs/sprint.md).
- `agi run products add`, `set` and `remove` and `agi run company set` are gone, and agi no longer writes `products.json`. Products are set in `plan-repo.json` of the plan repo. See [Products](https://github.com/elvisgastelum/agent-config/blob/main/docs/products.md).

### Moving what you have

- `agi run plan move` copies the plans in `.plans` of a repository into its plan repo, with their progress and history. `--dry-run` shows what it would do, and a second run copies nothing twice. `.plans` stays as it is, a plan that the plan repo has already is never written over, and a secret stops the whole move. See [Moving existing plans](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo-moving.md#moving-existing-plans).
- `agi run plan move --pages` copies the products, PRDs and sprint pages that the old `products.json` lists into the plan repo. The old folders stay as they are, nothing in the plan repo is written over, two PRDs with one id are reported and not copied, and a secret stops the whole move. `--dry-run` shows what it would do, and `--product <id>` moves one product. See [Moving old PRDs and sprint pages](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo-moving.md#moving-old-prds-and-sprint-pages).

### Plans

- A ticket of a plan can have a repo, an assignee, points, a due date and a sprint, and a decision a scope and the older decision it supersedes. Set them with `agi run query`. A plan that uses none of them stays as it was. `agi` v0.36.0 and older refuse a plan that uses one: update every machine first. See [Optional fields](https://github.com/elvisgastelum/agent-config/blob/main/docs/plans.md#optional-fields).
- The plan, an epic and a ticket can have a description in Markdown: a `.md` file beside the record, which git merges line by line. Write the file, or set the column `body` with `agi run query`. A body with a merge conflict is named in a `warning:` line and never written over, and the rest of the plan works. `agi` v0.36.0 and older ignore the files, and refuse a `plan.sqlite` they share with a newer `agi` while it holds a body. See [Bodies](https://github.com/elvisgastelum/agent-config/blob/main/docs/plans.md#bodies).
- `agi` reads plan events for every field that can change and for deleted records. It writes them only for plans in a plan repo.
- `agi` reads who made a plan event or a decision, from which repo and in which agent session, and ignores event keys it does not know instead of refusing the plan. It writes them only for plans in a plan repo. See [Who made a change](https://github.com/elvisgastelum/agent-config/blob/main/docs/plans.md#who-made-a-change).
- A JSON plan no longer fails to load when a record names one that is not there, for example a block on a ticket that another branch deleted. The reference is left out until the record is back, and its file stays. `agi run query` and `agi run plan import`, `export` and `progress` name what is left out in a `warning:` line on stderr, and the plan page shows how many there are. See [Dangling references](https://github.com/elvisgastelum/agent-config/blob/main/docs/plans.md#dangling-references).

### Pull requests

- `agi run plan progress` with git tracking no longer needs the GitHub CLI. When `gh` is not installed, not signed in or does not know the host of `origin`, it exits 0 instead of 1: the status comes from the branches on origin and a `warning:` line on stderr says that the pull request state is missing. A merged ticket does not show as `done` then. See [Which provider](https://github.com/elvisgastelum/agent-config/blob/main/docs/progress.md#which-provider).
- `agi run plan progress` can read merge requests from GitLab with `glab`, for a host that the plan repo lists as `gitlab`. See [Which provider](https://github.com/elvisgastelum/agent-config/blob/main/docs/progress.md#which-provider).
- `agi` can read the pull requests of a Gitea repository with `tea` 0.12.0 or newer, for a host that the plan repo lists as `gitea`. See [Which provider](https://github.com/elvisgastelum/agent-config/blob/main/docs/progress.md#which-provider).

### Fixes

- The errors of `agi run plan progress` no longer show the user, password or token of a remote URL.
- `agi run plan publish` also refuses GitLab tokens, Slack webhook URLs and PGP private keys.
- When a new version of `agi` gives a Claude Code hook another matcher, the installed entry is replaced. Before, the old entry stayed beside the new one and the hook ran twice.

### Upgrade notes

- Check `agi --version` on every machine, then:
  - v0.35.0 or v0.36.0: run `agi self-update`, and restart the running agent sessions.
  - v0.34.0 or older: go through v0.35.0 first, as [Update through v0.35.0](https://github.com/elvisgastelum/agent-config/blob/main/docs/upgrading.md#update-through-v0350) says.
  - A version with `-gueyp`: stay on its line with `agi self-update`. That line has no plan repo yet, so do not connect a repository that people on it share.
  - Homebrew or Scoop: run `agi install` right after `brew upgrade` or `scoop update`.
- **With the `kaneo` item installed**, the update moves it to the mode `kaneo` of `track`. If you had saved no tracking, Kaneo becomes yours: new plans get Kaneo as their tracker, and `agi run plan progress` then needs `kaneo.url`, `kaneo.project` and a token. To go back to tracking in the repository, run `agi install track --tracking solo`, which also takes the Kaneo parts out. See [From the kaneo item](https://github.com/elvisgastelum/agent-config/blob/main/docs/upgrading.md#from-the-kaneo-item).
- **With `/prd` or `/sprint` in use**, set up a plan repo and copy your pages into it. [Start](https://github.com/elvisgastelum/agent-config/blob/main/docs/plan-repo.md#start) explains each step:
  1. `agi install track --tracking plan-repo`, on each machine.
  2. `agi run plan repo create <remote> --product <id>` with an empty git repository, once per team, in a terminal of your own.
  3. `agi run plan repo connect <remote> --product <id>` in each code repository, and commit the `.plans/settings.json` that it writes.
  4. `agi run plan move --pages --dry-run`, then `agi run plan move --pages`. The old folders and `products.json` stay as they are.
- **With items installed in a repository** (`--project`), the update rewrites their files there, and the new `/prd` and `/sprint` texts use commands that v0.36.0 does not have. Update the whole team first, then commit those files.

## v0.36.0

This release moves the commands that belong to catalog items under `agi run`, so `agi --help` lists only the commands that manage `agi` itself. The old names stop working, also in installed hooks and in the status line.

**Update to v0.35.0 first, on every machine.** Its `agi self-update` has this version rewrite the hooks and the status line in the same step. An older version that jumps straight here leaves the old names in place, and Claude Code then blocks guarded tool calls until you run `agi install`. With Homebrew or Scoop, run `agi install` right after the upgrade. See the upgrade notes below.

### Old and new names

| Old command | New command |
| --- | --- |
| `agi plan` | `agi run plan` |
| `agi query` | `agi run query` |
| `agi products` | `agi run products` |
| `agi company` | `agi run company` |
| `agi prd` | `agi run prd` |
| `agi sprint` | `agi run sprint` |
| `agi delegate` | `agi run delegate` |
| `agi fix-claude-code` | `agi run fix-claude-code` |
| `agi hook` | `agi run hook` |
| `agi statusline` | `agi run statusline` |

There are no aliases. An old name exits 2 and prints the new command and the item to install.

### Changes

Commands

- `agi run` lists the commands of the installed items and runs one, such as `agi run plan progress`. `agi run <command> --help` shows that command's help. `agi --help` lists `finish-upgrade` too.
- A command under `agi run` needs one of its items installed, for you or in the project, and the refusal names the item. `agi run hook` and `agi run statusline`, which your agent's settings run, are never refused. The table in [Commands under agi run](https://github.com/elvisgastelum/agent-config/blob/main/docs/upgrading.md#commands-under-agi-run) lists the items.
- Every message, skill and agent text names the new commands. The design skill also says how to find the design root during `/planning`, whose guard refuses `agi config`.
- `agi doctor` reports a hook or status line entry with an old name and the command that rewrites it. The old `agi hook` and `agi statusline` also say to run `agi install`.
- The planning, `/prd` and `/sprint` guards allow the `agi run` names of the commands they allowed before, such as `agi run plan new` and `agi run query`, and their messages name them. `agi catalog` no longer re-applies your items on the first start after an upgrade, so it changes no file; its text also lists an installed item that your channel hides, with the command that uninstalls it.
- **To fix another Mac over ssh, update `agi` there first**: `agi run fix-claude-code remote <host>` stops and says so when that Mac has no `agi run`, or lacks the item `fix-claude-code-permissions`. A Mac with an older `agi`, or the TypeScript version, can no longer fix one with this version.
- The `--figma-*` flags, deprecated since v0.34.0, are gone; use `--design-*`. The error for an old flag names the new one. A saved Figma item still becomes the design item.

Minimum version and lines

- A repository can set `minAgiVersion` in its committed `.plans/settings.json`, and `agi doctor` warns when the running `agi` is older, with the command that updates it. See [Minimum agi version](https://github.com/elvisgastelum/agent-config/blob/main/docs/settings.md#minimum-agi-version).
- **Update every machine before you commit `minAgiVersion`.** Binaries released before this version do not know the key: `agi plan new`, `agi plan progress` and the Repository tab fail with `minAgiVersion: unknown field` instead of naming the version to install.
- `agi self-update --line gueyp --channel experimental`, and the Channel tab, now switch a main install to the gueyp line, from v0.35.0-gueyp.exp.1 on. v0.35.0 refuses that switch. The download must be signed by the gueyp line's own release workflow, and `agi self-update --restore` goes back. See [The gueyp line](https://github.com/elvisgastelum/agent-config/blob/main/docs/install.md#the-gueyp-line).

### Fixes

- `agi self-update --branch` no longer changes the release line silently: a branch that builds another line than the installed one, such as `gueyp` on a main install, is refused before anything changes, and the message names the command that switches lines.
- `agi install`, and the re-apply after an update or a restore, now record the running version when no file had to change, so `agi doctor` no longer keeps the "installed by another version" warning.
- `agi install` now takes over the files of a committed project install that a teammate re-applied with a newer `agi` and you pulled, so `agi status` and `agi doctor` no longer report them as changed. A file you edited is still reported.
- On a busy Windows machine, cancelling a branch build could leave its compilers running, which kept the build folder in use. `agi` now always ends them.

### Upgrade notes

- Check `agi --version` on every machine, then:
  - v0.35.0: run `agi self-update`. It rewrites the hooks and the status line in your user settings and in every saved project before it returns. Restart the running agent sessions.
  - v0.34.0 or older: install v0.35.0 by number (`install.sh --version 0.35.0`, or `install.ps1 -Version 0.35.0`), run `agi install`, and then `agi self-update`. Add `--bin-dir <folder>` (`-BinDir <folder>`) if `agi` is not in `~/.local/bin`.
  - A version with `-gueyp`: stay on its line with `agi self-update`. The install scripts above would move it to the main line.
  - Homebrew or Scoop: run `agi install` right after `brew upgrade` or `scoop update`. Until then guarded tool calls are blocked.
  - Already here from an older version: run `agi install`.
  - The full commands are in [Update through v0.35.0](https://github.com/elvisgastelum/agent-config/blob/main/docs/upgrading.md#update-through-v0350).
- Project hooks are committed, so update the whole team together, then commit the rewritten `.claude/settings.json`. A teammate on an older `agi` cannot run the new entries.
- Update your own scripts that call an old name.
- `agi self-update --restore` goes back to v0.35.0 and its settings when `agi self-update` made the update.

## v0.35.0

This release lets you choose which `agi` you run: a release channel, another release line or a build of a git branch, from the app or the command line. Every update now re-applies your installed items by itself and can be undone.

**Update every machine to this version before you install the next release.** That release renames commands that installed hooks call, and v0.35.0 is the first version whose `agi self-update` has the new binary rewrite those hooks. See the upgrade notes below.

### Highlights

- Channel tab. The Configuration screen has a tab to switch between stable, development, experimental, another release line and a build of a branch. A choice that is not available shows why and the command to run next, and an unsigned branch build asks first and shows its commit. See [Channel tab](https://github.com/elvisgastelum/agent-config/blob/main/docs/settings.md#channel-tab).
- Channel and line switches. `agi self-update --channel <name>` also saves the channel in the global `config.json`, and `agi doctor` warns when the saved channel and the install receipt differ. An install without a saved channel sees no change. `agi self-update --line main|gueyp` switches the release line, and only that flag or the Channel tab does. See [Release channel](https://github.com/elvisgastelum/agent-config/blob/main/docs/settings.md#release-channel) and [Receipt](https://github.com/elvisgastelum/agent-config/blob/main/docs/install.md#receipt).
- Restore. `agi self-update --restore`, and "Restore the previous version" in the app, undo the last update or switch without a download: the previous binary, receipt, configuration and installed items come back. A second restore undoes the first. See [Restore point](https://github.com/elvisgastelum/agent-config/blob/main/docs/install.md#restore-point).
- Branch builds. `agi self-update --branch <name>` builds `agi` from the head of a git branch with the git and Go on this machine, from a clone it manages or from `--checkout <path>`. See [Branch builds](https://github.com/elvisgastelum/agent-config/blob/main/docs/install.md#branch-builds).
- Clean uninstall. Uninstalling items in any order no longer leaves empty shared files and folders that agi created, such as `CLAUDE.md`, `AGENTS.md`, `settings.json` or `skills`. A shared file with anything of yours in it, blank lines and comments included, stays. See [Shared files and folders](https://github.com/elvisgastelum/agent-config/blob/main/docs/uninstall.md#shared-files-and-folders).

### Changes

Updates and channels

- Every `agi self-update` that replaces the binary now has the new binary re-apply the installed items, in the user settings and in every saved project, before it returns, so there is no need to run `agent-config install` afterwards. The app does the same and only asks when the re-apply failed. A failure keeps the new binary, warns with the command to run, and is tried again on the next start.
- Each update and switch first saves one restore point, about 26 MB, that only you can read, and stops when it cannot. It replaces the `agi.old` copy beside the binary.
- A line switch accepts only a download signed by the target line's own release workflow. A switch to another line, or a downgrade, refuses a release from before v0.33.0, which could drop saved items and settings, and refuses the gueyp line until one of its releases keeps them.
- A branch build is unsigned: the question before it shows the commit, the receipt records `unsigned` with the commit, and `agi doctor` warns while it is installed. A plain `agi self-update` then builds the new head of the branch, and `--channel stable` goes back to a signed release. Only `--branch` or the Channel tab starts a branch build, never a settings file.
- `agi self-update --channel` or `--line` on a Homebrew, Scoop or `go install` copy, which carries only stable main-line releases, now exits 1 and names the commands that switch.
- In the app, Esc or Ctrl+C now cancels an update while it downloads or builds. Once the new version is being put in place, it finishes first.

Guards in Claude Code

- The planning, prd and sprint guards now read only a few simple command forms that every shell reads alike, and refuse everything else: plain or wholly quoted words, joined by `&&` or `|`, with `>` and `>>` redirects and `2>&1`. Commands with `;`, `||`, a variable, a substitution, a heredoc, `< file`, an unquoted glob, a loop, `[ ... ]`, a comment or a word quoted only in part are refused, also harmless ones, and the reason names the plain way to write the command. This closes a series of forms that the shells and the guards read differently, the two known issues of v0.34.0 included: a redirect glued to a descriptor (`>&2/path`) and `git` inside `$(...)` after a `cd`. See [Allowed command forms](https://github.com/elvisgastelum/agent-config/blob/main/docs/planning-guard.md#allowed-command-forms).
- The three guards accept only a few plain git options before the subcommand (`-C <dir>`, `--no-pager`, `--no-optional-locks`, version and help). `git --attr-source status push --force` used to pass as `git status`.
- In the planning and prd guards, `cp`, `mv`, `rm`, `mkdir`, `touch` and `tee` take only a short list of options, such as `cp -r` and `mkdir -p`, after a `mv` only commands that read (not `git`) may follow in the same call, and `cp -r` refuses a folder that holds a symlink. `cp --parents`, `cp -S -- -t<dir>` and a `mv` of the working folder could write outside the allowed folder. A path with a `..` after a symlink that leads elsewhere is refused too, and so is `git config <name> -l`, which writes.
- While `/planning` runs, three spellings of a sqlite3 dot-command that got past the planning guard and could run a program are refused: a blank after the dot (`. shell`), a quoted name (`."\163hell"`), and one built by a `printf` format (`%s.shell`). So are `edit/**/(` in SQL, a write to another checkout's `.plans/` after a `cd`, `tee -`, and paths through `/proc`, `/dev/fd` or `/.vol` (macOS).
- While `/prd` runs, the prd guard lets it write only `.md` files in a product's `prd_path`, as `/sprint` already does. It could write any file there, also the `HEAD` and `config` of a bare git repository, and a `git status` in that folder then ran the program the config names. `mkdir` of a name that does not end in `.md`, and `cp` or `mv` of or into an existing folder, are refused; the Write tool makes the folder of a new file. See [Why only .md files](https://github.com/elvisgastelum/agent-config/blob/main/docs/prd-guard.md#why-only-md-files).
- The prd and sprint guards refuse every git call inside a `.plans/` folder, as the planning guard does, and in a folder they cannot tell. Files that `/planning` wrote there could form a git repository, and after `/prd` or `/sprint` in the same session a `git status` in it ran the program its config names. While they run, a `prd_path` or `company.path` under a `.plans/` folder can no longer be committed or pushed.
- `agi` itself no longer runs git inside a `.plans/` folder. A git repository that `/planning` wrote there could make `agi statusline` or `agi plan progress` run the program its config names. In such a folder the status line now shows the branch of the project, and `agi plan` and `agi query` use the project's plans; inside a bare repository the status line shows no branch. While `/planning` runs, `agi query` and `agi plan` are refused in a folder inside `.plans/`: run them from the project root or a worktree. See [agi's own git calls](https://github.com/elvisgastelum/agent-config/blob/main/docs/planning-guard.md#agis-own-git-calls).

### Fixes

- Removing T3 or Design no longer undoes what you changed in the items they include. Settings and hooks you changed, and anything you deleted, stay that way. So does an edited file that is the same with and without T3 or Design. For any other edited file, the command and both screens name the saved copy, and `agi uninstall --json` lists it under `notes`.
- An install no longer removes the files of a runtime that only another version knows, and an uninstall limited to some runtimes keeps the item saved for such a runtime.
- Component and runtime names that only another version knows are kept in `config.json` when it is saved.
- `agi self-update` finds the newest release of its line also behind more than 100 newer releases of the other line, and so do `install.sh` and `install.ps1`.
- On the gueyp line, `install.sh` and `install.ps1` now rank a stable build above the development and experimental builds of the same version, as `agi self-update` does. With `--channel development` or `experimental` they used to install the older pre-release build.

### Upgrade notes

- Everyone on the main line must update through v0.35.0 before the next release. An older version that jumps over it replaces the binary but leaves the installed hooks with their old command names, and hooks do not repair themselves.
  - While v0.35.0 is the newest release, run `agi self-update`, then `agi install` once.
  - Later, install this version by number (`install.sh --version 0.35.0`, or `install.ps1 -Version 0.35.0`), run `agi install`, and then `agi self-update`. Add `--bin-dir <folder>` (`-BinDir <folder>`) if `agi` is not in `~/.local/bin`.
  - With Homebrew or Scoop, run `agi install` after every upgrade, this one and the next.
  - The full commands, also for a machine that already jumped, are in [Update through v0.35.0](https://github.com/elvisgastelum/agent-config/blob/main/docs/upgrading.md#update-through-v0350).
- v0.34.0 and older have no `--restore` and save no restore point, so the update to v0.35.0 cannot be undone with it. To go back, run the install script with `--version 0.34.0` (`-Version 0.34.0`), and the folder as above if `agi` is elsewhere, and then `agi install`. From v0.35.0 on, every `agi self-update` can be undone.

### Known issues

- What an uninstall by v0.34.0 or older left behind, such as an empty `CLAUDE.md`, stays. Delete it by hand. See [Known limits](https://github.com/elvisgastelum/agent-config/blob/main/docs/uninstall.md#known-limits).

## v0.34.0

This release merges the `gueyp` branch into `main` ([#181](https://github.com/elvisgastelum/agent-config/pull/181)). The gueyp release line keeps its own branch and releases.

### Highlights

- PRDs and sprints. Two new catalog items, installable on the stable channel: `prd` adds `/prd`, which interviews you and writes a PRD into the product's repository, and `sprint` adds `/sprint`, which plans, reports and closes a sprint. In Claude Code, each has a guard that limits what its action may write and push; the other agents follow the action's text. See [prd](https://github.com/elvisgastelum/agent-config/blob/main/docs/prd.md) and [sprint](https://github.com/elvisgastelum/agent-config/blob/main/docs/sprint.md).
- `agi products` and `agi company` manage `products.json`, which says where each product keeps its PRDs and where the company keeps its sprint pages. `agi prd` and `agi sprint` are the commands behind the two actions. See [Products and company](https://github.com/elvisgastelum/agent-config/blob/main/docs/products.md).
- Release channels: `agi self-update --channel stable|development|experimental`, `install.sh --channel` and `install.ps1 -Channel`. Stable stays the default. See [Channels and lines](https://github.com/elvisgastelum/agent-config/blob/main/docs/release.md#channels-and-lines).

### Changes

- `design-source-of-truth` replaces `figma-source-of-truth` and also reads FigCraft designs. A saved Figma item becomes the design item, its flags are now `--design-*`, and the `--figma-*` flags still work with a warning until v0.36.0 removes them.
- Plan stores move from the `figma_*` tables to `design_*` on first use. `agi query` backs up an existing `plan.sqlite` first.
- While `/planning` runs in Claude Code, the planning guard lets Bash run only a fixed list of commands. Commands such as `sed -n` and `xargs`, which v0.33.0 allowed, are refused. `agi query` and `agi plan new`, `import`, `export` and `progress` are on the list, in a plain form: quoted or plain words joined by `&&` or `|`, with no `cd`, `;`, variable or heredoc beside them ([#187](https://github.com/elvisgastelum/agent-config/pull/187)). See [planning-guard](https://github.com/elvisgastelum/agent-config/blob/main/docs/planning-guard.md).
- In Claude Code, the brief guard, which checks every Bash call, also refuses a Bash command with a shell comment or `$'...'` quoting when the command holds an expansion or mentions the brief or a clipboard tool.
- `--pre` now means the development channel, and a build trusts only the release signers of its own line, `main` or `gueyp`. A main-line stable release is accepted only when it was signed on `main`. The archived agent-config-binary releases no longer install.
- `agi catalog --json` adds `maturity` to every item.
- The Catalog and Uninstall screens list an installed item that the current channel hides, so it can be removed ([#189](https://github.com/elvisgastelum/agent-config/pull/189)).

### Upgrade notes

- An install from v0.30.0 to v0.33.0 that follows pre-releases (`--pre`) cannot update itself onto the new `-dev` and `-exp` releases. Reinstall once with `install.sh --pre` or `install.ps1 -Pre`.
- After the update a saved Figma item is stored as `design-source-of-truth`, which older versions do not know. Do not downgrade such a machine below this version.
- In a shared repository, have every teammate update first. A project install of `prd` or `sprint` commits a hook that v0.33.0 does not know and answers by blocking the tool call, and plan records move from `figma_*` to `design_*` folders that it does not read.

### Known issues

- While `/planning` runs, a redirect to a path glued to a descriptor (`>&2/path`) can write outside `.plans/`, and `git` inside `$(...)` after a `cd` is judged in the wrong folder.
- Removing the item that created a shared file before the others that use it can leave an empty file or folder behind.
- Removing T3 or the design item replaces files you edited in the items they include. A backup is saved, but the output does not name it.

## v0.33.0

### Highlights

- Uninstall single items. The Catalog screen removes one installed item at the scope you choose, and the Uninstall screen lets you check the items to remove and leaves the others installed ([#176](https://github.com/elvisgastelum/agent-config/pull/176), [#177](https://github.com/elvisgastelum/agent-config/pull/177)). See [Uninstalling items](https://github.com/elvisgastelum/agent-config/blob/main/docs/uninstall.md).
- Items and settings from another agent-config version are kept. Loading and saving `config.json` no longer drops catalog items or keys this version does not know, and a re-apply leaves their files alone ([#174](https://github.com/elvisgastelum/agent-config/pull/174)).
- `agi status`, `agi catalog` and the Catalog list such an item as "not in this version", and `agi uninstall <item>` and both screens can remove it from its saved records ([#175](https://github.com/elvisgastelum/agent-config/pull/175), [#178](https://github.com/elvisgastelum/agent-config/pull/178)).

### Changes

- The Catalog offers Remove kept files for an item whose edited files an uninstall kept, the model ladder included ([#178](https://github.com/elvisgastelum/agent-config/pull/178)).
- `agi status` lists a file of a kind only a newer version supports as `unknown` instead of failing ([#178](https://github.com/elvisgastelum/agent-config/pull/178)).
- `agi status --json` and `agi catalog --json` add `unknownItems` when there are any ([#178](https://github.com/elvisgastelum/agent-config/pull/178)).

### Fixes

- An uninstall that an error stops partway saves and reports what it already undid ([#178](https://github.com/elvisgastelum/agent-config/pull/178)).
- An uninstall refuses a file kind this version does not support before it removes anything ([#175](https://github.com/elvisgastelum/agent-config/pull/175)).

### Known issues

- Removing the item that created a shared file such as `CLAUDE.md` before the others that use it can leave an empty file or folder behind.
- Removing T3 or Figma replaces files you edited in the items they include. A backup is saved, but the output does not name it.

## v0.32.0

### Changes

- Default models: the sonnet tier (balanced) defaults to `claude-sonnet-5-6` and the opus tier (deep) to `claude-opus-5-6`; OpenCode and Pi get them `anthropic/` prefixed (`anthropic/claude-sonnet-5-6`, `anthropic/claude-opus-5-6`). The haiku tier (fast) stays `claude-haiku-5-5`.
- One-time move: any Claude, OpenCode or Pi tier still set to exactly `claude-sonnet-5-5` or `claude-opus-5-5` (`anthropic/` prefixed for OpenCode and Pi), the old sonnet and opus defaults, moves to the matching 5-6 model once. A 5-5 model you choose after that move stays as you set it.

### Upgrade notes

- After upgrading, run `agent-config install` (the same as `agi install`) to rewrite the installed agent files with the new models.
- The 5.6 models need Claude Code v2.1.354 or later. agent-config does not check this version (the hook minimum stays v2.1.295), so update Claude Code yourself before using them.

## v0.31.1 (2026-12-21)

### Fixes

- Legacy SQLite plans written into a linked worktree are found again, and SQLite-only plans migrate to JSON on their own when `agi plan` opens or `agi query` first uses them ([#152](https://github.com/elvisgastelum/agent-config/pull/152))

### Release

- Drop the unsupported AUR package: the supported channels are the Homebrew cask, Scoop and the self-managing `install.sh` and `install.ps1` ([#153](https://github.com/elvisgastelum/agent-config/pull/153))

## v0.31.0 (2026-12-21)

### Highlights

Plans and progress

- JSON-only plans, `agi query` and the `agi plan` TUI ([#59](https://github.com/elvisgastelum/agent-config/pull/59))
- One JSON file per plan record ([#84](https://github.com/elvisgastelum/agent-config/pull/84))
- `agi plan new` creates a JSON plan ([#82](https://github.com/elvisgastelum/agent-config/pull/82))
- Standalone plan export proven row for row ([#83](https://github.com/elvisgastelum/agent-config/pull/83))
- team-sync plan committed as JSON ([#74](https://github.com/elvisgastelum/agent-config/pull/74))
- Layered plan settings: global, repo, personal ([#76](https://github.com/elvisgastelum/agent-config/pull/76), [#88](https://github.com/elvisgastelum/agent-config/pull/88))
- Solo, team and kaneo tracking presets ([#85](https://github.com/elvisgastelum/agent-config/pull/85))
- Team and personal settings writers, with `.plans/.gitignore` ([#86](https://github.com/elvisgastelum/agent-config/pull/86))
- Ticket progress from Kaneo, git branches and PRs, or local ([#117](https://github.com/elvisgastelum/agent-config/pull/117), [#126](https://github.com/elvisgastelum/agent-config/pull/126))
- Ticket owner in progress ([#120](https://github.com/elvisgastelum/agent-config/pull/120))
- `agi plan progress` shows ticket status and owner ([#121](https://github.com/elvisgastelum/agent-config/pull/121))
- `agi plan publish` checks, commits and pushes a plan ([#125](https://github.com/elvisgastelum/agent-config/pull/125))
- Publish publishes `.plans/.gitignore` and asks on a non-origin upstream ([#128](https://github.com/elvisgastelum/agent-config/pull/128))

Kaneo

- Kaneo client and credentials for several instances ([#111](https://github.com/elvisgastelum/agent-config/pull/111))
- Credentials file per Kaneo instance ([#105](https://github.com/elvisgastelum/agent-config/pull/105))
- Kaneo API client ([#106](https://github.com/elvisgastelum/agent-config/pull/106))
- Kaneo instances and masked token entry in the TUI ([#107](https://github.com/elvisgastelum/agent-config/pull/107))
- One https-only URL rule for client, credentials and config ([#108](https://github.com/elvisgastelum/agent-config/pull/108))
- Stored token deleted when an instance is removed ([#109](https://github.com/elvisgastelum/agent-config/pull/109))
- End-to-end token leak test ([#110](https://github.com/elvisgastelum/agent-config/pull/110))
- List every stored credential ([#113](https://github.com/elvisgastelum/agent-config/pull/113))
- List a project's Kaneo tasks with identifiers and normalized status ([#114](https://github.com/elvisgastelum/agent-config/pull/114))

TUI

- Configuration screen with Global and Repository tabs ([#100](https://github.com/elvisgastelum/agent-config/pull/100), [#93](https://github.com/elvisgastelum/agent-config/pull/93), [#99](https://github.com/elvisgastelum/agent-config/pull/99))
- TUI opens on `--project` and passes its directory to the env ([#91](https://github.com/elvisgastelum/agent-config/pull/91))
- Masked secret input exported as `secretinput` ([#104](https://github.com/elvisgastelum/agent-config/pull/104))

Skills and hooks use `agi query`

- Planning guard allows `agi query` and the plan store commands, denies other `agi` writers ([#133](https://github.com/elvisgastelum/agent-config/pull/133), [#148](https://github.com/elvisgastelum/agent-config/pull/148), [#149](https://github.com/elvisgastelum/agent-config/pull/149))
- Planning skill and planner write the plan store through `agi query` ([#134](https://github.com/elvisgastelum/agent-config/pull/134))
- Continue, brief and loop read and write plans through `agi query` ([#139](https://github.com/elvisgastelum/agent-config/pull/139))
- Figma skill and blocks use `agi query` ([#140](https://github.com/elvisgastelum/agent-config/pull/140), [#145](https://github.com/elvisgastelum/agent-config/pull/145))
- Windows `sqlite3` doctor check dropped ([#146](https://github.com/elvisgastelum/agent-config/pull/146))
- `sqlite3` store fallback and its docs removed ([#147](https://github.com/elvisgastelum/agent-config/pull/147))
- Golden tests skip only listed differences ([#132](https://github.com/elvisgastelum/agent-config/pull/132))

CI and release

- Pull requests run only the Linux test job ([#54](https://github.com/elvisgastelum/agent-config/pull/54))
- CI, parity and install run on push to `main`, `next` and `gueyp` ([#25](https://github.com/elvisgastelum/agent-config/pull/25))
- Attest an existing release with `attest_only` ([#17](https://github.com/elvisgastelum/agent-config/pull/17))
- Cutover rehearsal removed, AUR test repo pin fixed ([#18](https://github.com/elvisgastelum/agent-config/pull/18))
- Install tests cover the published stable release through every channel ([#19](https://github.com/elvisgastelum/agent-config/pull/19))
- v0.30.0 release run and evidence recorded ([#20](https://github.com/elvisgastelum/agent-config/pull/20))

### JSON-only plans, `agi query` and the `agi plan` TUI (RIG-124)

Plans are JSON. [docs/plans.md](docs/plans.md) and
[docs/plan-query.md](docs/plan-query.md) record the layout and the query rules.

- A plan is `plan.json` plus one JSON file per record, all committed.
  `plan.sqlite` is an internal, gitignored engine (pure-Go modernc.org/sqlite),
  built on the first query and shared by all worktrees.
- `agi query --plan <name> "<SQL>"` runs one checked statement and writes the
  JSON at once, with collision-free ids for new records.
- Progress is a committed event log in `progress/events/`: each change is a
  new file with a unique name, so merges never conflict, and the newest event
  wins.
- `agi plan import` brings a legacy SQLite plan into JSON in one step (records
  and progress); `agi plan export` writes a standalone `export.sqlite`.
- `agi plan` in a terminal opens a hub with progress bars, import and export
  pickers and plan actions: edit, ticket status, cancel, archive, reactivate
  and delete.
- Release builds stay `CGO_ENABLED=0` (`make check-pure-go`,
  `make cross-build`).

### Pull-request CI trimmed to the Linux test job (RIG-160)

- Pull requests, and pushes to `main`, `next` and `gueyp`, run only the
  `ci.yml` job `test` on the homelab runner. Nothing else is a required check.
- The `ci.yml` job `windows` and the `parity.yml`, `install.yml` and
  `packages.yml` workflows now trigger on `workflow_dispatch` only. Run them by
  hand before a release: `gh workflow run ci.yml --ref <branch>`,
  `gh workflow run parity.yml --ref <branch>`,
  `gh workflow run install.yml --ref <branch>` (snapshot by default;
  `-f source=published-pre`, or `-f source=published-stable -f version=<x.y.z>`)
  and `gh workflow run packages.yml --ref <branch>` (snapshot by default;
  `-f source=published -f version=<x.y.z>`). The Windows goldens come from the
  `golden-windows` artifact of the `ci.yml` run
  (`gh run download <run-id> -n golden-windows -D <dir>`).
- `handoff.yml` and `snapshot.yml` were deleted. `packages.yml` no longer runs
  the TypeScript hand-off or installs Node. The hand-off Go tests still exist
  and run locally.
- `tools/release/config_test.go` pins the new setup.

### Windows (RIG-7)

`agi` runs on native Windows. [docs/windows.md](docs/windows.md) records each
decision and its limits.

- Install with `install.ps1` (Windows PowerShell 5.1 and PowerShell 7+, native
  architecture, user `PATH`, safe reinstall over a running `agi.exe`) or, from
  the first stable release on, with Scoop from `elvisgastelum/scoop-bucket`.
  `install.ps1` takes over a TypeScript install made under Git Bash with
  `agi finish-upgrade --yes`. `make install` from Git Bash builds from a clone. `install.ps1` and Scoop
  install no `agent-config` or `model-ladder` aliases; run `agi uninstall`
  before `scoop uninstall agent-config`.
- The Windows zips ship `agi-hook-shim.exe`, which `install.ps1` and Scoop
  install as the hook launcher `<data dir>\bin\agi.exe` beside `agi.target`.
  Hooks run it in exec form. The status line runs it with forward slashes,
  unquoted when the path is a plain word; otherwise it is single-quoted, which
  only Git Bash runs.
- Paths map to `%USERPROFILE%`, backups handle drive letters and UNC paths, and
  link restores fall back to junctions. `agi self-update` swaps a running
  `agi.exe`.
- planning-guard denies the PowerShell tool and commands that run another shell
  while planning is active; brief-guard does not read the PowerShell tool. The
  skills add `py -3 -m sqlite3` as a store fallback. `agi doctor` adds the
  `git bash` and `sqlite` lines.
- Under mintty, bare `agi` says what to run instead of opening the TUI.
- Known limits, accepted and open: brief-guard's brief-on-disk check fails open
  on `C:/`, `~/` and `$HOME/` brief paths in Bash commands (RIG-111);
  take-over and rollback have gaps on Windows paths (RIG-113); the brief skills
  show the absolute briefs path (RIG-110) and the status line the full `C:\...` path (RIG-112). See
  docs/windows.md, "Known limits".

### Attest an existing release

- `release.yml` can attest an already published release with the `attest_only`
  input. It verifies the `checksums.txt` cosign signature and the archive
  checksums, then adds `attestation.sigstore.json` without replacing one. See
  [docs/release.md](docs/release.md#attesting-a-published-release).

### Cutover rehearsal removed (RIG-76)

- The cutover rehearsal workflow `cutover.yml` and
  `scripts/cutover/merge-rehearsal.sh` were removed after the cutover, which
  was executed on 2026-12-11. The script remains in git history at `v0.30.0`.

### Install tests of the published release (RIG-120)

- Manual `published-stable` (install.yml) and `published` (packages.yml, and
  handoff.yml until RIG-160 removed it) sources install the published stable
  release through install.sh, install.ps1, Homebrew and Scoop, and ran the
  TypeScript 0.26 take-over. See [docs/release.md](docs/release.md#published-v0300-install-tests-rig-120).

## v0.30.0-beta.1 (2026-12-10)

### Linux + macOS parity milestone (RIG-73)

Linux and macOS reach parity with the TypeScript 0.26.x CLI. Team sync, Windows
and the extra channels (AUR, Scoop, `install.ps1`) may start.

- Parity is proven when these checks pass on GitHub-hosted `ubuntu-latest` and
  `macos-latest`: every golden replay (each item x scope x runtime, seeded and
  combination), the CLI content checks, the TUI teatest flows, the ported hook,
  delegate, macfix and selfupdate tests, the start-up re-apply tests, the
  hand-off workflow and the rollback rehearsal.
- These checks cover the parity criteria and are intended to become required
  on `main`. They are not required yet: `main` has no branch protection, so
  they are advisory for now. (GitHub check names; `go-test`, `takeover` and
  `rehearsal` are matrix jobs, one check per OS.)
  - `test` (`ci.yml`, homelab Linux runner)
  - `go-test (ubuntu-latest)`, `go-test (macos-latest)` (`parity.yml`, the
    whole Go suite)
  - `takeover (ubuntu-latest)`, `takeover (macos-latest)` (`handoff.yml`)
  - `rehearsal (ubuntu-latest)`, `rehearsal (macos-latest)` (`cutover.yml`,
    merge and rollback rehearsal)
- The milestone's pre-release, `v0.30.0-beta.1`, was published on 2026-12-10 on
  agent-config-binary only (nothing on agent-config), tagged on `ac279ab`
  (release run 48656502417). `install.sh --pre --require-signature` installs it
  on `ubuntu-latest` and `macos-latest` (install run 48661186341).
