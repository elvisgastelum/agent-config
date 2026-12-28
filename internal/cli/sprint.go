package cli

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/sprint"
)

// sprintNow is the clock `run sprint next` takes the year from; tests override it.
var sprintNow = time.Now

// sprintStdinIsTerminal tells whether `run sprint tally` stdin is a terminal; tests override it.
var sprintStdinIsTerminal = isTerminal

// sprintSubcommands maps each sprint subcommand to its runner.
var sprintSubcommands = map[string]func(cmd *cobra.Command, v flagValues) error{
	"next":  sprintNext,
	"tally": sprintTally,
}

func init() {
	register("sprint", registration{
		build: newSprintCommand,
		usage: []usageLine{
			{form: "sprint next [--json]", text: "print the next sprint page label (sprint-YYYY-NN) and where its\n" +
				"capacity comes from"},
			{form: "sprint tally [--json]", text: "read the tasks JSON on stdin and print the sprint points done\n" +
				"and in progress"},
		},
	})
}

func newSprintCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sprint",
		Short: "name the next sprint page and tally the points of a sprint",
		Args:  cobra.ArbitraryArgs,
		RunE:  runSprint,
	}
	useGlobalFlags(cmd)
	return cmd
}

func runSprint(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return usageErrorf("run sprint needs a subcommand: next or tally")
	}
	sub, args := args[0], args[1:]
	run, ok := sprintSubcommands[sub]
	if !ok {
		return usageErrorf("unknown run sprint subcommand %q; expected next or tally", sub)
	}
	v := newFlagValues(cmd)
	if err := refuseSubcommandFlags(v, "sprint", sub, []string{"json"}); err != nil {
		return err
	}
	if len(args) > 0 {
		return usageErrorf("run sprint %s takes no argument, got %q", sub, args[0])
	}
	return run(cmd, v)
}

func sprintNext(cmd *cobra.Command, v flagValues) error {
	_, f, err := loadProducts()
	if err != nil {
		return err
	}
	if f.Company == nil {
		return failure(errors.New("no company location; set one with: agent-config run company set --path <dir>"))
	}
	pages, err := sprint.ReadPages(f.Company.Path)
	if err != nil {
		return failure(err)
	}
	res, err := sprint.Next(pages, sprintNow().Year())
	if err != nil {
		return failure(err)
	}
	out := cmd.OutOrStdout()
	if v.flag("json") {
		return writeJSON(out, struct {
			Label       string          `json:"label"`
			CompanyPath string          `json:"company_path"`
			Capacity    sprint.Capacity `json:"capacity"`
		}{res.Label, f.Company.Path, res.Capacity})
	}
	c := res.Capacity
	if c.Points == nil {
		_, err = fmt.Fprintf(out, "%s\ncapacity: estimate (%d of 3 sprint pages with velocity)\n", res.Label, len(c.Pages))
		return err
	}
	parts := make([]string, len(c.Pages))
	for i, p := range c.Pages {
		parts[i] = fmt.Sprintf("%s: %d", p.Label, p.VelocityDone)
	}
	_, err = fmt.Fprintf(out, "%s\ncapacity: mean of last 3: %s points (%s)\n", res.Label,
		strconv.FormatFloat(*c.Points, 'f', 1, 64), strings.Join(parts, ", "))
	return err
}

func sprintTally(cmd *cobra.Command, v flagValues) error {
	in := cmd.InOrStdin()
	if sprintStdinIsTerminal(in) {
		return usageErrorf("run sprint tally reads its JSON from stdin; pipe it in")
	}
	data, err := io.ReadAll(in)
	if err != nil {
		return failure(err)
	}
	input, err := sprint.ParseTallyInput(strings.NewReader(string(data)))
	if err != nil {
		return failure(err)
	}
	res, err := sprint.Tally(input)
	if err != nil {
		return failure(err)
	}
	out := cmd.OutOrStdout()
	if v.flag("json") {
		return writeJSON(out, res)
	}
	_, err = io.WriteString(out, res.Text())
	return err
}
