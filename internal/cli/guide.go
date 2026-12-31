package cli

import (
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/guide"
	"github.com/elvisgastelum/agent-config/internal/guide/card"
	"github.com/elvisgastelum/agent-config/internal/guide/cards"
	"github.com/elvisgastelum/agent-config/internal/guide/serve"
	"github.com/elvisgastelum/agent-config/internal/guide/web"
	"github.com/elvisgastelum/agent-config/internal/guide/workflows"
)

// guideList is the word that lists the pages instead of naming one.
const guideList = "list"

func init() {
	register(commands.Guide, registration{
		build:       newGuideCommand,
		ownArgs:     true,
		noSync:      true,
		skipReapply: true,
		usage: []usageLine{
			{form: "guide", text: "print the overview"},
			{form: "guide list", text: "list every page"},
			{form: "guide <name>", text: "print one page: a command, an item, a workflow or a concept"},
			{form: "guide --serve [--port=<n>]", text: fmt.Sprintf("open the guide for people in your browser, until you press\n"+
				"Ctrl+C; on port %d, or a free one when it is taken", serve.DefaultPort)},
			{form: "guide --epub[=<file>] [--force]", text: "write the guide for people as an EPUB for an e-reader:\n" +
				web.EPUBName + " in this folder, or <file>;\n" +
				"a file that is there stays, unless you add --force"},
		},
		flags: flagSection(flagsHelp),
	})
}

// guideOptions are the options of `agi guide` as typed.
type guideOptions struct {
	serve, force bool
	port         portValue
	epub         string
}

// portValue is what stands after --port. A --help there still asks for the help, also when another --port
// follows: the guards let every call of guide with --help pass.
type portValue struct {
	typed string
	help  bool
}

func (p *portValue) String() string { return p.typed }
func (p *portValue) Type() string   { return "string" }

func (p *portValue) Set(s string) error {
	if s == "--help" || s == "-h" {
		p.help = true
	} else {
		p.typed = s
	}
	return nil
}

// newGuideCommand is `agi guide`.
func newGuideCommand() *cobra.Command {
	var o guideOptions
	cmd := &cobra.Command{
		Use:  "guide [list | <name>]",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error { return runGuide(cmd, o, args) },
	}
	fs := cmd.Flags()
	fs.BoolVar(&o.serve, "serve", false, "open the guide for people in your browser, until you press Ctrl+C")
	fs.Var(&o.port, "port", fmt.Sprintf("with `--serve`: use exactly this port, from 1 to 65535 (default: %d, or a free one when it is taken)", serve.DefaultPort))
	fs.StringVar(&o.epub, "epub", "", "write the guide for people as an EPUB for an e-reader: `"+web.EPUBName+"` in the current folder, or the file you name with `--epub=<file>`")
	fs.Lookup("epub").NoOptDefVal = web.EPUBName
	fs.BoolVar(&o.force, "force", false, "with `--epub`: replace the file when it is there already")
	return cmd
}

// runGuide is a call of `agi guide`: a page for agents, or with an option the guide for people.
func runGuide(cmd *cobra.Command, o guideOptions, args []string) error {
	toFile, port := cmd.Flags().Changed("epub"), cmd.Flags().Changed("port")
	switch {
	case o.port.help:
		return cmd.Help()
	case o.serve && toFile:
		return usageErrorf("--serve and --epub do not go together; type `agi guide --serve` or `agi guide --epub`")
	case port && !o.serve:
		return usageErrorf("--port goes only with --serve; type `agi guide --serve --port=<n>`")
	case o.force && !toFile:
		return usageErrorf("--force goes only with --epub; type `agi guide --epub --force`")
	case o.serve && len(args) > 0:
		return usageErrorf("--serve shows the whole guide and takes no page name; type `agi guide --serve`, or `agi guide %s` to print that page", strings.Join(args, " "))
	case toFile && len(args) > 0:
		return usageErrorf("--epub writes the whole guide and takes no page name; type `agi guide --epub`, or `agi guide --epub=<file>` to name the file")
	case toFile && o.epub == "":
		return usageErrorf("--epub= names no file; type `agi guide --epub`, or `agi guide --epub=<file>`")
	case o.serve:
		return serveGuide(cmd, o.port.typed, port)
	case toFile:
		return writeGuide(cmd, o)
	}
	return printGuide(cmd, args)
}

// printGuide prints the page that args name.
func printGuide(cmd *cobra.Command, args []string) error {
	text, ok, err := resolveGuide(args)
	if err != nil {
		return err
	}
	if !ok {
		names, err := guidePageNames()
		if err != nil {
			return err
		}
		return usageErrorf("no guide page %q; `agi guide list` describes the pages: %s",
			strings.Join(args, " "), strings.Join(names, ", "))
	}
	_, _ = fmt.Fprint(cmd.OutOrStdout(), text)
	return nil
}

// runServer is a seam for tests.
var runServer = serve.Run

// serveGuide shows the guide for people as a website until the person stops it. Without an exact port it takes
// the default one or a free one.
func serveGuide(cmd *cobra.Command, port string, exact bool) error {
	var number uint64
	if exact {
		var err error
		// serve.Run reads port 0 as "any", so it is no exact port.
		if number, err = strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return usageErrorf("--port takes a number from 1 to 65535, not %q; type for example `agi guide --serve --port=8080`", port)
		}
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	site, err := GuideSite(thisBuild())
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	return runServer(ctx, serve.Options{Files: site, Port: int(number), Out: out, Terminal: isTerminal(out)})
}

// writeGuide writes the guide for people to the file that --epub names.
func writeGuide(cmd *cobra.Command, o guideOptions) error {
	b, err := GuideBook()
	if err != nil {
		return err
	}
	agiVersion, date := thisBuild()
	data, err := guideEPUB(b, agiVersion, date)
	if err != nil {
		return err
	}
	path, err := saveEPUB(o.epub, data, o.force)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Wrote %s\n", path)
	return nil
}

// resolveGuide is what `agi guide <words>` prints; false when the words name no page.
func resolveGuide(words []string) (string, bool, error) {
	if len(words) == 0 {
		return guide.Text(), true, nil
	}
	if len(words) == 1 {
		if words[0] == guideList {
			text, err := guideIndex()
			return text, err == nil, err
		}
		flows, concepts, err := guideCards()
		if err != nil {
			return "", false, err
		}
		for _, c := range slices.Concat(flows, concepts) {
			if c.Name == words[0] {
				return c.Text, true, nil
			}
		}
		if p, ok := guidePage(words[0]); ok {
			return p, true, nil
		}
		if to, renamed := catalog.Renamed(words[0]); renamed {
			p, ok := guidePage(to)
			return renamedNote(words[0], to) + p, ok, nil
		}
	}
	// A command path, such as `run plan new`, is on the page of its top command.
	path, _, rest, ok := commands.Find(words)
	if !ok || len(rest) > 0 {
		return "", false, nil
	}
	p, ok := guidePage(topName(path))
	return p, ok, nil
}

// renamedNote is the line above the page of an item that the reader named by its old id.
func renamedNote(old, item string) string {
	command := "agi install " + item
	for flag, value := range catalog.ModeFlags(old) {
		command += " --" + flag + " " + value
	}
	return fmt.Sprintf("The item `%s` is now `%s`: `%s`.\n\n", old, item, command)
}

// topName is the name of the top command of a command path: `run plan new` is plan.
func topName(path string) string {
	fields := strings.Fields(path)
	if len(fields) > 1 && fields[0] == commands.Run {
		fields = fields[1:]
	}
	return fields[0]
}

func guideCards() (flows, concepts []card.Card, err error) {
	if flows, err = workflows.Cards(); err != nil {
		return nil, nil, err
	}
	if concepts, err = cards.Load(); err != nil {
		return nil, nil, err
	}
	return flows, concepts, nil
}

// guidePageNames is every name that has a page, each once.
func guidePageNames() ([]string, error) {
	flows, concepts, err := guideCards()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, c := range slices.Concat(flows, concepts) {
		names = append(names, c.Name)
	}
	for _, c := range commands.All() {
		names = append(names, c.Name)
	}
	for _, it := range catalog.All() {
		if !slices.Contains(names, it.ID) {
			names = append(names, it.ID)
		}
	}
	return names, nil
}

// guideIndex is the page of `agi guide list`. It has items of every maturity, so the list is the
// same on every machine.
func guideIndex() (string, error) {
	concepts, err := cards.Load()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("Read a page with `agi guide <name>`; `agi guide` alone prints the overview.\n")
	line := func(name, summary string) { fmt.Fprintf(&b, "- `%s`: %s\n", name, summary) }

	b.WriteString("\n## Workflows\n\n")
	for _, e := range workflows.Index() {
		line(e.Page, e.Summary)
	}
	b.WriteString("\n## Concepts\n\n")
	for _, c := range concepts {
		line(c.Name, c.Summary)
	}

	b.WriteString("\n## Commands\n\n")
	var named []string
	for _, c := range commands.All() {
		s := c.Summary
		if c.Unavailable {
			s += unavailableSuffix
		}
		if c.RuntimeRun {
			s += " (a runtime runs it, an agent does not)"
		}
		if _, ok := catalog.Lookup(c.Name); ok {
			s += " (also an item)"
		}
		named = append(named, c.Name)
		line(c.Name, s)
	}

	b.WriteString("\n## Items\n\n")
	for _, it := range catalog.All() {
		if slices.Contains(named, it.ID) {
			continue
		}
		s := it.Title
		if m := it.EffectiveMaturity(); m != catalog.MaturityStable {
			s += fmt.Sprintf(" (needs the %s channel)", m)
		}
		line(it.ID, s)
	}
	return b.String(), nil
}
