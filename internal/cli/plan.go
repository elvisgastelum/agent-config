package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// newPlanCommand is `agi plan`: export a plan's sqlite store to JSON records and import them
// back. It parses its own flags with no preflight (see NewRootCommand).
func newPlanCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plan export|import",
		Short: "export or import a plan's JSON records",
		Args:  cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return usageErrorf("agi plan needs export or import")
		},
	}
	cmd.AddCommand(newPlanExportCommand(), newPlanImportCommand())
	return cmd
}

func newPlanExportCommand() *cobra.Command {
	var plan, project, out string
	cmd := &cobra.Command{
		Use:   "export",
		Short: "write a plan's sqlite store as JSON records",
		Args:  noArgsUsage,
		RunE: func(cmd *cobra.Command, _ []string) error {
			info, p, err := resolvePlan(project, plan)
			if err != nil {
				return err
			}
			if _, err := os.Stat(p.DB); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("no %s for %s at %s", content.PlanDB, p.ID, p.DB)
				}
				return err
			}
			root := info.Root
			if out != "" {
				st, err := os.Stat(out)
				if err != nil || !st.IsDir() {
					return usageErrorf("--out %s is not an existing directory", out)
				}
				if root, err = filepath.Abs(out); err != nil {
					return err
				}
			}
			plansDir := filepath.Join(root, content.PlansDir)
			dir := filepath.Join(plansDir, filepath.FromSlash(p.ID))
			db, err := planstore.Open(p.DB)
			if err != nil {
				return err
			}
			defer func() { _ = db.Close() }()
			// Export creates the directories it writes into; a refused export writes nothing.
			res, err := planstore.Export(cmd.Context(), db, dir)
			if err != nil {
				return err
			}
			if _, err := planstore.EnsureGitignore(plansDir); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "exported %s: %d records to %s (%d written, %d removed)\n",
				p.ID, res.Records, dir, res.Written, res.Removed)
			return nil
		},
	}
	addPlanFlags(cmd, &plan, &project)
	cmd.Flags().StringVar(&out, "out", "", "root of another checkout to write the records to")
	return cmd
}

func newPlanImportCommand() *cobra.Command {
	var plan, project string
	cmd := &cobra.Command{
		Use:   "import",
		Short: "load a plan's JSON records into its sqlite store",
		Args:  noArgsUsage,
		RunE: func(cmd *cobra.Command, _ []string) error {
			info, p, err := resolvePlan(project, plan)
			if err != nil {
				return err
			}
			dir := filepath.Join(info.Root, content.PlansDir, filepath.FromSlash(p.ID))
			if _, err := os.Stat(filepath.Join(dir, planstore.PlanJSON)); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("no %s for %s in %s; run agi plan export first", planstore.PlanJSON, p.ID, dir)
				}
				return err
			}
			if err := os.MkdirAll(filepath.Dir(p.DB), 0o755); err != nil {
				return err
			}
			db, err := planstore.Open(p.DB)
			if err != nil {
				return err
			}
			defer func() { _ = db.Close() }()
			if err := planstore.Apply(cmd.Context(), db); err != nil {
				return err
			}
			res, err := planstore.Import(cmd.Context(), dir, db)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "imported %s: %d records into %s\n", p.ID, res.Records, p.DB)
			return nil
		},
	}
	addPlanFlags(cmd, &plan, &project)
	return cmd
}

func addPlanFlags(cmd *cobra.Command, plan, project *string) {
	cmd.Flags().StringVar(plan, "plan", "", "plan name: <slug> or <month>/<slug>")
	cmd.Flags().StringVar(project, "project", "", "project directory (default: the current directory)")
}

// resolvePlan finds the checkout of project and the plan name in it; without a name the only
// plan is used. Naming errors are usage errors.
func resolvePlan(project, name string) (gitroot.Info, planstore.Plan, error) {
	if project == "" {
		wd, err := os.Getwd()
		if err != nil {
			return gitroot.Info{}, planstore.Plan{}, err
		}
		project = wd
	}
	info, err := gitroot.Resolve(project)
	if err != nil {
		if errors.Is(err, gitroot.ErrNotInRepo) || errors.Is(err, gitroot.ErrNoWorkTree) {
			err = &planstore.NotInRepoError{Dir: project, Err: err}
		}
		return info, planstore.Plan{}, err
	}
	if name != "" {
		p, err := planstore.Resolve(project, name)
		return info, p, planUsageError(err)
	}
	plans, err := planstore.ListPlans(info)
	if err != nil {
		return info, planstore.Plan{}, err
	}
	switch len(plans) {
	case 0:
		return info, planstore.Plan{}, usageErrorf("no plans under %s", content.PlansDir)
	case 1:
		return info, plans[0], nil
	}
	ids := make([]string, 0, len(plans))
	for _, p := range plans {
		ids = append(ids, p.ID)
	}
	return info, planstore.Plan{}, usageErrorf("pass --plan <name>; plans: %s", strings.Join(ids, ", "))
}

// planUsageError turns a plan naming error into a usage error and passes others through.
func planUsageError(err error) error {
	var unknown *planstore.UnknownError
	var ambiguous *planstore.AmbiguousError
	if errors.Is(err, planstore.ErrInvalidName) || errors.As(err, &unknown) || errors.As(err, &ambiguous) {
		return &ExitError{Code: ExitUsage, Err: err}
	}
	return err
}

// noArgsUsage is cobra.NoArgs with the error as a usage error.
func noArgsUsage(cmd *cobra.Command, args []string) error {
	if err := cobra.NoArgs(cmd, args); err != nil {
		return &ExitError{Code: ExitUsage, Err: err}
	}
	return nil
}
