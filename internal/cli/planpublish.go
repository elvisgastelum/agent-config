package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/credentials"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	"github.com/elvisgastelum/agent-config/internal/provider"
)

// publishGit runs git for `agi run plan publish`; tests replace it.
var publishGit planstore.GitRunner = planstore.ExecGit{}

// publishTokens lists the stored credential tokens that publish must not commit; tests replace it.
var publishTokens = func(p paths.Paths) func() ([]string, error) {
	return credentials.ForPaths(p).Tokens
}

// publishForge runs git and the tool of the git server for `agi run plan publish --pr`; tests replace it.
var publishForge provider.InputRunner = provider.ExecRunner{}

// newPlanPublishCommand is `agi run plan publish [--plan <name>] [--project <dir>] [--to upstream|origin]`: it checks a JSON
// plan, then commits and pushes only its directory. With `--pr --base <branch>` the plan goes on a
// branch of its own and into a pull request instead (publishPlanPR). It is optional; plain git always works, and
// see docs/plans.md for what the checks refuse.
func newPlanPublishCommand() *cobra.Command {
	var plan, project, to, base string
	var pr bool
	cmd := &cobra.Command{
		Use:  "publish",
		Args: noArgsUsage,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if to != "" && to != "upstream" && to != "origin" {
				return usageErrorf("--to expects upstream or origin")
			}
			switch {
			case pr && cmd.Flags().Changed("to"):
				return usageErrorf("--pr pushes the plan to its own branch on origin, so it takes no --to")
			case pr && base == "":
				return usageErrorf("--pr needs --base <branch>, the branch of origin that the pull request goes into")
			case !pr && cmd.Flags().Changed("base"):
				return usageErrorf("--base needs --pr")
			}
			store, p, err := resolvePlan(cmd, project, plan)
			if err != nil {
				return err
			}
			if pr {
				return publishPlanPR(cmd, store, p, project, base)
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
	cmd.Flags().BoolVar(&pr, "pr", false, "commit the plan on a branch of its own, push that branch and open a pull request, or merge request, into --base")
	cmd.Flags().StringVar(&base, "base", "", "with --pr: the branch of origin that the pull request goes into")
	return cmd
}

// publishPlanPR is `agi run plan publish --pr --base <branch>`. Only plans that the team shares go out:
// not those of a solo repository, nor those of a plan repo, which agi sends itself.
func publishPlanPR(cmd *cobra.Command, store planstore.Store, p planstore.Plan, project, base string) error {
	app := newApp(cmd)
	root := store.Info.Root
	s, err := plansettings.Load(app.Paths().ConfigPath(), root)
	if err != nil {
		return err
	}
	switch {
	case p.Repo != nil || s.Tracking == plansettings.TrackingPlanRepo:
		return fmt.Errorf("refusing to publish plan %s: the plans of this repository are in a plan repo, and agi sends those to the team by itself", p.ID)
	case s.Tracking != plansettings.TrackingGit && s.Tracking != plansettings.TrackingKaneo:
		return fmt.Errorf("refusing to publish plan %s: its tracking is %s, so the plan stays on this computer; to share the plans of this repository, set tracking to git or kaneo in .plans/settings.json",
			p.ID, s.Tracking)
	}
	again := "agi run plan publish --plan " + provider.ShellWord(p.ID) + " --pr --base " + provider.ShellWord(base)
	if project != "" {
		again += " --project " + provider.ShellWord(root)
	}
	ctx, stop := untilStopped(cmd.Context())
	defer stop()
	context.AfterFunc(ctx, stop) // a second signal ends agi at once
	kind := "pull request"
	rep, err := planstore.PublishPlanPR(ctx, root, p, planstore.PlanPROptions{
		PlanCommitOptions: planstore.PlanCommitOptions{Git: publishGit, Tokens: publishTokens(app.Paths())},
		Target:            base,
		Connect: func(ctx context.Context) (planstore.PlanForge, error) {
			forge, err := provider.Connect(ctx, publishForge, root, s.Hosts)
			if err != nil {
				return nil, err
			}
			if forge.Kind == planrepo.ProviderGitLab {
				kind = "merge request"
			}
			return planForge{forge}, nil
		},
		OpenCommand: func(ctx context.Context, n planstore.NewPlanPull) string {
			return provider.OpenCommand(ctx, publishForge, root, s.Hosts, provider.NewPR(n))
		},
		Again: again,
	})
	for _, dir := range rep.Leftovers {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: the temporary checkout %s could not be removed; remove it with: git worktree remove --force %s\n", dir, provider.ShellWord(dir))
	}
	if err != nil {
		return err
	}
	w := cmd.OutOrStdout()
	commit := rep.Commit
	if len(commit) > 7 {
		commit = commit[:7]
	}
	switch {
	case rep.NothingToPublish:
		_, _ = fmt.Fprintf(w, "plan %s has no changes to publish: %s on origin holds it already; nothing committed or pushed\n", p.ID, base)
		if rep.PR != nil {
			state := "closed"
			if rep.PR.Open {
				state = "open"
			} else if rep.PR.Merged {
				state = "merged"
			}
			_, _ = fmt.Fprintf(w, "%s of %s (%s): %s\n", kind, rep.Branch, state, rep.PR.URL)
		}
		return nil
	case rep.Existing && !rep.Pushed && !rep.Opened:
		_, _ = fmt.Fprintf(w, "plan %s is published already: commit %s on %s; nothing committed or pushed\n", p.ID, commit, rep.Branch)
	case rep.Pushed:
		_, _ = fmt.Fprintf(w, "published plan %s: commit %s, pushed to origin %s\n", p.ID, commit, rep.Branch)
	default:
		_, _ = fmt.Fprintf(w, "published plan %s: commit %s was on origin %s already\n", p.ID, commit, rep.Branch)
	}
	verb := "open"
	if rep.Opened {
		verb = "opened"
	}
	_, _ = fmt.Fprintf(w, "%s %s into %s: %s\n", verb, kind, rep.PR.Base, rep.PR.URL)
	if rep.PR.Base != base {
		_, _ = fmt.Fprintf(w, "it keeps its base %s; --base %s was not applied\n", rep.PR.Base, base)
	}
	return nil
}

// planForge is a provider.Forge as planstore.PublishPlanPR takes it.
type planForge struct{ f *provider.Forge }

func (p planForge) Find(ctx context.Context, head string) (*planstore.PlanPull, error) {
	pr, err := p.f.Find(ctx, head)
	if err != nil || pr == nil {
		return nil, err
	}
	pull := planPull(*pr)
	return &pull, nil
}

func (p planForge) Open(ctx context.Context, n planstore.NewPlanPull) (planstore.PlanPull, error) {
	pr, err := p.f.Open(ctx, provider.NewPR(n))
	return planPull(pr), err
}

func (p planForge) OpenCommand(n planstore.NewPlanPull) string {
	return p.f.OpenCommand(provider.NewPR(n))
}

func planPull(pr provider.PR) planstore.PlanPull {
	return planstore.PlanPull{URL: pr.URL, Base: pr.BaseRefName, Open: pr.State == provider.StateOpen,
		Merged: pr.State == provider.StateMerged, MergeCommit: pr.MergeCommit}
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
