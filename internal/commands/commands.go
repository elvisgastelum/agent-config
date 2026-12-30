// Package commands is the command table: every agi command with the catalog items that own it
// and what running it may write. The cli package binds the handlers, and the guards and the
// texts can decide from the table without importing a handler, an item or the plan store, so
// this package imports nothing of agi.
package commands

import (
	"slices"
	"strings"
)

// Run is the command that lists and runs item commands, and the word they go under:
// `agi run plan progress`.
const Run = "run"

// Guide is the command that prints the guide of agi. Without options it only prints embedded texts, so
// every guard lets it pass. Its options are for people, one starts a server and one writes a file, so they
// are no ReadFlags and every guard refuses them.
const Guide = "guide"

// MaxSummary and MaxWhen are the most bytes of a command's Summary and When. Each is one line, so
// a help list or a menu stays short.
const (
	MaxSummary = 60
	MaxWhen    = 50
)

// Access is what running a command may change. It covers the command's own work, not the
// one-time upkeep agi may do on the way:
//   - the start-up re-apply (startup.Reapply);
//   - the move of a legacy configuration layout (migrate.LegacyLayout);
//   - what a query of a plan does first (planstore.Query), also for plan progress: it upgrades a
//     plan.sqlite that an older agi wrote, and adds the lines .plans/.gitignore lacks when it
//     builds the cache of a JSON plan;
//   - the sync of the plan repo around the command, in a repository connected to one (syncBefore in
//     the cli package), which shares what is there already. Guide does none.
type Access int

const (
	// Unmarked is the zero value: a command that nobody marked. It is never read-only, and a
	// test fails for it.
	Unmarked Access = iota
	// Reads changes nothing but the local plan cache, which git ignores.
	Reads
	// WritesPlans writes only the .plans store, once a guard has checked the folder (see InRepo)
	// and the --out of plan export.
	WritesPlans
	// WritesPages makes or removes a page of the plan repo, or puts tickets into a sprint, which the sync after the
	// command shares. Only the
	// guard of an item that owns the command lets it pass.
	WritesPages
	// Writes may change anything else: files, a remote, or whatever a program it starts does.
	Writes
)

// Command is one entry of the table.
type Command struct {
	// Name is the command's own word, such as "progress".
	Name string
	// Summary says what the command does, in one line of at most MaxSummary bytes.
	Summary string
	// When says when to use the command, in one line of at most MaxWhen bytes. It reads after
	// "When to use it: ", and after a comma behind a subcommand.
	When string
	// Owners are the ids of the catalog items that declare the command: it is available when any
	// of them is installed. Empty on a top-level command means a core command, which is always
	// available and stays outside `agi run`; empty on a subcommand means its parent's owners,
	// which Walk and Find fill in. A subcommand's owners are always among its parent's.
	Owners []string
	// Access is the read-only mark. The mark of a command with Subs answers for a call that
	// names none of them, so it is Writes: an unknown subcommand is never read-only.
	Access Access
	// ReadFlags are the long options, without dashes, that keep a command that Reads read-only.
	// A guard refuses any other option except --help.
	ReadFlags []string
	// Operands says that a command that Reads takes words after it, such as a file or an id, and
	// only reads them. A guard refuses any word after a command that Reads without it.
	Operands bool
	// NoReapply says the command starts without the start-up re-apply, so a command that Reads
	// with it writes no installed file. It matches skipReapply in the cli package.
	NoReapply bool
	// OwnArgs says the command parses its own arguments: a --help after one of its options may be
	// that option's value, and then the command runs. It matches ownArgs in the cli package.
	OwnArgs bool
	// InRepo says the command runs git in the repository of the working folder or of --project,
	// so a guard checks that folder also when the command Reads.
	InRepo bool
	// NoOldName says the top-level item command came after `agi run`, so it never had a name
	// without `run` that the cli has to refuse with the new one.
	NoOldName bool
	// DryRun says the command honors --dry-run: it shows its plan and changes no file. The other
	// core commands but run accept the flag and do not act on it.
	DryRun bool
	// RuntimeRun says only an agent runtime runs the command, from a hook, a setting or an MCP
	// entry; an agent or a person does not.
	RuntimeRun bool
	// Unavailable says the command only answers that it is not available yet. A command with Subs
	// is marked when all its subcommands are.
	Unavailable bool
	// Gone says the subcommand was removed: it only answers what took its place and changes nothing.
	// The guide does not list it.
	Gone bool
	// Subs are the subcommands, at any depth.
	Subs []Command
}

// ReadOnly reports whether the command is marked as one that only reads.
func (c Command) ReadOnly() bool { return c.Access == Reads }

// Core reports whether the command belongs to agi itself instead of to catalog items.
func (c Command) Core() bool { return len(c.Owners) == 0 }

// Walk calls visit for every command, a parent before its subcommands, with the full path of the
// command after `agi`, such as "catalog" or "run plan progress".
func Walk(visit func(path string, c Command)) {
	var walk func(prefix string, list []Command)
	walk = func(prefix string, list []Command) {
		for _, c := range list {
			visit(prefix+c.Name, c)
			walk(prefix+c.Name+" ", inherit(c))
		}
	}
	for _, c := range All() {
		prefix := ""
		if !c.Core() {
			prefix = Run + " "
		}
		walk(prefix, []Command{c})
	}
}

// Find returns the command that the first words of args name, its full path and the words after
// it. Item commands are found with and without the leading `run`: the short form is how the cli
// recognizes an old name; core commands only without it. A `run` that no item command follows is the
// run command itself, with the other words left over. Args must start with the command: the caller
// strips the options before it. An option between a command and its subcommand hides the
// subcommand, and the parent answers. Aliases such as `agi i` are not found.
func Find(args []string) (path string, c Command, rest []string, ok bool) {
	all := args
	underRun := len(args) > 0 && args[0] == Run
	if underRun {
		args = args[1:]
	}
	var words []string
	for list := All(); len(args) > 0; list = inherit(c) {
		i := slices.IndexFunc(list, func(c Command) bool { return c.Name == args[0] })
		if i < 0 {
			break
		}
		c, ok = list[i], true
		words, args = append(words, c.Name), args[1:]
	}
	if underRun && (!ok || c.Core()) {
		list := All()
		i := slices.IndexFunc(list, func(c Command) bool { return c.Name == Run })
		return Run, list[i], all[1:], true
	}
	if !ok {
		return "", Command{}, nil, false
	}
	if !c.Core() {
		words = append([]string{Run}, words...)
	}
	return strings.Join(words, " "), c, args, true
}

// inherit returns c's subcommands with c's owners on those that name none.
func inherit(c Command) []Command {
	subs := slices.Clone(c.Subs)
	for i := range subs {
		if len(subs[i].Owners) == 0 {
			subs[i].Owners = c.Owners
		}
	}
	return subs
}
