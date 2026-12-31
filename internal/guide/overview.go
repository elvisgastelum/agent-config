// Package guide renders the guide of agi.
package guide

import (
	"fmt"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
)

// Workflow is one line of the Workflows section.
type Workflow struct {
	Page, Summary string // Page is the page to read
	Item          string // the id of the catalog item it needs
}

const head = `---
name: agi
description: Use before you run an agi (agent-config) command that no loaded skill gives, to pick a workflow for planning, delegating or tracking work with agents, or to see which agi commands and catalog items exist.
---

# agi

agi (agent-config) sets up coding agents from a catalog of items: skills, agents, hooks and commands. Before you use a name below, read its page with ` + "`agi guide <name>`; `agi guide list`" + ` lists every page.

## Workflows

Each line has the page to read, what it teaches and the item it needs.

`

const commandsHead = `
## Commands

The mark in brackets says what a command may change:

- [read-only]: run it freely.
- [writes]: run it only when the user asked for it, or a skill the user started says so. With [writes, --dry-run], run it with ` + "`--dry-run`" + ` first and show the plan.
- [writes*]: the same, but some subcommands only read, and those run freely; the page says which.
- [writes plans]: changes only plans, in ` + "`.plans`" + ` or in the plan repo of the team, which agi then pushes. Reading a plan is free; change only the plan you are working on.
- ` + "`agi run`" + ` alone only lists, so run it freely; with a command after it, the mark of that command counts.
- Run ` + "`agi run delegate`" + `, which starts another agent, also when the rules of ` + "`model-ladder`" + ` say so, for work the user gave you.
- Never run ` + "`agi uninstall` or `agi self-update`" + ` on your own, not even when a skill says so: the user must ask for it.
- ` + "`agi guide --serve` and `agi guide --epub`" + ` are for people: run them only when the user asks for it. The first keeps a server running, the second writes a file.

A command with items in parentheses works only when one of them is installed. ` + "`agi run`" + ` lists the commands installed here.

`

const itemsHead = `
## Items

What to install when. ` + "`agi catalog`" + ` shows which are installed here; ` + "`agi install <item>`" + ` adds one.

`

// Overview is the page of `agi guide`, also the text of an installed skill.
func Overview(workflows []Workflow) string {
	return overview(workflows, commands.All(), catalog.Items())
}

func overview(workflows []Workflow, cmds []commands.Command, items []catalog.Item) string {
	var b strings.Builder
	b.WriteString(head)
	for _, w := range workflows {
		fmt.Fprintf(&b, "- `%s`: %s (`%s`)\n", w.Page, w.Summary, w.Item)
	}
	b.WriteString(commandsHead)
	for _, c := range cmds {
		if c.RuntimeRun || c.Unavailable {
			continue
		}
		path, owners := c.Name, ""
		if !c.Core() {
			path, owners = commands.Run+" "+c.Name, " ("+strings.Join(c.Owners, ", ")+")"
		}
		fmt.Fprintf(&b, "- `agi %s`: %s [%s]%s\n", path, c.Summary, mark(c), owners)
	}
	b.WriteString(itemsHead)
	for _, it := range items {
		fmt.Fprintf(&b, "- `%s`: %s\n", it.ID, it.WhenToUse)
	}
	return b.String()
}

// mark says what the command may change.
func mark(c commands.Command) string {
	switch c.Access {
	case commands.Reads:
		return "read-only"
	case commands.WritesPlans:
		return "writes plans"
	}
	m := "writes"
	if someRead(c.Subs) {
		m += "*"
	}
	if c.DryRun {
		m += ", --dry-run"
	}
	return m
}

// someRead reports whether a subcommand at any depth that an agent can run only reads.
func someRead(subs []commands.Command) bool {
	return slices.ContainsFunc(subs, func(c commands.Command) bool {
		return c.ReadOnly() && !c.Unavailable && !c.RuntimeRun || someRead(c.Subs)
	})
}
