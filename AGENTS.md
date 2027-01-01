# agent-config

Go rewrite of agent-config (`agi`) with strict parity to the TypeScript 0.26.x CLI. Developed in the temporary repo elvisgastelum/agent-config-binary and merged into elvisgastelum/agent-config at the cutover; that repo is archived.

- Go module path: `github.com/elvisgastelum/agent-config` (set from day one so the rename needs no import rewrite).
- Work is tracked in Kaneo: project IPT for the epic IPT-1 (team progress tracking, `agi run` and channels; plan `.plans/12-2026/multi-repo-plan-tracking`), project RIG for everything else. The plan lives as text under `.plans`; SQLite files (`.plans/**/*.sqlite*`) are never committed.
- The TypeScript CLI is the reference for every port; goldens recorded from it are the parity test.
- Every ticket branch is `<ID>/<short-kebab-description>` from `origin/main`, merged by PR into `main`: `IPT-<n>/...` for a story of the epic IPT-1, `RIG-<n>/...` for any other ticket.
- Two exceptions in the epic IPT-1: the part 2 stories IPT-11 to IPT-19 branch from the merge branch `IPT-10/merge-gueyp` and merge into it, and the gueyp build story IPT-30 branches from `origin/gueyp` and merges into `gueyp`. Neither `gueyp` nor the merge branch is ever deleted by an agent.
- An exception for the guide website redesign plan `.plans/12-2026/docs-homepage-redesign`: its tickets live only there and have no RIG, IPT or other Kaneo ID. A ticket branch is `<plan ticket id>/<short-description>`, starts from `origin/integration/docs-homepage-redesign` and merges into it by PR. Its PRs, and the final PR from the integration branch to `main`, have no Kaneo line and no Kaneo comment. An agent never deletes the integration branch. This exception overrides the Kaneo work tracking rules below.
- Commits are one title line with no body or trailers.

<!-- BEGIN agent-config:kaneo: managed by agent-config, edits inside this block are overwritten -->
## Kaneo work tracking

Kaneo is the work tracker, reached through the `kaneo` MCP server. Use the `kaneo-work-tracking` skill before planning, creating, estimating, splitting, or updating Kaneo tickets, and before creating a branch or PR for ticket work.

- A ticket identifier is the project slug plus the task number, such as `FEX-2`. Read both from Kaneo; never guess them.
- Name a branch for ticket work `<IDENTIFIER>/<short-kebab-description>`, such as `FEX-2/some-feature-getting-done`, created from the up-to-date default branch unless another base is named.
- A PR for ticket work starts its body with `Kaneo: [<IDENTIFIER> — <ticket title>](<ticket URL>)`, linking the ticket's Kaneo page, and links every other ticket it touches the same way. Build each URL from IDs read from Kaneo, as the `kaneo-work-tracking` skill describes; never guess them. After opening it, comment the PR URL on the Kaneo task.
- Save and read tickets through the Agent tool with `subagent_type: "kaneo-scribe"`, a cheap agent, and gather ticket context with ladder read agents, so Kaneo output stays out of this session.
<!-- END agent-config:kaneo -->
