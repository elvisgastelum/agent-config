package cli

import (
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/prd"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// prdSubcommands maps each prd subcommand to its runner.
var prdSubcommands = map[string]func(cmd *cobra.Command, args []string) error{
	"id":     prdID,
	"new":    prdNew,
	"find":   prdFind,
	"check":  prdCheck,
	"scan":   prdScan,
	"remove": prdRemove,
}

func init() {
	register("prd", registration{
		build: newPrdCommand,
		usage: []usageLine{
			{form: "prd id <product>", text: "print the next free PRD id of a product (PRD-<PRODUCT>-NNN)"},
			{form: "prd new <product> <slug> [<title>]", text: "make a PRD in the plan repo from the template, with the next free\n" +
				"id, share it, and print its id and file"},
			{form: "prd find <id|url>", text: "print the local file of a PRD, found by its id or by its public\n" +
				"URL (never downloads)"},
			{form: "prd check <file>", text: "check a PRD against the ready gate: every live R# has an\n" +
				"Ejemplo line, saas_scope is set, out of scope is not empty and\n" +
				"no open question blocks a live R#, and no other PRD beside it\n" +
				"has its id (exit 0 ready, 1 not)"},
			{form: "prd scan <path>...", text: "block on secrets (private keys, AWS/GitHub/Slack tokens, .env\n" +
				"secrets) in PRD files"},
			{form: "prd remove <id|url|file>", text: "remove a PRD from the plan repo, for everyone"},
		},
	})
}

func newPrdCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "prd",
		Short: "find, check and number PRDs",
		Args:  cobra.ArbitraryArgs,
		RunE:  runPrd,
	}
	useGlobalFlags(cmd)
	return cmd
}

// prdSubOrder is the order the subcommands are named in messages; keep it in step with
// prdSubcommands.
var prdSubOrder = []string{"id", "new", "find", "check", "scan", "remove"}

// prdSubNames is the subcommand names as "a, b or c".
func prdSubNames() string { return orList(prdSubOrder) }

func runPrd(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return usageErrorf("run prd needs a subcommand: %s", prdSubNames())
	}
	sub, args := args[0], args[1:]
	run, ok := prdSubcommands[sub]
	if !ok {
		return usageErrorf("unknown run prd subcommand %q; expected %s", sub, prdSubNames())
	}
	if err := refuseSubcommandFlags(newFlagValues(cmd), "prd", sub, nil); err != nil {
		return err
	}
	return run(cmd, args)
}

func prdID(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return usageErrorf("run prd id needs exactly one product id")
	}
	id := args[0]
	if err := products.ValidateID("id", id); err != nil {
		return usageErrorf("%v", err)
	}
	_, o, leave, err := openProducts(cmd)
	if err != nil {
		return err
	}
	defer leave()
	p, err := o.product(id)
	if err != nil {
		return err
	}
	var next string
	if o.repo != nil {
		next, err = prd.NextInRepo(o.repo.Root, p.ID)
	} else {
		next, err = prd.NextID(p.PRDPath, p.ID)
	}
	if err != nil {
		return failure(err)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), next)
	return err
}

// product is the product with the id.
func (o openedProducts) product(id string) (products.Product, error) {
	idx := slices.IndexFunc(o.list, func(p products.Product) bool { return p.ID == id })
	if idx < 0 {
		return products.Product{}, usageErrorf("product %q not found; see agent-config run products list", id)
	}
	return o.list[idx], nil
}

func prdFind(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return usageErrorf("run prd find needs exactly one PRD id or URL")
	}
	_, o, leave, err := openProducts(cmd)
	if err != nil {
		return err
	}
	defer leave()
	path, err := prd.Find(o.list, args[0])
	if err != nil {
		return failure(err)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), path)
	return err
}
