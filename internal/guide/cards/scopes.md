# Scopes: user config or one repository

An item is installed at user scope or in one project, and it can be in both. Install or remove one
only when the user asks. Preview with `--dry-run`; outside a terminal the real run needs `--yes`.

## User scope

`agi install commit` writes to the config folders of the runtimes, such as `~/.claude` (skills,
agents, `settings.json`, `CLAUDE.md`). The item then works in every repository of this user, and
no repository changes.

## Project scope

`agi install commit --project <dir>` writes into that folder: `.claude/` and `CLAUDE.md` for
Claude Code, `AGENTS.md` and folders such as `.opencode/`, `.codex/`, `.agents/` or `.pi/` for the
others. `mcp-server`, and `track` for a plan repo or Kaneo, also write `.mcp.json` or `opencode.json`; `track` sets `tracking` in
`.plans/settings.json`. Commit those files to share the item with the team; each teammate needs `agi` too.
Give the root of the repository: agi uses the folder as given.

At both scopes the saved choice is in `~/.config/agent-config/config.json` and the list of written
files in `~/.local/state/agent-config`. Never edit them by hand.

## User only

`model-ladder`, `statusline`, `bypass-permissions`, `fix-claude-code-permissions` and `guide` exist
only at user scope. With `--project` their install is refused: run it again without, for example
`agi install statusline`, if the user wants it for every repository.

## See and remove

- `agi catalog` lists the items with each place one is installed, user and projects together. It
  takes no `--project`.
- `agi uninstall commit --project <dir>` removes only the copy in that project.
- `agi uninstall commit` removes only the user copy.
- `agi uninstall` without an item removes everything, projects included.
