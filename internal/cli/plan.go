package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	tuiplan "github.com/elvisgastelum/agent-config/internal/tui/plan"
)

func init() {
	register("plan", registration{
		build:   newPlanCommand,
		ownArgs: true,
		usage: []usageLine{
			{form: "plan", text: "in a terminal: this checkout's plans with their progress,\n" +
				"their actions and the import and export pickers"},
			{form: `plan new <kind> <name> "<request>"`, text: "start a JSON plan in .plans/<MM-yyyy>/<name>: plan.json with\n" +
				"the request, kind fix | ticket | feat | epic | project and\n" +
				"the tracker from the plan settings (--project <dir>;\n" +
				"put a request that starts with - after --)"},
			{form: "plan import [--plan <name>]", text: "bring a SQLite plan into .plans/<MM-yyyy>/<slug> as plan.json,\n" +
				"one JSON file per record and its progress as events; its\n" +
				"plan.sqlite becomes the plan's engine"},
			{form: "plan export [--plan <name>] [--out <file>]", text: "write a JSON plan as a standalone SQLite file (default:\n" +
				"export.sqlite in the plan; both take --project <dir>)"},
			{form: "plan progress [--plan <name>]", text: "show each ticket's status and owner, read once from Kaneo,\n" +
				"from origin's branches and pull requests, or from the\n" +
				"plan alone, by the plan's tracking (--project <dir>; display\n" +
				"only, never writes the plan)"},
			{form: "plan publish [--plan <name>] [--to upstream|origin]", text: "check a JSON plan (schema, foreign keys, no secrets, clean\n" +
				"tree outside the plan) and commit and push only its directory\n" +
				"to origin when the branch has no upstream; it asks (or takes\n" +
				"--to) when the upstream is elsewhere (--project <dir>; plain\n" +
				"git always works too)"},
			{form: "plan compact [--plan <name>] [--dry-run]", text: "fold the pushed events of a plan of the plan repo into a\n" +
				"snapshot, and delete the files of events folded longer ago\n" +
				"than its eventRetentionDays; the plan reads the same\n" +
				"(--project <dir>; --dry-run changes nothing)"},
			{form: "plan repo create <remote> --product <id>", text: "turn an empty git repository into the plan repo of a team\n" +
				"(--product <id>=<name> and --host <host>=<kind> repeat); in\n" +
				"a terminal it asks once before it uses a new remote"},
			{form: "plan repo connect [<remote>] [--product <id>]", text: "name the plan repo and the product of this repository in\n" +
				".plans/settings.json, which you commit, and make agi's\n" +
				"clone of the plan repo (--project <dir>)"},
			{form: "plan move [--plan <name>] [--dry-run]", text: "copy the plans in .plans of this repository into its plan\n" +
				"repo; .plans stays as it is, and a plan that is there\n" +
				"already is never written over (--project <dir>)"},
			{form: "plan move --pages [--product <id>] [--dry-run]", text: "copy the products, PRDs and sprint pages of the old\n" +
				"products.json into the plan repo; their folders stay as\n" +
				"they are (--product repeats, and leaves out the sprint pages)"},
		},
	})
}

// newPlanCommand is `agi run plan`: in a terminal the plan hub; `agi run plan new` starts a JSON plan,
// `agi run plan import` brings SQLite plans into the checkout as JSON plans, `agi run plan export`
// writes a JSON plan as a standalone SQLite file, `agi run plan progress` shows each ticket's status and owner and `agi run plan publish` checks a JSON plan, then commits and pushes only its directory. plancompact.go has `agi run plan compact`, planrepo.go `agi run plan repo` and planmove.go `agi run plan move`. It parses its own flags with no preflight (see NewRootCommand).
func newPlanCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plan [new|import|export|progress|publish|compact|repo|move]",
		Short: "start, list, import and export plans",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && planTerminal(cmd) {
				return runPlanTUI(cmd, planHub)
			}
			return usageErrorf("agi run plan needs new, export, import, progress, publish, compact, repo or move")
		},
	}
	cmd.AddCommand(newPlanNewCommand(), newPlanExportCommand(), newPlanImportCommand(), newPlanProgressCommand(), newPlanPublishCommand(),
		newPlanCompactCommand(), newPlanMoveCommand(), newPlanRepoCommand())
	return cmd
}

// The screens `agi run plan` opens in a terminal.
const (
	planHub = iota
	planImportPicker
	planExportPicker
)

// planTerminal reports whether stdin and stdout are a terminal, so `agi run plan` may open its TUI.
// Agents, pipes and CI never get it.
var planTerminal = func(cmd *cobra.Command) bool {
	return isTerminal(cmd.InOrStdin()) && isTerminal(cmd.OutOrStdout())
}

// runPlanTUI opens the full-screen app straight on a plan screen of the current checkout.
var runPlanTUI = func(cmd *cobra.Command, screen int) error {
	wd, err := os.Getwd()
	if err != nil {
		return err
	}
	store, err := openPlanStore(cmd, wd)
	if err != nil {
		return err
	}
	_, hidden, err := store.Plans(cmd.Context())
	if err != nil {
		return err
	}
	warnHidden(cmd, store, hidden...)
	a := newApp(cmd)
	deps := tuiplan.ForStore(cmd.Context(), store)
	code, err := tuiapp.Run(tuiapp.Options{
		App:    a,
		Getenv: a.Paths().Var,
		In:     cmd.InOrStdin(),
		Out:    cmd.OutOrStdout(),
		Stdout: cmd.OutOrStdout(),
		Start: func(env *tuiapp.Env) tuiapp.Flow {
			switch screen {
			case planImportPicker:
				return tuiplan.NewImportPicker(env, deps, true)
			case planExportPicker:
				return tuiplan.NewExportPicker(env, deps, true)
			}
			return tuiplan.NewHub(env, deps, true)
		},
	})
	if err != nil {
		return err
	}
	return exitWith(code)
}

func newPlanExportCommand() *cobra.Command {
	var plan, project, out string
	cmd := &cobra.Command{
		Use:   "export",
		Short: "write a JSON plan as a standalone SQLite file",
		Args:  noArgsUsage,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().NFlag() == 0 && planTerminal(cmd) {
				return runPlanTUI(cmd, planExportPicker)
			}
			_, p, err := resolvePlan(cmd, project, plan)
			if err != nil {
				return err
			}
			if out != "" {
				if st, err := os.Stat(out); err == nil && st.IsDir() {
					return usageErrorf("--out %s is a directory; give the path of the SQLite file to write", out)
				}
			}
			rep, err := planstore.ExportPlan(cmd.Context(), p, out)
			if err != nil {
				return err
			}
			warnSetAside(cmd, p, rep.SetAside)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "exported %s: %d records and %d progress events to %s\n",
				p.ID, rep.Records, rep.Events, rep.Path)
			return nil
		},
	}
	addPlanFlags(cmd, &plan, &project)
	cmd.Flags().StringVar(&out, "out", "", "the SQLite file to write (default: .plans/<MM-yyyy>/<slug>/export.sqlite)")
	return cmd
}

func newPlanImportCommand() *cobra.Command {
	var plan, project string
	cmd := &cobra.Command{
		Use:   "import",
		Short: "bring a SQLite plan into the checkout as a JSON plan",
		Args:  noArgsUsage,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().NFlag() == 0 && planTerminal(cmd) {
				return runPlanTUI(cmd, planImportPicker)
			}
			store, p, err := resolvePlan(cmd, project, plan)
			if err != nil {
				return err
			}
			rep, err := planstore.ImportPlan(cmd.Context(), store.Info.Root, p)
			if err != nil {
				return err
			}
			warnSetAside(cmd, p, rep.SetAside)
			if rep.InSync {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "imported %s: nothing to import, the JSON plan in %s is in sync\n", p.ID, rep.Dir)
				return nil
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "imported %s: %d records and %d new progress events to %s (%d written, %d removed); %s is its engine\n",
				p.ID, rep.Records, rep.Events, rep.Dir, rep.Written, rep.Removed, rep.Engine)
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

// openPlanStore finds where the plans of the checkout of project are; an empty project is the current
// folder. It shows the notice of the plan repo.
func openPlanStore(cmd *cobra.Command, project string) (planstore.Store, error) {
	if project == "" {
		wd, err := os.Getwd()
		if err != nil {
			return planstore.Store{}, err
		}
		project = wd
	}
	store, err := planstore.OpenStore(cmd.Context(), newApp(cmd).Paths().DataDir(), project)
	if err == nil && store.Notice != "" {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", store.Notice)
	}
	return store, err
}

// warnHidden says on stderr which plans of the repository's .plans are not used, because the plan
// repo has them too.
func warnHidden(cmd *cobra.Command, store planstore.Store, ids ...string) {
	for _, id := range ids {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: plan %s is in the plan repo %s and in %s of this repository; agi uses the one in the plan repo\n",
			planstore.PlainText(id, 0), store.Repo.Key, content.PlansDir)
	}
}

// resolvePlan finds the plan store of the checkout of project and the plan name in it; without a name
// the only plan is used. Naming errors are usage errors.
func resolvePlan(cmd *cobra.Command, project, name string) (planstore.Store, planstore.Plan, error) {
	store, err := openPlanStore(cmd, project)
	if err != nil {
		return store, planstore.Plan{}, err
	}
	var p planstore.Plan
	var hidden []string
	if name != "" {
		if p, hidden, err = store.Find(cmd.Context(), name); err != nil {
			return store, p, planUsageError(err)
		}
	} else if p, hidden, err = onlyPlan(cmd, store); err != nil {
		return store, p, err
	}
	if slices.Contains(hidden, p.ID) {
		warnHidden(cmd, store, p.ID)
	}
	return store, p, nil
}

// onlyPlan is the plan of a store that has just one.
func onlyPlan(cmd *cobra.Command, store planstore.Store) (planstore.Plan, []string, error) {
	plans, hidden, err := store.Plans(cmd.Context())
	if err != nil {
		return planstore.Plan{}, nil, err
	}
	switch len(plans) {
	case 0:
		return planstore.Plan{}, nil, orphanCacheError(store)
	case 1:
		return plans[0], hidden, nil
	}
	ids := make([]string, 0, len(plans))
	for _, p := range plans {
		ids = append(ids, p.ID)
	}
	return planstore.Plan{}, nil, usageErrorf("pass --plan <name>; plans: %s", strings.Join(ids, ", "))
}

// orphanCacheError explains that a checkout with no plans may hold the caches of JSON plans whose
// plan.json it lacks. With no caches it is the plain no-plans error.
func orphanCacheError(store planstore.Store) error {
	info := store.Info
	orphans, err := planstore.OrphanCaches(info)
	if err != nil {
		return err
	}
	switch len(orphans) {
	case 0:
		if store.Repo != nil {
			return usageErrorf("no plans in the plan repo %s or under %s", store.Repo.Key, content.PlansDir)
		}
		return usageErrorf("no plans under %s", content.PlansDir)
	case 1:
		p := orphans[0]
		runFrom := ""
		if info.MainCheckout != info.Root {
			st, err := os.Lstat(filepath.Join(info.MainCheckout, content.PlansDir, filepath.FromSlash(p.ID), planstore.PlanJSON))
			if err == nil && st.Mode().IsRegular() {
				runFrom = info.MainCheckout
			}
		}
		return planUsageError(&planstore.CacheWithoutPlanError{ID: p.ID, Cache: p.DB, Checkout: info.Root, RunFrom: runFrom})
	}
	ids := make([]string, 0, len(orphans))
	for _, p := range orphans {
		ids = append(ids, p.ID)
	}
	return usageErrorf("no plans in this checkout; %s are caches of JSON plans whose plan.json this checkout does not have; run agi from a checkout whose branch has them", strings.Join(ids, ", "))
}

// planUsageError turns a plan naming error into a usage error and passes others through.
func planUsageError(err error) error {
	var unknown *planstore.UnknownError
	var ambiguous *planstore.AmbiguousError
	var cacheOnly *planstore.CacheWithoutPlanError
	var lookup *planstore.LookupError
	if errors.Is(err, planstore.ErrInvalidName) || errors.As(err, &lookup) || errors.As(err, &unknown) || errors.As(err, &ambiguous) || errors.As(err, &cacheOnly) {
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
