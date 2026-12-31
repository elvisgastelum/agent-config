# Troubleshooting: when agi or an item does not work

## Look first

Run these before you change anything. They only report, but on the way the first one after a package
manager upgrade writes the installed items again (page updates; `agi catalog` never does), and each
one syncs the team's plan repo if the repository is connected to one.

- `agi doctor` checks the runtimes and the tools agi needs, and says what is missing.
- `agi status` lists each installed file and setting and whether it changed since the install.
- `agi config` prints the saved choices and the path of their file.
- `agi catalog` shows which items are installed, and where.

## A command does not run

These two exit 2, and the message names the command to use.

- Its item is not installed: `agi run sprint next` needs the item `sprint`. Tell the user what it
  would add and let them decide on `agi install sprint --yes`. An item installed only in a project
  counts in that project.
- It is an old name: item commands moved under `run`. Use `agi run query` where an old
  text has `query` right after `agi`. If a skill of agi shows the old name, its files are old: the
  user can write them again with `agi install`.

Another case exits 2: `agi run sprint`, `claim`, `inbox` and `agi run prd new` need a repository
connected to a plan repo. The user connects it: `agi guide plan-repo`.

`agi run` lists the item commands that work here.

## Nothing changed after an install

A running session keeps the skills, agents and hooks it started with. Ask the user to
restart it, for example: "The item `commit` is installed. Please restart this session to load it."

## An uninstall kept files

Exit 3 means the uninstall left files or settings that someone edited after the install, and listed
them. That is not a failure. Show the user the list and ask what to do with the edits. Only when they
say to delete them, run it again with `--force`, for example `agi uninstall commit --force --yes`.

More: `agi guide scopes`, `agi guide updates`, `agi guide guards`.
