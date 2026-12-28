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
		oldName:     true,
		refuseFlags: func(v flagValues) error { return refuseForProductsCommand(v, "company", companyFlags) },
		usage: []usageLine{
			{form: "company show [--json]", text: "show the company location in products.json"},
			{form: "company set [--path <dir>] [--url-template <tpl>] [--remote <url>]", text: ""},
		},
		flags: productsCompanyFlags,
	})
}

func newCompanyCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "company",
		Short: "show or set the company location in products.json",
		Args:  cobra.ArbitraryArgs,
		RunE:  runCompany,
	}
	useGlobalFlags(cmd)
	return cmd
}

func runCompany(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return usageErrorf("company needs a subcommand: show or set")
	}
	sub, args := args[0], args[1:]
	allowed, ok := companyFlagsFor[sub]
	if !ok {
		return usageErrorf("unknown company subcommand %q; expected show or set", sub)
	}
	v := newFlagValues(cmd)
	if err := refuseSubcommandFlags(v, "company", sub, allowed); err != nil {
		return err
	}
	if len(args) > 0 {
		return usageErrorf("company %s takes no argument, got %q", sub, args[0])
	}
	if sub == "show" {
		return companyShow(cmd, v)
	}
	return companySet(cmd, v)
}

func companyShow(cmd *cobra.Command, v flagValues) error {
	path, f, err := loadProducts()
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if v.flag("json") {
		return writeJSON(out, struct {
			Path    string            `json:"path"`
			Company *products.Company `json:"company"`
		}{path, f.Company})
	}
	if f.Company == nil {
		_, err := fmt.Fprintln(out, "No company location. Set one with: agent-config company set --path <dir>")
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

func companySet(cmd *cobra.Command, v flagValues) error {
	if !v.has("path") && !v.has("url-template") && !v.has("remote") {
		return usageErrorf("company set needs at least one of --path, --url-template, --remote")
	}
	var dir string
	if v.has("path") {
		p, err := pathFlag(v, "path")
		if err != nil {
			return err
		}
		dir = p
	}
	tpl, tplGiven, err := optionalValue(v, "url-template", true, products.ValidateCompanyURLTemplate)
	if err != nil {
		return err
	}
	remote, remoteGiven, err := optionalValue(v, "remote", true, products.ValidateCompanyRemote)
	if err != nil {
		return err
	}
	path, f, err := loadProducts()
	if err != nil {
		return err
	}
	if f.Company == nil {
		if !v.has("path") {
			return usageErrorf("--path is missing")
		}
		f.Company = &products.Company{}
	}
	if v.has("path") {
		f.Company.Path = dir
	}
	if tplGiven {
		f.Company.URLTemplate = tpl
	}
	if remoteGiven {
		f.Company.Remote = remote
	}
	if err := saveProducts(path, f); err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), "Updated company.")
	return err
}
