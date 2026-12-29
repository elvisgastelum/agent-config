package cli

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/credentials"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// publishGit runs git for `agi run plan publish`; tests replace it.
var publishGit planstore.GitRunner = planstore.ExecGit{}

// publishTokens lists the stored credential tokens that publish must not commit; tests replace it.
var publishTokens = func(p paths.Paths) func() ([]string, error) {
	return credentials.ForPaths(p).Tokens
}

// newPlanPublishCommand is `agi run plan publish [--plan <name>] [--project <dir>] [--to upstream|origin]`: it checks a JSON
// plan, then commits and pushes only its directory. It is optional; plain git always works, and
// see docs/plans.md for what the checks refuse.
func newPlanPublishCommand() *cobra.Command {
	var plan, project, to string
	cmd := &cobra.Command{
		Use:   "publish",
		Short: "check a JSON plan, then commit and push only its directory",
		Args:  noArgsUsage,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if to != "" && to != "upstream" && to != "origin" {
				return usageErrorf("--to expects upstream or origin")
			}
			store, p, err := resolvePlan(cmd, project, plan)
			if err != nil {
				return err
			}
			app := newApp(cmd)
			var ask func(planstore.PushQuestion) (planstore.PushTarget, error)
			if planTerminal(cmd) {
				in := bufio.NewReader(cmd.InOrStdin())
				out := cmd.OutOrStdout()
				ask = func(q planstore.PushQuestion) (planstore.PushTarget, error) {
					return askPushTarget(in, out, q)
				}
			}
			rep, err := planstore.Publish(cmd.Context(), store.Info.Root, p, planstore.PublishOptions{
				Git:    publishGit,
				Tokens: publishTokens(app.Paths()),
				Target: planstore.PushTarget(to),
				Ask:    ask,
			})
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if rep.Cancelled {
				_, _ = fmt.Fprintf(w, "cancelled; plan %s was not committed or pushed\n", p.ID)
				return nil
			}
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
	cmd.Flags().StringVar(&to, "to", "", "push target when the branch's upstream is not origin's same-named branch: upstream or origin")
	return cmd
}

// askPushTarget shows the push target question on out and reads the answer from in: 1 or upstream,
// 2 or origin, 3 or cancel. Anything else asks again; the end of input cancels.
func askPushTarget(in *bufio.Reader, out io.Writer, q planstore.PushQuestion) (planstore.PushTarget, error) {
	_, _ = fmt.Fprintf(out, "origin is the default remote of this repository (%s).\n", q.OriginURL)
	_, _ = fmt.Fprintf(out, "The upstream of this branch is %s, the remote branch %s tracks; it can be on a different remote, for example a fork.\n", q.Upstream, q.Branch)
	_, _ = fmt.Fprintf(out, "Where should the plan be pushed?\n  1) upstream: %s\n  2) origin: origin %s\n  3) cancel\nChoose 1, 2 or 3: ", q.Upstream, q.Branch)
	for {
		line, err := in.ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "1", "upstream":
			return planstore.PushUpstream, nil
		case "2", "origin":
			return planstore.PushOrigin, nil
		case "3", "cancel":
			return planstore.PushCancel, nil
		}
		if err != nil {
			if err == io.EOF {
				return planstore.PushCancel, nil
			}
			return planstore.PushCancel, err
		}
		_, _ = fmt.Fprint(out, "Enter 1, 2 or 3: ")
	}
}
