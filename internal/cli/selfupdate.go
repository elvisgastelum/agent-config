package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	"github.com/elvisgastelum/agent-config/internal/version"
)

func newSelfUpdateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "self-update",
		Aliases: []string{"update", "u"},
		Short:   "update agent-config itself",
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			v := newFlagValues(cmd)
			if v.flag("restore") {
				if g, ok := v.firstGiven("branch", "checkout", "channel", "line", "pre", "stable", "force"); ok {
					return usageErrorf("--restore and --%s cannot be used together", g)
				}
				return newRunner(cmd).restore(cmd.Context(), v, selfupdate.Options{})
			}
			channel, err := selfUpdateChannel(v)
			if err != nil {
				return err
			}
			line := v.str("line")
			if v.has("line") && !version.IsLine(line) {
				return usageErrorf("--line: unknown release line %q (want %s)", line, strings.Join(version.Lines(), " or "))
			}
			branch, checkout, err := selfUpdateBranch(v)
			if err != nil {
				return err
			}
			o := selfupdate.Options{Branch: branch, Checkout: checkout, Force: v.flag("force"), Channel: channel, Line: line}
			return newRunner(cmd).selfUpdate(cmd.Context(), v, o)
		},
	}
	useGlobalFlags(cmd)
	return cmd
}

// selfUpdateChannel is the channel self-update switches to: --channel
// stable|development|experimental, --pre (the alias of --channel development)
// or --stable; empty keeps the receipt's channel. Two of them together are a
// usage error.
func selfUpdateChannel(v flagValues) (string, error) {
	var given []string
	for _, f := range []string{"channel", "pre", "stable"} {
		if v.has(f) {
			given = append(given, "--"+f)
		}
	}
	if len(given) > 1 {
		return "", usageErrorf("%s and %s cannot be used together", given[0], given[1])
	}
	switch {
	case v.has("channel"):
		ch, err := selfupdate.ParseChannel(v.str("channel"))
		if err != nil {
			return "", usageErrorf("--channel: %v", err)
		}
		return ch, nil
	case v.flag("pre"):
		return selfupdate.ChannelDevelopment, nil
	case v.flag("stable"):
		return selfupdate.ChannelStable, nil
	}
	return "", nil
}

// selfUpdateBranch is the branch --branch builds from, and --checkout as an absolute path; both are
// empty without --branch.
func selfUpdateBranch(v flagValues) (branch, checkout string, err error) {
	if !v.has("branch") {
		if v.has("checkout") {
			return "", "", usageErrorf("--checkout needs --branch")
		}
		return "", "", nil
	}
	if g, ok := v.firstGiven("channel", "line", "pre", "stable"); ok {
		return "", "", usageErrorf("--branch and --%s cannot be used together", g)
	}
	branch = v.str("branch")
	if err := config.CheckBranch(branch); err != nil {
		return "", "", usageErrorf("--branch: %v", err)
	}
	if v.has("checkout") {
		checkout = v.str("checkout")
		if checkout == "" || strings.HasPrefix(checkout, "-") {
			return "", "", usageErrorf("--checkout: must be the path of a git checkout, got %q", checkout)
		}
		if checkout, err = filepath.Abs(checkout); err != nil {
			return "", "", err
		}
	}
	return branch, checkout, nil
}

// selfUpdate checks, prints the summary, asks unless --yes, then updates, as the self-update
// case of cli.ts does: --dry-run only checks, and outside a terminal it refuses without --yes.
func (r *runner) selfUpdate(ctx context.Context, v flagValues, o selfupdate.Options) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if r.app == nil {
		r.app = app.New(paths.FromOS())
	}
	asJSON := v.flag("json")
	check := selfupdate.CheckForUpdate(ctx, o)
	summary := check.Summary()
	if check.Warning != "" {
		r.errorf("warning: %s\n", check.Warning)
	}
	done := func(updated bool, code int) error {
		r.output(asJSON, jsonc.NewObject(member("check", checkJSON(check)), member("updated", jsonc.NewBool(updated))), summary)
		if code != ExitOK {
			return exitPrinted(code)
		}
		return nil
	}
	if check.PackageManaged() && !check.Refused() {
		return done(false, ExitOK)
	}
	if !check.Updatable {
		return done(false, ExitFailure)
	}
	if v.flag("dry-run") {
		return done(false, ExitOK)
	}
	if !check.NeedsRun() {
		r.saveWantedChannel(check.Install, o)
		return done(false, ExitOK)
	}
	// A channel switch alone only rewrites the receipt: no download, nothing to confirm.
	if check.Available && !v.flag("yes") {
		if !r.stdinTTY {
			r.errorf("%s\nerror: refusing to update without --yes outside a terminal.\n", summary)
			return exitPrinted(ExitUsage)
		}
		if !r.confirm(summary + ". Update now?") {
			return exitPrinted(ExitCancelled)
		}
	}
	if !asJSON {
		o.Progress = func(p selfupdate.Progress) { r.errorf("%s\n", p.Detail) }
	}
	res := selfupdate.Run(ctx, check, o)
	for _, n := range res.Notes {
		r.errorf("agent-config: %s\n", n)
	}
	if res.Warning != "" {
		r.errorf("warning: %s\n", res.Warning)
	}
	if res.Err == nil {
		r.saveWantedChannel(check.Install, o)
		if cfg, err := r.app.LoadConfig(); err == nil {
			for _, w := range hiddenInstalledWarnings(cfg, res.Channel) {
				r.errorf("%s\n", w)
			}
		}
	}
	text := res.Message
	switch {
	case res.Reapplied:
		text += " and re-applied the installed items with it. Restart running agent sessions to load them."
	case res.Updated:
		// Nothing was there to re-apply, or the warning above names the command to run.
		text += "."
	}
	members := []jsonc.Member{
		member("check", checkJSON(check)),
		member("updated", jsonc.NewBool(res.Updated)),
		member("version", jsonc.NewString(res.Version)),
		member("channel", jsonc.NewString(res.Channel)),
		member("message", jsonc.NewString(res.Message)),
	}
	if res.Reapplied {
		members = append(members, member("reapplied", jsonc.NewBool(true)))
	}
	if res.Backup != "" {
		members = append(members, member("backup", jsonc.NewString(res.Backup)))
	}
	r.output(asJSON, jsonc.NewObject(members...), text)
	if res.Err != nil {
		return exitPrinted(ExitFailure)
	}
	return nil
}

// restore brings back the restore point of the last update or switch: it checks it, prints the
// summary, asks unless --yes, then restores. --dry-run only checks. It downloads nothing.
func (r *runner) restore(ctx context.Context, v flagValues, o selfupdate.Options) error {
	if ctx == nil {
		ctx = context.Background()
	}
	asJSON := v.flag("json")
	check := selfupdate.CheckRestore(o)
	summary := check.Summary()
	if !check.Restorable || v.flag("dry-run") {
		r.output(asJSON, jsonc.NewObject(member("restore", restoreJSON(check)), member("restored", jsonc.NewBool(false))), summary)
		if !check.Restorable && !check.PackageManaged() {
			return exitPrinted(ExitFailure)
		}
		return nil
	}
	if !v.flag("yes") {
		if !r.stdinTTY {
			r.errorf("%s\nerror: refusing to restore without --yes outside a terminal.\n", summary)
			return exitPrinted(ExitUsage)
		}
		if !r.confirm(summary + ". Restore now?") {
			return exitPrinted(ExitCancelled)
		}
	}
	if !asJSON {
		o.Progress = func(p selfupdate.Progress) { r.errorf("%s\n", p.Detail) }
	}
	res := selfupdate.Restore(ctx, check, o)
	for _, n := range res.Notes {
		r.errorf("agent-config: %s\n", n)
	}
	if res.Warning != "" {
		r.errorf("warning: %s\n", res.Warning)
	}
	text := res.Message
	switch {
	case res.Reapplied:
		text += ", and re-applied the installed items with it. Restart running agent sessions to load them."
	case res.Err == nil:
		text += "."
	}
	members := []jsonc.Member{
		member("restore", restoreJSON(check)),
		member("restored", jsonc.NewBool(res.Updated)),
		member("version", jsonc.NewString(res.Version)),
		member("channel", jsonc.NewString(res.Channel)),
		member("message", jsonc.NewString(res.Message)),
	}
	if res.Reapplied {
		members = append(members, member("reapplied", jsonc.NewBool(true)))
	}
	r.output(asJSON, jsonc.NewObject(members...), text)
	if res.Err != nil {
		return exitPrinted(ExitFailure)
	}
	return nil
}

// restoreJSON is the restore object of the --json output. It names no saved file's content.
func restoreJSON(c selfupdate.RestoreCheck) *jsonc.Value {
	ms := []jsonc.Member{
		member("restorable", jsonc.NewBool(c.Restorable)),
		member("method", jsonc.NewString(string(c.Install.Method))),
		member("executable", jsonc.NewString(c.Install.Executable)),
	}
	if c.Reason != "" {
		ms = append(ms, member("reason", jsonc.NewString(c.Reason)))
	}
	if cmd := c.Install.UpgradeCommand(); c.PackageManaged() && cmd != "" {
		ms = append(ms, member("upgrade_command", jsonc.NewString(cmd)))
	}
	ms = append(ms, member("current", jsonc.NewObject(member("version", jsonc.NewString(c.Current)))))
	if c.Restorable {
		ms = append(ms, member("saved", jsonc.NewObject(
			member("version", jsonc.NewString(c.Point.Version)),
			member("channel", jsonc.NewString(c.Point.Channel)),
			member("line", jsonc.NewString(c.Point.Line)),
			member("saved_at", jsonc.NewString(c.Point.SavedAt)),
		)))
	}
	return jsonc.NewObject(ms...)
}

// saveWantedChannel records a channel, line or branch picked by flag in the global config, once the receipt
// follows it, so the two agree. It saves the receipt's line with it. Without a flag it saves
// nothing. A failure is a warning: the update itself is done, and doctor reports the mismatch.
func (r *runner) saveWantedChannel(in selfupdate.Install, o selfupdate.Options) {
	if o.Channel == "" && o.Line == "" && o.Branch == "" {
		return
	}
	rec, err := selfupdate.ReadReceipt(in.ReceiptPath)
	if err == nil {
		err = config.SaveChannel(r.app.Paths().ConfigPath(), rec.Follows())
	}
	if err != nil {
		r.errorf("warning: could not save the chosen channel in the configuration: %v\n", err)
	}
}

// hiddenInstalledWarnings is one warning line per installed catalog item that the channel
// hides. Such items stay installed and saved; only installing them again is refused.
// An empty or unknown channel (no receipt) warns about nothing.
func hiddenInstalledWarnings(cfg config.Config, channel string) []string {
	channel, err := selfupdate.ParseChannel(channel)
	if err != nil {
		return nil
	}
	var out []string
	var seen []string
	for _, e := range cfg.Catalog {
		it, ok := catalog.Lookup(e.Item)
		if !ok || slices.Contains(seen, it.ID) {
			continue
		}
		m := it.EffectiveMaturity()
		if catalog.Visible(m, channel) {
			continue
		}
		seen = append(seen, it.ID)
		out = append(out, fmt.Sprintf("warning: %s is %s and stays installed, but the %s channel hides it; switch back with: agent-config self-update --channel %s", it.ID, m, channel, m))
	}
	return out
}

// checkJSON is the check object of the --json output.
func checkJSON(c selfupdate.Check) *jsonc.Value {
	ms := []jsonc.Member{
		member("updatable", jsonc.NewBool(c.Updatable)),
		member("method", jsonc.NewString(string(c.Install.Method))),
		member("executable", jsonc.NewString(c.Install.Executable)),
	}
	if c.Reason != "" {
		ms = append(ms, member("reason", jsonc.NewString(c.Reason)))
	}
	if cmd := c.Install.UpgradeCommand(); c.PackageManaged() && !c.Refused() && cmd != "" {
		ms = append(ms, member("upgrade_command", jsonc.NewString(cmd)))
	}
	if c.Channel != "" {
		ms = append(ms, member("channel", jsonc.NewString(c.Channel)))
	}
	ms = append(ms, member("current", jsonc.NewObject(member("version", jsonc.NewString(c.Current)))))
	if b := c.Build; b != nil {
		build := []jsonc.Member{member("name", jsonc.NewString(b.Branch))}
		if b.Checkout != "" {
			build = append(build, member("checkout", jsonc.NewString(b.Checkout)))
		}
		build = append(build, member("commit", jsonc.NewString(b.Commit)), member("signed", jsonc.NewBool(false)))
		ms = append(ms, member("branch", jsonc.NewObject(build...)))
	}
	if c.Latest != "" {
		latest := []jsonc.Member{member("version", jsonc.NewString(c.Latest)), member("repo", jsonc.NewString(c.Repo))}
		if c.Build == nil {
			latest = append(latest, member("asset", jsonc.NewString(c.Asset)))
		}
		ms = append(ms,
			member("latest", jsonc.NewObject(latest...)),
			member("available", jsonc.NewBool(c.Available)),
			member("downgrade", jsonc.NewBool(c.Downgrade)),
		)
	}
	if c.LineChanged {
		ms = append(ms, member("line", jsonc.NewString(c.Line)), member("line_changed", jsonc.NewBool(true)))
	}
	if c.ChannelChanged {
		ms = append(ms, member("channel_changed", jsonc.NewBool(true)))
	}
	return jsonc.NewObject(ms...)
}
