package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/credentials"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// publishGit runs git for `agi plan publish`; tests replace it.
var publishGit planstore.GitRunner = planstore.ExecGit{}

// publishTokens lists the stored credential tokens that publish must not commit; tests replace it.
var publishTokens = func(p paths.Paths) func() ([]string, error) {
	return credentials.ForPaths(p).Tokens
}

// newPlanPublishCommand is `agi plan publish [--plan <name>] [--project <dir>]`: it checks a JSON
// plan, then commits and pushes only its directory. It is optional; plain git always works, and
// see docs/plans.md for what the checks refuse.
func newPlanPublishCommand() *cobra.Command {
	var plan, project string
	cmd := &cobra.Command{
		Use:   "publish",
		Short: "check a JSON plan, then commit and push only its directory",
		Args:  noArgsUsage,
		RunE: func(cmd *cobra.Command, _ []string) error {
			info, p, err := resolvePlan(project, plan)
			if err != nil {
				return err
			}
			app := newApp(cmd)
			rep, err := planstore.Publish(cmd.Context(), info.Root, p, planstore.PublishOptions{
				Git:    publishGit,
				Tokens: publishTokens(app.Paths()),
			})
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if rep.NothingToPublish {
				_, _ = fmt.Fprintf(w, "plan %s has no changes to publish; nothing committed or pushed\n", p.ID)
				return nil
			}
			branch := strings.TrimPrefix(rep.Ref, "refs/heads/")
			commit := rep.Commit
			if len(commit) > 7 {
				commit = commit[:7]
			}
			files := fmt.Sprintf("%d changed files", rep.Files)
			if rep.Files == 1 {
				files = "1 changed file"
			}
			_, _ = fmt.Fprintf(w, "published plan %s: commit %s with %s, pushed to %s %s\n",
				p.ID, commit, files, rep.RemoteDisplay, branch)
			if rep.SetUpstream {
				_, _ = fmt.Fprintf(w, "%s now tracks %s/%s\n", branch, rep.RemoteDisplay, branch)
			}
			return nil
		},
	}
	addPlanFlags(cmd, &plan, &project)
	return cmd
}
