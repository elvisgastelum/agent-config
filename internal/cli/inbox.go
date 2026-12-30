package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/inbox"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

func init() {
	register("inbox", registration{
		build:   newInboxCommand,
		ownArgs: true,
		usage: []usageLine{
			{form: "inbox", text: "show the blockers, decisions and lost claims of the plan\n" +
				"repo that this session was not shown yet"},
		},
	})
}

// newInboxCommand is `agi run inbox`: what this session does not know yet about the work of its team. The sync before
// the command brought in what the others pushed.
func newInboxCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "inbox",
		Short: "show what changed for this session",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, err := openPlanStore(cmd, "")
			if err != nil {
				return err
			}
			box, err := inbox.Read(cmd.Context(), newApp(cmd).Paths().DataDir(), store)
			var alone *planrepo.NotConnectedError
			if errors.As(err, &alone) {
				return &ExitError{Code: ExitUsage, Err: err}
			}
			if err != nil {
				return err
			}
			warn := func(text string) { _, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", text) }
			if box.Warning != "" {
				warn(box.Warning)
			}
			text := box.Text
			if text == "" {
				text = "no updates for this session\n"
			}
			if _, err := io.WriteString(cmd.OutOrStdout(), text); err != nil {
				return err // the session did not see it
			}
			if err := box.Done(); err != nil {
				warn(err.Error())
			}
			return nil
		},
	}
}
