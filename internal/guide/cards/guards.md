# Guards: what a hook refuses and what to do then

A guard is a hook that checks a tool call before it runs. Guards run only in Claude Code; other
runtimes get their rules as text.

## What blocks what

By the item that brings it:

- `planning`: during `/planning`, writes outside `.plans/`, but for the Markdown texts of plan records in the
  plan repo, and shell commands not on its list.
- `prd`: during `/prd`, any write but edits of PRDs that exist in the plan repo, `agi run prd new` and
  `agi run prd remove`; git may only read.
- `sprint`: during `/sprint`, any write but edits of sprint pages, the roadmap and PRDs that exist in the
  plan repo, and `agi run sprint` commands; git may only read.
- All three also refuse the tools of the `agi` MCP server that write, such as `claim`.
- `commit`: always, a commit with a body, a trailer or a heredoc.
- `brief`: always, an incomplete brief, or an agent on the wrong rung for its `Phase:` line.
- `model-ladder`: always, reading a whole long text file (350 lines by default) in the main session.

`agi catalog` shows which of these are installed.

## When a call is refused

1. Read the whole refusal: it says what was refused and mostly which form to use.
2. Use that form. Examples:
   - a commit: `git commit -m "fix(cli): one line"`
   - a long file: ask a read agent, or read only a range with offset and limit
   - `a; b` while planning: join with `&&`, or make one call per command
3. No form fits? Stop. Tell the user what you wanted to do and what the guard said.

Never work around a guard: no other tool or script for the same write, no edited hook or
setting, no switching it off, no uninstall of its item.

## Leave a mode

`/planning`, `/prd` and `/sprint` stay on after `/compact`, and you cannot end them yourself. Ask
the user to start a fresh session, for example: "The plan is written. Please run `/clear`, then
`/continue`." The other guards have no mode to leave.
