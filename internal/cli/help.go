package cli

import "github.com/elvisgastelum/agent-config/internal/version"

// helpBody is the usage text the TS CLI prints for every --help, after its version line.
const helpBody = `Configure Claude Code, OpenCode, Codex and Pi from a catalog of abilities, such as
the model ladder (route reads and edits to the cheapest capable model: fast → balanced
→ deep), Kaneo work tracking, title-only commits, the /continue and /brief actions for
Kaneo or .plans store tickets, T3 Code integration, and a Claude Code status line.
Also installed as ` + "`" + `agi` + "`" + ` (short alias) and ` + "`" + `model-ladder` + "`" + ` (its name before 0.3.0).

Usage:
  agent-config                     open the TUI (in a terminal)
  agent-config install             re-apply the saved catalog items (` + "`" + `agi i` + "`" + ` for short)
  agent-config install <item>      add a catalog item, e.g. ` + "`" + `agi install model-ladder` + "`" + ` or
                                   ` + "`" + `agi install kaneo` + "`" + ` (--project <dir> for one repository
                                   instead of your user config; not model-ladder)
  agent-config catalog             list catalog items and where they are installed
  agent-config status              list what agent-config installed and whether it changed
  agent-config uninstall [flags]   remove it and restore what it replaced
  agent-config uninstall <item>    remove only that catalog item (--project <dir> for its project copy)
  agent-config doctor              check runtimes and prerequisites
  agent-config config              print the saved configuration and its path
  agent-config products list [--json]
                                   list the products in products.json (PRD folder, PRD remote, URL template)
  agent-config products add <id> --prd-path <dir> [--name <name>] [--prd-remote <url>] [--url-template <tpl>] [--saas-default <value>]
  agent-config products set <id> [--name <name>] [--prd-path <dir>] [--prd-remote <url>] [--url-template <tpl>] [--saas-default <value>]
  agent-config products remove <id>
  agent-config company show [--json]
                                   show the company location in products.json
  agent-config company set [--path <dir>] [--url-template <tpl>] [--remote <url>]
  agent-config prd id <product>    print the next free PRD id of a product (PRD-<PRODUCT>-NNN)
  agent-config prd find <id|url>   print the local file of a PRD, found by its id or by its public
                                   URL (never downloads)
  agent-config prd check <file>    check a PRD against the ready gate: every live R# has an
                                   Ejemplo line, saas_scope is set, out of scope is not empty and
                                   no open question blocks a live R# (exit 0 ready, 1 not)
  agent-config prd scan <path>...   block on secrets (private keys, AWS/GitHub/Slack tokens, .env
                                   secrets) in PRD files
  agent-config sprint next [--json]
                                   print the next sprint page label (sprint-YYYY-NN) and where its
                                   capacity comes from
  agent-config sprint tally [--json]
                                   read the tasks JSON on stdin and print the sprint points done
                                   and in progress
  agent-config self-update         update agent-config itself (--dry-run only checks);
                                   ` + "`" + `agent-config update` + "`" + ` and ` + "`" + `agi u` + "`" + ` are the same command
                                   --channel stable|development|experimental switches the channel
                                   --line main|gueyp switches the release line
                                  --branch <name> builds that branch here, unsigned, with git
                                  and Go; --checkout <path> takes it from a local checkout
                                   --restore brings back the version, configuration and items
                                   from before the last update or switch, without a download
  agent-config fix-claude-code      in a terminal: pick the Mac (this one or an ssh host), then
                                   diagnose or fix, with the admin password typed hidden
  agent-config fix-claude-code diagnose|fix
                                   macOS: unblock a Claude Code binary that macOS refuses to launch
                                   (diagnose changes nothing; fix removes its quarantine flag and, if
                                   the launch still hangs, restarts syspolicyd with sudo)
  agent-config fix-claude-code remote <host> [diagnose|fix]
                                   the same on another Mac over ssh (an ssh alias or user@host; that
                                   Mac needs agent-config installed)
  agent-config delegate <role> [--tier t] [--runtime r] "<task>"
                                   run a ladder agent headlessly and print only its reply; role is
                                   read | explore | research | design | ux | edit | review;
                                   for agents that cannot spawn subagents ("-" reads the task from
                                   stdin; put a task that starts with - after --)
  agent-config plan                in a terminal: this checkout's plans with their progress,
                                   their actions and the import and export pickers
  agent-config plan new <kind> <name> "<request>"
                                   start a JSON plan in .plans/<MM-yyyy>/<name>: plan.json with
                                   the request, kind fix | ticket | feat | epic | project and
                                   the tracker from the plan settings (--project <dir>;
                                   put a request that starts with - after --)
  agent-config plan import [--plan <name>]
                                   bring a SQLite plan into .plans/<MM-yyyy>/<slug> as plan.json,
                                   one JSON file per record and its progress as events; its
                                   plan.sqlite becomes the plan's engine
  agent-config plan export [--plan <name>] [--out <file>]
                                   write a JSON plan as a standalone SQLite file (default:
                                   export.sqlite in the plan; both take --project <dir>)
  agent-config plan progress [--plan <name>]
                                   show each ticket's status and owner, read once from Kaneo,
                                   from origin's branches and GitHub pull requests, or from the
                                   plan alone, by the plan's tracking (--project <dir>; display
                                   only, never writes the plan)
  agent-config plan publish [--plan <name>] [--to upstream|origin]
                                   check a JSON plan (schema, foreign keys, no secrets, clean
                                   tree outside the plan) and commit and push only its directory
                                   to origin when the branch has no upstream; it asks (or takes
                                   --to) when the upstream is elsewhere (--project <dir>; plain
                                   git always works too)
  agent-config query [--plan <name>] [--json] "<SQL>"
                                   run one SQL statement on a plan: reads print a table (--json:
                                   an array of objects); INSERT, UPDATE, DELETE and REPLACE commit
                                   in one checked transaction and write the JSON plan (--project
                                   <dir>; put SQL that starts with - after --)

Flags:
  --runtime <id>                 claude | opencode | codex | pi (repeatable; default: saved, else detected)

Model ladder flags (` + "`" + `install model-ladder` + "`" + `; on a bare ` + "`" + `install` + "`" + ` they install the ladder too):
  --component <id>               agents | skill | instructions | read-guard | review-models (repeatable; default: saved, else all)
  --model <runtime>:<tier>=<id>  model for a rung, e.g. claude:fast=claude-haiku-5-5 (repeatable)
  --effort <runtime>:<tier>=<l>  low | medium | high, e.g. codex:deep=high (repeatable)
  --review <lens>=<tier>         rung for a Gentle AI review agent, e.g. review-risk=deep (repeatable)
  --min-lines <n>                read guard threshold (default 350)

Other flags:
  --yes                          apply or uninstall without asking
  --dry-run                      show the plan, write nothing
  --project <dir>                catalog item: install into this repository instead of user scope
  --url <base-url>               kaneo: Kaneo base URL, e.g. https://kaneo.example.com (default:
                                 saved, else an existing kaneo MCP entry, else asked)
  --design-design-led <mode>     design-source-of-truth: required | suggested | off per track
  --design-frontend <mode>       (defaults: design-led required, frontend and backend suggested,
  --design-backend <mode>        other off; default: saved, else these)
  --design-other <mode>
  --design-human-review <tracks> design-led | design-led,frontend | none (default design-led)
  --force                        uninstall files even if they changed since install
  --json                         print one JSON document to stdout
  -v, --version / -h, --help

Products and company flags (` + "`" + `products add|set` + "`" + `, ` + "`" + `company set` + "`" + `; see docs/products.md):
  --name <name>                  products: display name (set: "" removes it)
  --prd-path <dir>               products: folder where /prd keeps the PRDs (relative: resolved here; ~/ ok)
  --prd-remote <url>             products: the PRD repository URL /prd may push to (set: "" removes it)
  --url-template <tpl>           products, company: public URL of one page, with {slug} (products: {product})
  --saas-default <value>         products: all-tenants | configurable | single-tenant | n/a
  --path <dir>                   company: folder where /sprint keeps the sprint pages and the roadmap
  --remote <url>                 company: the company repository URL /sprint may push to (set: "" removes it)

Fix flags (` + "`" + `fix-claude-code` + "`" + `):
  --binary <path>                target this claude binary instead of finding it
  --timeout <seconds>            bound each launch test (default 20)
  --password-stdin               read the admin password from the first line of stdin
  --password-file <path>         read the admin password from the first line of a file
  Without either flag, ` + "`" + `remote <host> fix` + "`" + ` prompts for the password without echo; a local ` + "`" + `fix` + "`" + `
  runs sudo non-interactively (the TUI's "Fix Claude Code permissions" asks hidden for both). The
  password goes through stdin only, never as an argument, and is never saved.

Delegate flags:
  --tier <fast|balanced|deep>    first rung (default: fast)
  --no-climb                     do not climb to the next rung on partial/escalate/failure
  --cwd <dir>                    working directory for the agent (default: current)
  --timeout <seconds>            limit for one rung (default 600)
  --max-time <seconds>           limit for all rungs together (default 1200)
  --verify "<command>"           edit only: the one shell command the agent may run to check
                                 its change (without it, Claude and Pi edit agents get no shell)

Exit codes: 0 ok, 1 a step failed, 2 usage error or refusal,
3 uninstall kept files you edited (re-run with --force) / delegate ended partial or escalate,
4 delegate refused: already running inside a agent-config delegated agent, 130 cancelled.`

// helpText is the root usage text, headed by the program version.
func helpText() string { return "agent-config " + version.Version + "\n" + helpBody }
