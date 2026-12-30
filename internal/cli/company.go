package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/products"
)

// companyFlagsFor is the flags each company subcommand accepts (step 3 of the flag rule).
var companyFlagsFor = map[string][]string{
	"show": {"json"},
	"set":  {"path", "url-template", "remote"},
}

func init() {
	register("company", registration{
		build:       newCompanyCommand,
		refuseFlags: func(v flagValues) error { return refuseForProductsCommand(v, "company", companyFlags) },
		usage: []usageLine{
			{form: "company show [--json]", text: "show the company folder in the old products.json"},
		},
	})
}

func newCompanyCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "company",
		Short: "show the company folder in the old products.json",
		Args:  cobra.ArbitraryArgs,
		RunE:  runCompany,
	}
	useGlobalFlags(cmd)
	return cmd
}

func runCompany(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return usageErrorf("run company needs a subcommand: show or set")
	}
	sub, args := args[0], args[1:]
	allowed, ok := companyFlagsFor[sub]
	if !ok {
		return usageErrorf("unknown run company subcommand %q; expected show or set", sub)
	}
	v := newFlagValues(cmd)
	if err := refuseSubcommandFlags(v, "company", sub, allowed); err != nil {
		return err
	}
	if len(args) > 0 {
		return usageErrorf("run company %s takes no argument, got %q", sub, args[0])
	}
	if sub == "show" {
		return companyShow(cmd, v)
	}
	return usageErrorf("agi run company set is gone: %s, see docs/plan-repo.md", companyMoved)
}

// companyMoved says what took the place of the company folder.
const companyMoved = "sprint pages and the roadmap are in sprints/ of the plan repo of the team"

func companyShow(cmd *cobra.Command, v flagValues) error {
	path, f, err := loadProducts()
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if f.Company != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: the company folder in %s is the old place, and agi no longer changes it: %s\n", path, companyMoved)
	}
	if v.flag("json") {
		return writeJSON(out, struct {
			Path    string            `json:"path"`
			Company *products.Company `json:"company"`
		}{path, f.Company})
	}
	if f.Company == nil {
		_, err := fmt.Fprintln(out, "No company folder: "+companyMoved)
		return err
	}
	tpl := f.Company.URLTemplate
	if tpl == "" {
		tpl = "(not set)"
	}
	lines := []string{
		fmt.Sprintf("%-15s%s", "path:", f.Company.Path),
		fmt.Sprintf("%-15s%s", "url_template:", tpl),
	}
	if f.Company.Remote != "" {
		lines = append(lines, fmt.Sprintf("%-15s%s", "remote:", f.Company.Remote))
	}
	_, err = fmt.Fprintln(out, strings.Join(lines, "\n"))
	return err
}
