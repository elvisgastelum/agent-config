package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func init() {
	register("uninstall", registration{
		build: newUninstallCommand,
		usage: []usageLine{
			{form: "uninstall [flags]", text: "remove it and restore what it replaced"},
			{form: "uninstall <item>", text: "remove only that catalog item (--project <dir> for its project copy)"},
		},
		flags: flagSection(flagRuntime, flagYes, flagDryRun, flagProject, flagForce, flagJSON, flagsGlobal),
	})
}

func newUninstallCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:  "uninstall [item]",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			r := newRunner(cmd)
			v := newFlagValues(cmd)
			r.app = newApp(cmd)
			itemID := ""
			if len(args) > 0 {
				itemID = args[0]
			}
			return r.uninstall(itemID, v)
		},
	}
	useGlobalFlags(cmd)
	return cmd
}

// recordsJSON is the records as the manifest file writes them.
func recordsJSON(records []*manifest.Record) (*jsonc.Value, error) {
	doc, errs := jsonc.Parse(manifest.Encode(&manifest.Manifest{Records: records}), nil)
	if len(errs) > 0 || doc == nil {
		return nil, fmt.Errorf("could not encode the manifest records")
	}
	list, ok := doc.Get("records")
	if !ok {
		return nil, fmt.Errorf("could not encode the manifest records")
	}
	return list, nil
}

func (r *runner) uninstall(itemID string, v flagValues) error {
	asJSON := v.flag("json")
	dry := v.flag("dry-run")
	var selected []tiers.Runtime
	for _, name := range v.list("runtime") {
		if !tiers.IsRuntime(name) {
			return usageErrorf("unknown runtime %q", name)
		}
		selected = append(selected, tiers.Runtime(name))
	}
	key := ""
	if itemID != "" {
		item, project, err := r.catalogTarget(itemID, v, true)
		if err != nil {
			return err
		}
		key = catalog.EntryKey(item.ID, project)
	}
	m, err := manifest.Load(r.app.Paths().StatePaths().Manifest)
	if err != nil {
		return err
	}
	sel := app.Selection{Key: key, Runtimes: selected, Remember: itemID != ""}
	var entries []*manifest.Record
	for _, rec := range m.Records {
		if sel.Matches(rec) {
			entries = append(entries, rec)
		}
	}
	// Nothing on disk: still forget a saved entry so `install` does not bring it back.
	// That can also write the items of a composer again, when an earlier run stopped before it did.
	if len(entries) == 0 {
		var out app.UninstallOutcome
		if key != "" && !dry {
			if out, err = r.app.UninstallSelection(sel, false); err != nil && len(out.Notes) == 0 {
				return err
			}
		} else if key == "" && len(selected) == 0 && !dry {
			if err := r.app.ForgetGuideRemoval(); err != nil {
				return err
			}
		}
		return r.uninstallReport(asJSON, nil, []string{"Nothing to uninstall."}, out, err)
	}
	if dry {
		list, err := recordsJSON(entries)
		if err != nil {
			return err
		}
		lines := make([]string, len(entries))
		for i, e := range entries {
			lines[i] = fmt.Sprintf("remove  %s  %s", e.Label, r.app.Tildify(e.Path))
		}
		r.output(asJSON, jsonc.NewObject(member("entries", list)), strings.Join(lines, "\n"))
		return nil
	}
	if !v.flag("yes") {
		if !r.stdinTTY {
			r.errorf("error: refusing to uninstall without --yes outside a terminal.\n")
			return exitPrinted(ExitUsage)
		}
		if !r.confirm(fmt.Sprintf("Undo %d change(s)?", len(entries))) {
			return exitPrinted(ExitCancelled)
		}
	}
	out, err := r.app.UninstallSelection(sel, v.flag("force"))
	// An error partway still shows what was already undone.
	if err != nil && len(out.Results) == 0 {
		return err
	}
	results := make([]*jsonc.Value, len(out.Results))
	lines := make([]string, len(out.Results))
	for i, res := range out.Results {
		ms := []jsonc.Member{
			member("path", jsonc.NewString(res.Record.Path)),
			member("label", jsonc.NewString(res.Record.Label)),
			member("outcome", jsonc.NewString(string(res.Outcome))),
		}
		note := ""
		if res.Note != "" {
			ms = append(ms, member("note", jsonc.NewString(res.Note)))
			note = "  (" + res.Note + ")"
		}
		results[i] = jsonc.NewObject(ms...)
		lines[i] = fmt.Sprintf("%-13s %s  %s%s", string(res.Outcome), res.Record.Label, r.app.Tildify(res.Record.Path), note)
	}
	if err := r.uninstallReport(asJSON, results, lines, out, err); err != nil {
		return err
	}
	// Finished, but files edited after install were kept: re-run with --force to remove them.
	if slices.ContainsFunc(out.Results, func(res ops.UndoResult) bool { return res.Outcome == ops.UndoKeptModified }) {
		return exitPrinted(ExitPartial)
	}
	return nil
}

// uninstallReport prints the results with the outcome's notes and the files that could not be put
// back, and returns err or the failure those files are.
func (r *runner) uninstallReport(asJSON bool, results []*jsonc.Value, lines []string, out app.UninstallOutcome, err error) error {
	doc := []jsonc.Member{member("results", jsonc.NewArray(results...))}
	if len(out.Notes) > 0 {
		doc = append(doc, member("notes", jsonStrings(out.Notes)))
	}
	for _, n := range out.Notes {
		lines = append(lines, r.yellow("note")+" "+n)
	}
	r.output(asJSON, jsonc.NewObject(doc...), strings.Join(lines, "\n"))
	for _, e := range out.RestoreErrors {
		r.errorf("error: could not restore %s (%s): %s\n", e.Op.Label, e.Op.Path, e.Err)
	}
	if err != nil {
		return err
	}
	if len(out.RestoreErrors) > 0 {
		return exitPrinted(ExitFailure)
	}
	return nil
}
