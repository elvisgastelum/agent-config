# agent-config

Go rewrite of agent-config (`agi`) with strict parity to the TypeScript 0.26.x CLI. Developed in the temporary repo elvisgastelum/agent-config-binary and merged into elvisgastelum/agent-config at the cutover; that repo is archived.

- Go module path: `github.com/elvisgastelum/agent-config` (set from day one so the rename needs no import rewrite).
- Work is tracked in Kaneo project ACG. The plan lives as text under `.plans`; SQLite files (`.plans/**/*.sqlite*`) are never committed.
- The TypeScript CLI is the reference for every port; goldens recorded from it are the parity test. Go-only commands (products, company) have no TypeScript counterpart and carry their own goldens.
- Long-lived branches: `main` (stable releases), `next` (development), `gueyp` (experimental). CI runs on pull requests and on every push to them.
- Every merge into `gueyp` publishes the next `vX.Y.Z-gueyp.exp.N` through `release.yml`, signed as `release.yml@refs/heads/gueyp`, with no manual dispatch or approval (docs/release.md). Install it with the `gueyp` copy of `install.sh --channel experimental`; never merge into `gueyp` what should not ship.
- An epic gets an integration branch `ACG-<n>/<short-kebab-description>` named after the epic ticket; its ticket branches start from it and merge back into it by PR, and the epic branch merges by PR into its target long-lived branch.
- A ticket branch is `ACG-<n>/<short-kebab-description>`, created from its epic's integration branch, or from `origin/main` when the ticket has no epic, and merged by PR.
- Commits are one title line with no body or trailers.

<!-- BEGIN agent-config:kaneo: managed by agent-config, edits inside this block are overwritten -->
## Kaneo work tracking

Kaneo is the work tracker, reached through the `kaneo` MCP server. Use the `kaneo-work-tracking` skill before planning, creating, estimating, splitting, or updating Kaneo tickets, and before creating a branch or PR for ticket work.

- A ticket identifier is the project slug plus the task number, such as `FEX-2`. Read both from Kaneo; never guess them.
- Name a branch for ticket work `<IDENTIFIER>/<short-kebab-description>`, such as `FEX-2/some-feature-getting-done`, created from the up-to-date default branch unless another base is named.
- A PR for ticket work starts its body with `Kaneo: [<IDENTIFIER> — <ticket title>](<ticket URL>)`, linking the ticket's Kaneo page, and links every other ticket it touches the same way. Build each URL from IDs read from Kaneo, as the `kaneo-work-tracking` skill describes; never guess them. After opening it, comment the PR URL on the Kaneo task.
- Save and read tickets through the Agent tool with `subagent_type: "kaneo-scribe"`, a cheap agent, and gather ticket context with ladder read agents, so Kaneo output stays out of this session.
<!-- END agent-config:kaneo -->
