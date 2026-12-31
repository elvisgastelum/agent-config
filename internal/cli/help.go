package cli

import (
	"strings"

	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// The root usage text is, after its version line, helpIntro, the usage lines of the core commands
// from their registrations, the flag sections of install with --force, and exitCodesHelp.
const helpIntro = `Configure Claude Code, OpenCode, Codex and Pi from a catalog of abilities, such as
the model ladder (route reads and edits to the cheapest capable model: fast → balanced
→ deep), Kaneo work tracking, title-only commits, the /continue and /brief actions for
Kaneo or .plans store tickets, T3 Code integration, and a Claude Code status line.
Also installed as ` + "`" + `agi` + "`" + ` (short alias) and ` + "`" + `model-ladder` + "`" + ` (its name before 0.3.0).`

// The lines of the flag sections of the core commands, each one or more whole lines.
const (
	flagRuntime       = `  --runtime <id>                 claude | opencode | codex | pi (repeatable; default: saved, else detected)`
	ladderFlagSection = `Model ladder flags (` + "`" + `install model-ladder` + "`" + `; on a bare ` + "`" + `install` + "`" + ` they install the ladder too):
  --component <id>               agents | skill | instructions | read-guard | review-models (repeatable; default: saved, else all)
  --model <runtime>:<tier>=<id>  model for a rung, e.g. claude:fast=claude-haiku-5-5 (repeatable)
  --effort <runtime>:<tier>=<l>  low | medium | high, e.g. codex:deep=high (repeatable)
  --review <lens>=<tier>         rung for a Gentle AI review agent, e.g. review-risk=deep (repeatable)
  --min-lines <n>                read guard threshold (default 350)`
	flagYes       = `  --yes                          apply or uninstall without asking`
	flagDryRun    = `  --dry-run                      show the plan, write nothing`
	flagProject   = `  --project <dir>                catalog item: install into this repository instead of user scope`
	itemFlagLines = `  --url <base-url>               track in the mode kaneo: Kaneo base URL, e.g.
                                 https://kaneo.example.com (default: saved, else an existing
                                 kaneo MCP entry, else asked)
  --tracking <mode>              track: solo | shared | plan-repo | kaneo (default: saved, else solo)
  --design-design-led <mode>     design-source-of-truth: required | suggested | off per track
  --design-frontend <mode>       (defaults: design-led required, frontend and backend suggested,
  --design-backend <mode>        other off; default: saved, else these)
  --design-other <mode>
  --design-human-review <tracks> design-led | design-led,frontend | none (default design-led)`
	flagForce   = `  --force                        uninstall files even if they changed since install`
	flagJSON    = `  --json                         print one JSON document to stdout`
	flagsGlobal = `  -v, --version / -h, --help`
	flagsHelp   = `  -h, --help`
)

// flagSection is the lines under a Flags: heading.
func flagSection(lines ...string) string { return "Flags:\n" + strings.Join(lines, "\n") }

// installFlagSections is the flag sections of install, with beforeJSON before --json: the root
// help shows these, with the --force of uninstall.
func installFlagSections(beforeJSON ...string) string {
	other := append([]string{flagYes, flagDryRun, flagProject, itemFlagLines}, beforeJSON...)
	other = append(other, flagJSON, flagsGlobal)
	return flagSection(flagRuntime) + "\n\n" + ladderFlagSection + "\n\nOther flags:\n" + strings.Join(other, "\n")
}

const exitCodesHelp = `Exit codes: 0 ok, 1 a step failed, 2 usage error or refusal,
3 uninstall kept files you edited (re-run with --force) / delegate ended partial or escalate,
4 delegate refused: already running inside a agent-config delegated agent, 130 cancelled.`

// usageLine is one line of the help text: form is what follows `agent-config `, text its
// description, which may have several lines and may be empty.
type usageLine struct{ form, text string }

// bareUsage is the usage line of agi without a command.
var bareUsage = usageLine{form: "", text: "open the TUI (in a terminal)"}

// helpOrder is the core commands in the order the root help lists them.
var helpOrder = []string{"install", "catalog", "status", "uninstall", "doctor", "config", commands.Guide, "self-update", finishUpgradeCommand, commands.Run}

// descriptionColumn is where the descriptions of the usage lines start.
const descriptionColumn = 35

// writeUsage writes the usage lines, each form after prefix.
func writeUsage(b *strings.Builder, prefix string, lines []usageLine) {
	indent := strings.Repeat(" ", descriptionColumn)
	for _, l := range lines {
		head := "  agent-config " + prefix + l.form
		b.WriteString(head)
		if l.text != "" {
			if len(head) < descriptionColumn {
				b.WriteString(indent[len(head):])
			} else {
				b.WriteString("\n" + indent)
			}
			b.WriteString(strings.ReplaceAll(l.text, "\n", "\n"+indent))
		}
		b.WriteString("\n")
	}
}

// helpText is the root usage text, headed by the program version.
func helpText() string {
	lines := []usageLine{bareUsage}
	for _, name := range helpOrder {
		lines = append(lines, registry[name].usage...)
	}
	var usage strings.Builder
	writeUsage(&usage, "", lines)
	// The root help keeps the indent it always had: these two lines are one column to the left.
	indent := "\n" + strings.Repeat(" ", descriptionColumn)
	old := strings.NewReplacer(
		indent+"--branch <name>", indent[:len(indent)-1]+"--branch <name>",
		indent+"and Go;", indent[:len(indent)-1]+"and Go;",
	)
	return "agent-config " + version.Version + "\n" + helpIntro + "\n\nUsage:\n" + old.Replace(usage.String()) +
		"\n" + installFlagSections(flagForce) + "\n\n" + exitCodesHelp
}

// runHelpText is the usage text of `agi run`, with name "", and of the item command name under it.
func runHelpText(name string) string {
	var b strings.Builder
	b.WriteString("agent-config " + version.Version + "\nUsage:\n")
	if name == "" {
		writeUsage(&b, "", registry[commands.Run].usage)
	} else {
		r := registry[name]
		lines := r.usage
		if len(lines) == 0 {
			cmd := r.build()
			lines = []usageLine{{form: cmd.Use, text: cmd.Short}}
		}
		writeUsage(&b, commands.Run+" ", lines)
		_, c, _, _ := commands.Find([]string{name})
		b.WriteString("\nComes with the item " + orList(c.Owners) + ".\n")
		if r.flags != "" {
			b.WriteString("\n" + r.flags + "\n")
		}
	}
	b.WriteString("\n" + exitCodesHelp)
	return b.String()
}
