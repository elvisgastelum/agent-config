package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
)

func newSelfUpdateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "self-update",
		Aliases: []string{"update", "u"},
		Short:   "update agent-config itself",
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			v := newFlagValues(cmd)
			channel, err := selfUpdateChannel(v)
			if err != nil {
				return err
			}
			o := selfupdate.Options{Force: v.flag("force"), Channel: channel}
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

// selfUpdate checks, prints the summary, asks unless --yes, then updates, as the self-update
// case of cli.ts does: --dry-run only checks, and outside a terminal it refuses without --yes.
func (r *runner) selfUpdate(ctx context.Context, v flagValues, o selfupdate.Options) error {
	if ctx == nil {
		ctx = context.Background()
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
	if check.PackageManaged() {
		return done(false, ExitOK)
	}
	if !check.Updatable {
		return done(false, ExitFailure)
	}
	if !check.NeedsRun() || v.flag("dry-run") {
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
	if res.Warning != "" {
		r.errorf("warning: %s\n", res.Warning)
	}
	text := res.Message
	if res.Updated {
		text += ". Run `agent-config install` to re-apply your configuration with it."
	}
	members := []jsonc.Member{
		member("check", checkJSON(check)),
		member("updated", jsonc.NewBool(res.Updated)),
		member("version", jsonc.NewString(res.Version)),
		member("channel", jsonc.NewString(res.Channel)),
		member("message", jsonc.NewString(res.Message)),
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
	if cmd := c.Install.UpgradeCommand(); c.PackageManaged() && cmd != "" {
		ms = append(ms, member("upgrade_command", jsonc.NewString(cmd)))
	}
	if c.Channel != "" {
		ms = append(ms, member("channel", jsonc.NewString(c.Channel)))
	}
	ms = append(ms, member("current", jsonc.NewObject(member("version", jsonc.NewString(c.Current)))))
	if c.Latest != "" {
		ms = append(ms,
			member("latest", jsonc.NewObject(
				member("version", jsonc.NewString(c.Latest)),
				member("repo", jsonc.NewString(c.Repo)),
				member("asset", jsonc.NewString(c.Asset)),
			)),
			member("available", jsonc.NewBool(c.Available)),
			member("downgrade", jsonc.NewBool(c.Downgrade)),
		)
	}
	if c.ChannelChanged {
		ms = append(ms, member("channel_changed", jsonc.NewBool(true)))
	}
	return jsonc.NewObject(ms...)
}
