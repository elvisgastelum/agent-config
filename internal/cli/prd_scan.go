package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/prd"
)

func prdScan(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return usageErrorf("run prd scan needs at least one file or folder")
	}
	findings, err := prd.ScanSecrets(args)
	if err != nil {
		return failure(err)
	}
	for _, f := range findings {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s:%d: %s\n", f.Path, f.Line, f.Kind); err != nil {
			return err
		}
	}
	if len(findings) > 0 {
		return failure(fmt.Errorf("run prd scan found %d secret(s); remove them before committing", len(findings)))
	}
	return nil
}
