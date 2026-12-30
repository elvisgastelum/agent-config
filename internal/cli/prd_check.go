package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/prd"
)

// prdCheck runs the ready gate of docs/prd-check.md over one PRD file. It needs no products.json.
func prdCheck(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return usageErrorf("run prd check needs exactly one PRD file")
	}
	path := args[0]
	data, err := os.ReadFile(path)
	if err != nil {
		return failure(err)
	}
	out := cmd.OutOrStdout()
	fails, err := prd.SameIDs(path, data)
	if err != nil {
		return failure(err)
	}
	fails = append(fails, prd.Check(data)...)
	if len(fails) == 0 {
		_, err = fmt.Fprintf(out, "%s: ready\n", path)
		return err
	}
	for _, f := range fails {
		if _, err := fmt.Fprintf(out, "%s:%d: %s\n", path, f.Line, f.Msg); err != nil {
			return err
		}
	}
	return exitPrinted(ExitFailure)
}
