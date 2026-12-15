package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/prd"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// prdSubcommands maps each prd subcommand to its runner; a later ticket adds check.
var prdSubcommands = map[string]func(cmd *cobra.Command, args []string) error{
	"id":   prdID,
	"find": prdFind,
	"scan": prdScan,
}

func newPrdCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "prd",
		Short: "find PRDs and number new ones from products.json",
		Args:  cobra.ArbitraryArgs,
		RunE:  runPrd,
	}
	useGlobalFlags(cmd)
	return cmd
}

// prdSubOrder is the order the subcommands are named in messages; keep it in step with
// prdSubcommands.
var prdSubOrder = []string{"id", "find", "scan"}

// prdSubNames is the subcommand names as "a, b or c".
func prdSubNames() string {
	names := prdSubOrder
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

func runPrd(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return usageErrorf("prd needs a subcommand: %s", prdSubNames())
	}
	sub, args := args[0], args[1:]
	run, ok := prdSubcommands[sub]
	if !ok {
		return usageErrorf("unknown prd subcommand %q; expected %s", sub, prdSubNames())
	}
	if err := refuseSubcommandFlags(newFlagValues(cmd), "prd", sub, nil); err != nil {
		return err
	}
	return run(cmd, args)
}

func prdID(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return usageErrorf("prd id needs exactly one product id")
	}
	id := args[0]
	if err := products.ValidateID("id", id); err != nil {
		return usageErrorf("%v", err)
	}
	_, f, err := loadProducts()
	if err != nil {
		return err
	}
	idx := slices.IndexFunc(f.Products, func(p products.Product) bool { return p.ID == id })
	if idx < 0 {
		return usageErrorf("product %q not found; see agent-config products list", id)
	}
	p := f.Products[idx]
	next, err := prd.NextID(p.PRDPath, p.ID)
	if err != nil {
		return failure(err)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), next)
	return err
}

func prdFind(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return usageErrorf("prd find needs exactly one PRD id or URL")
	}
	_, f, err := loadProducts()
	if err != nil {
		return err
	}
	path, err := prd.Find(f.Products, args[0])
	if err != nil {
		return failure(err)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), path)
	return err
}
