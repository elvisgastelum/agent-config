package cli

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// guidePage is the Markdown page of a top-level command, a catalog item of any maturity, or both
// when they share the name; false when neither exists. It reads static data only, so every
// machine gets the same page.
func guidePage(name string) (string, bool) {
	path, c, rest, isCommand := commands.Find([]string{name})
	// `run x` finds run with x left over, which is not a page of its own.
	isCommand = isCommand && c.Name == name && len(rest) == 0
	it, isItem := catalog.Lookup(name)
	if !isCommand && !isItem {
		return "", false
	}
	var b strings.Builder
	b.WriteString("# " + name + "\n")
	if isCommand && isItem {
		fmt.Fprintf(&b, "\n`%s` is both a command and a catalog item.\n", name)
	}
	if isCommand {
		writeCommandPage(&b, path, c)
	}
	if isItem {
		writeItemPage(&b, it)
	}
	return b.String(), true
}

func writeCommandPage(b *strings.Builder, path string, c commands.Command) {
	fmt.Fprintf(b, "\n## Command `agi %s`\n\n%s.\nWhen to use it: %s.\n", path, c.Summary, c.When)
	if c.Unavailable {
		b.WriteString("Not available yet: this agi only answers that.\n")
	}
	if c.RuntimeRun {
		b.WriteString("A runtime runs it, from a hook, a setting or an MCP entry; an agent does not. Do not run it.\n")
	}
	b.WriteString(pageOwners(c) + "\n")
	if !c.Unavailable && !c.RuntimeRun {
		b.WriteString("\n" + pageAccess(c) + "\n")
	}
	r := registry[c.Name]
	writePageUsage(b, c, r)
	if r.flags != "" {
		b.WriteString("\n### Flags\n\n" + fenced(r.flags))
	}
	writePageSubs(b, c)
}

func pageOwners(c commands.Command) string {
	if c.Core() {
		return "Part of agi itself: no item needed."
	}
	s := "Comes with the item " + orList(quoted(c.Owners))
	if len(c.Owners) > 1 {
		s += "; one of them is enough"
	}
	return s + "."
}

// pageAccess says what an agent may do with the command, by the rules of the guide's overview.
func pageAccess(c commands.Command) string {
	var s string
	switch {
	case c.Name == commands.Run:
		s = "Alone it only lists, so run it freely; with a command after it, the mark of that command counts."
	case c.Name == commands.Guide:
		s = "[read-only]: run it freely, but not with `--serve` or `--epub`. Those two are for people, so use them only when the user asks: " +
			"`--serve` keeps running until it is stopped, and `--epub` writes a file."
	case c.Access == commands.Reads:
		s = "[read-only]: run it freely."
	case c.Access == commands.WritesPlans:
		s = "[writes plans]: changes only plans, in `.plans` or in the plan repo of the team, which agi then pushes. Reading a plan is free; change only the plan you are working on."
	case c.Name == "delegate":
		s = "[writes]: it starts another agent. Run it when the user asked for it, or when the rules of `model-ladder` say so, for work the user gave you."
	case c.Name == "uninstall" || c.Name == "self-update":
		s = "[writes]: run it only when the user asks for it, not even when a skill says so."
	default:
		s = "[writes]: run it only when the user asked for it, or a skill the user started says so."
	}
	if runnableSub(c.Subs, commands.Reads) {
		s += " Subcommands marked [read-only] run freely."
	}
	if runnableSub(c.Subs, commands.WritesPlans) {
		s += " Those marked [writes plans] change only plans."
	}
	if c.DryRun {
		s += " With `--dry-run` it shows its plan and changes nothing: run that first and show the plan."
	}
	return s
}

// runnableSub reports whether a subcommand at any depth that an agent can run has the access.
func runnableSub(subs []commands.Command, access commands.Access) bool {
	return slices.ContainsFunc(subs, func(c commands.Command) bool {
		return c.Access == access && !c.Unavailable && !c.RuntimeRun || runnableSub(c.Subs, access)
	})
}

// releaseInText is a release of agent-config named in a usage text. A page has no versions.
var releaseInText = regexp.MustCompile(`agent-config \d+(\.\d+)+`)

func writePageUsage(b *strings.Builder, c commands.Command, r registration) {
	prefix := agiPrefix(c)
	var u []string
	for _, l := range usageLines(r) {
		u = append(u, prefix+l.form)
		if l.text != "" {
			text := releaseInText.ReplaceAllString(l.text, "agent-config")
			u = append(u, "    "+strings.ReplaceAll(unwrap(text), "\n", "\n    "))
		}
	}
	b.WriteString("\n### Usage\n\n" + fenced(strings.Join(u, "\n")))
}

// usageLines is the usage lines of the registration, or the Use of its cobra command when it has none.
func usageLines(r registration) []usageLine {
	if len(r.usage) > 0 {
		return r.usage
	}
	return []usageLine{{form: r.build().Use}}
}

// agiPrefix is what stands before the name of the command.
func agiPrefix(c commands.Command) string {
	if c.Core() {
		return "agi "
	}
	return "agi " + commands.Run + " "
}

// unwrap joins the lines of a usage text, which wraps for a terminal. A line that starts with an option is an entry
// of its own and stays one.
func unwrap(text string) string {
	lines := strings.Split(text, "\n")
	out := lines[0]
	for _, line := range lines[1:] {
		if strings.HasPrefix(line, "--") {
			out += "\n" + line
		} else {
			out += " " + line
		}
	}
	return out
}

func writePageSubs(b *strings.Builder, c commands.Command) {
	if len(c.Subs) == 0 {
		return
	}
	// Naming the parent once keeps a page with many subcommands small.
	parent := agiPrefix(c) + c.Name
	fmt.Fprintf(b, "\n### Subcommands\n\nEach goes after `%s`.\n\n", parent)
	need := ""
	commands.Walk(func(path string, sub commands.Command) {
		words := strings.Fields(strings.TrimPrefix(path, commands.Run+" "))
		if len(words) < 2 || words[0] != c.Name || sub.Gone {
			return
		}
		// Fewer owners than the command: having the command does not mean having this one. The
		// line before a group of such subcommands says it once.
		n := ""
		if len(sub.Owners) < len(c.Owners) {
			n = "Needs the item " + orList(quoted(sub.Owners)) + ":"
		}
		if n != need {
			need = n
			if n == "" {
				n = "Needs no other item:"
			}
			b.WriteString(n + "\n")
		}
		fmt.Fprintf(b, "- `%s`: %s [%s]", strings.Join(words[1:], " "), sub.Summary, subMark(sub))
		if sub.Unavailable {
			b.WriteString(unavailableSuffix)
		}
		fmt.Fprintf(b, ", %s.\n", sub.When)
	})
}

func subMark(c commands.Command) string {
	m := "writes"
	switch c.Access {
	case commands.Reads:
		m = "read-only"
	case commands.WritesPlans:
		m = "writes plans"
	}
	if c.DryRun {
		m += ", --dry-run"
	}
	return m
}

func writeItemPage(b *strings.Builder, it catalog.Item) {
	fmt.Fprintf(b, "\n## Item `%s`\n\n%s: %s.\nWhen to use it: %s.\n",
		it.ID, it.Title, strings.TrimSuffix(it.Description, "."), strings.TrimSuffix(it.WhenToUse, "."))
	if m := it.EffectiveMaturity(); m != catalog.MaturityStable {
		fmt.Fprintf(b, "It needs the %s channel.\n", m)
	}
	runtimes := itemRuntimes(it)
	names := make([]string, len(runtimes))
	for i, r := range runtimes {
		names[i] = string(r)
	}
	b.WriteString("\n### Commands\n\n")
	writeItemCommands(b, it.ID)
	scope := "user scope, or one repository with `--project <dir>`"
	if it.UserOnly {
		scope = "user scope only (home config), `--project` is refused"
	}
	fmt.Fprintf(b, "\nScope: %s.\nRuntimes: %s.\n\n### Settings\n\n", scope, strings.Join(names, ", "))
	writeItemSettings(b, it)
	writeItemInstall(b, it.ID, len(names) > 1)
}

// itemRuntimes is the runtimes the item installs into.
func itemRuntimes(it catalog.Item) []tiers.Runtime {
	if it.Runtimes == nil {
		return tiers.Runtimes
	}
	return it.Runtimes
}

func writeItemCommands(b *strings.Builder, id string) {
	found := false
	for _, c := range commands.All() {
		if !slices.Contains(c.Owners, id) {
			continue
		}
		found = true
		fmt.Fprintf(b, "- `agi %s %s`: %s", commands.Run, c.Name, c.Summary)
		if c.Unavailable {
			b.WriteString(unavailableSuffix)
		}
		if c.RuntimeRun {
			b.WriteString(" (a runtime runs it, an agent does not)")
		}
		b.WriteString("\n")
	}
	if !found {
		b.WriteString("None.\n")
	}
}

func writeItemSettings(b *strings.Builder, it catalog.Item) {
	// The ladder has flags of its own instead of Settings.
	if it.ID == "model-ladder" {
		b.WriteString(fenced(ladderFlagSection))
		return
	}
	if len(it.Settings) == 0 {
		b.WriteString("None.\n")
	}
	for _, s := range it.Settings {
		fmt.Fprintf(b, "- `--%s <value>`: %s; %s", s.Flag, s.Message, catalog.SettingExample(s))
		if s.Default != "" {
			fmt.Fprintf(b, "; default %s", s.Default)
		}
		if s.OnlyWith != nil {
			fmt.Fprintf(b, "; only with `--%s %s`", s.OnlyWith.Key, s.OnlyWith.Value)
		}
		b.WriteString(".\n")
	}
}

func writeItemInstall(b *strings.Builder, id string, severalRuntimes bool) {
	fmt.Fprintf(b, "\n### Install and remove\n\n`agi install %s` and `agi uninstall %s`. "+
		"With `--dry-run` both show their plan and change nothing; outside a terminal both need `--yes`.", id, id)
	if severalRuntimes {
		b.WriteString(" `--runtime <id>` limits either to some runtimes.")
	}
	b.WriteString("\nInstall only when the user asked for it or a skill they started says so; uninstall only when the user asks.\n")
}

func fenced(text string) string { return "```text\n" + text + "\n```\n" }

func quoted(words []string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = "`" + w + "`"
	}
	return out
}
