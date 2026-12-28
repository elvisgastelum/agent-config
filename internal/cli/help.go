package cli

import (
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// helpIntro, coreUsage, coreFlags, exitCodesHelp and the parts that the item commands register
// make up the usage text the TS CLI prints for every --help, after its version line.
const helpIntro = `Configure Claude Code, OpenCode, Codex and Pi from a catalog of abilities, such as
the model ladder (route reads and edits to the cheapest capable model: fast → balanced
→ deep), Kaneo work tracking, title-only commits, the /continue and /brief actions for
Kaneo or .plans store tickets, T3 Code integration, and a Claude Code status line.
Also installed as ` + "`" + `agi` + "`" + ` (short alias) and ` + "`" + `model-ladder` + "`" + ` (its name before 0.3.0).`

// coreUsage is the usage lines of the core commands.
const coreUsage = `  agent-config                     open the TUI (in a terminal)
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
  agent-config self-update         update agent-config itself (--dry-run only checks);
                                   ` + "`" + `agent-config update` + "`" + ` and ` + "`" + `agi u` + "`" + ` are the same command
                                   --channel stable|development|experimental switches the channel
                                   --line main|gueyp switches the release line
                                  --branch <name> builds that branch here, unsigned, with git
                                  and Go; --checkout <path> takes it from a local checkout
                                   --restore brings back the version, configuration and items
                                   from before the last update or switch, without a download`

// coreFlags is the flag sections of the core commands.
const coreFlags = `Flags:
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
  -v, --version / -h, --help`

const exitCodesHelp = `Exit codes: 0 ok, 1 a step failed, 2 usage error or refusal,
3 uninstall kept files you edited (re-run with --force) / delegate ended partial or escalate,
4 delegate refused: already running inside a agent-config delegated agent, 130 cancelled.`

// usageLine is one line of the help text: form is what follows `agent-config `, text its
// description, which may have several lines and may be empty.
type usageLine struct{ form, text string }

// runUsage is the usage lines of `agi run`.
var runUsage = []usageLine{
	{form: "run", text: "list the commands of your installed items"},
	{form: "run <command>", text: "run one of them, e.g. `agi run plan`; `agi run <command> --help`\n" +
		"shows its options"},
}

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
	var b strings.Builder
	b.WriteString("agent-config " + version.Version + "\n" + helpIntro + "\n\nUsage:\n" + coreUsage + "\n")
	writeUsage(&b, "", runUsage)
	var sections []string
	for _, c := range commands.All() {
		r := registry[c.Name]
		if c.Core() || !r.oldName {
			continue
		}
		writeUsage(&b, "", r.usage)
		if r.flags != "" && !slices.Contains(sections, r.flags) {
			sections = append(sections, r.flags)
		}
	}
	for _, section := range append([]string{coreFlags}, sections...) {
		b.WriteString("\n" + section + "\n")
	}
	b.WriteString("\n" + exitCodesHelp)
	return b.String()
}

// runHelpText is the usage text of `agi run`, with name "", and of the item command name under it.
func runHelpText(name string) string {
	var b strings.Builder
	b.WriteString("agent-config " + version.Version + "\nUsage:\n")
	if name == "" {
		writeUsage(&b, "", runUsage)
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
