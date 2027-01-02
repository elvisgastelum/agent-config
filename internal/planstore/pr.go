package planstore

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/content"
)

// PlanPull is the pull request of a plan branch. This package does not know the git servers: the
// caller makes it from provider.PR.
type PlanPull struct {
	URL         string
	Base        string // the target branch
	Open        bool
	Merged      bool   // neither Open nor Merged: closed
	MergeCommit string // the commit that put a merged one on its base branch, "" when not known
}

// NewPlanPull is a pull request to open.
type NewPlanPull struct{ Head, Base, Title, Body string }

// PlanForge is the git server of origin, as provider.Forge.
type PlanForge interface {
	Find(ctx context.Context, head string) (*PlanPull, error) // the newest one of a branch, or nil
	Open(ctx context.Context, n NewPlanPull) (PlanPull, error)
	OpenCommand(n NewPlanPull) string // the command that opens n by hand, "" when there is none
}

// PlanPROptions tunes PublishPlanPR.
type PlanPROptions struct {
	PlanCommitOptions
	Target  string                                       // the branch of origin that the pull request goes into
	Connect func(ctx context.Context) (PlanForge, error) // called only after the commit
	// OpenCommand is the command that opens a pull request by hand when Connect failed, "" when it is
	// not known. nil: never known.
	OpenCommand func(ctx context.Context, n NewPlanPull) string
	Again       string // the command line that runs this publish again, for messages
}

// PlanPRReport says what PublishPlanPR did. It is also filled when PublishPlanPR fails.
type PlanPRReport struct {
	PlanCommitReport
	Pushed    bool      // this run pushed the plan branch
	PR        *PlanPull // the pull request of the plan branch, or nil
	Opened    bool      // this run opened PR
	Leftovers []string  // temporary checkouts that could not be removed
}

// PlanPRError means that the plan is committed on its plan branch, and a later step did not happen.
type PlanPRError struct {
	Plan, Branch, Commit string
	Problem              string // what did not work, redacted
	OnOrigin             bool   // the plan branch is on origin
	Unsure               bool   // the push may have reached origin
	Steps                string // what to run by hand, each line indented
	Again                string // the command that runs the publish again
	Err                  error  // the cause, for errors.Is; its text may hold a secret
}

// Error says what is done, what is not, and how to finish.
func (e *PlanPRError) Error() string {
	where := "Nothing was pushed"
	if e.OnOrigin {
		where = "The branch is pushed to origin"
	} else if e.Unsure {
		where = "The push may still have reached origin"
	}
	return fmt.Sprintf("plan %s is committed as %s on the branch %s, but %s\n%s, and the plan files stay as they are. To finish by hand, from the project folder:\n%s\nThen, or when the cause is fixed, run the same command again. It makes only the steps that are missing:\n  %s",
		e.Plan, shortSHA(e.Commit), e.Branch, e.Problem, where, e.Steps, e.Again)
}

// Unwrap returns the cause.
func (e *PlanPRError) Unwrap() error { return e.Err }

// PublishPlanPR commits the plan p on its plan branch (CommitPlanBranch), pushes that branch to origin
// and opens a pull request into opt.Target. The checkout stays as it is.
//
// Each step is skipped when it is done already, so a failed run can be run again: the local plan branch
// keeps the commit, origin says whether it is pushed, and the server whether it has a pull request.
// The server is asked before the push, so nothing is pushed when its tool cannot be used. After the
// commit every failure is a *PlanPRError.
//
// This is only the first publish of a plan. When origin has the plan branch and it holds another
// version, or when its pull request was closed or merged elsewhere, nothing is changed.
func PublishPlanPR(ctx context.Context, root string, p Plan, opt PlanPROptions) (PlanPRReport, error) {
	rep := PlanPRReport{PlanCommitReport: PlanCommitReport{Branch: PlanBranch(p)}}
	if p.Repo != nil {
		return rep, p.errInRepo("publish is for plans in this repository's " + content.PlansDir)
	}
	if opt.Target == rep.Branch {
		return rep, &PublishRefusedError{Plan: p.ID, Check: "target branch", Problems: []string{opt.Target + " is the branch of the plan itself"},
			Fix: "choose the branch that the plan goes into, then publish again"}
	}
	gitIn, tokens, err := opt.runners(ctx)
	if err != nil {
		return rep, err
	}
	git := gitIn(root)
	base, ancestor, err := PlanCommitBase(ctx, root, p, opt.Target, opt.PlanCommitOptions)
	if err != nil {
		return rep, err
	}
	if opt.Published, err = fetchBranch(git, rep.Branch); err != nil {
		return rep, fmt.Errorf("cannot read %s from origin: %w", rep.Branch, err)
	}
	rep.PlanCommitReport, err = CommitPlanBranch(ctx, root, p, base, ancestor, opt.PlanCommitOptions)
	if rep.Leftover != "" {
		rep.Leftovers = append(rep.Leftovers, rep.Leftover)
	}
	if err != nil {
		return rep, err
	}
	onOrigin, unsure := opt.Published != "", false
	if rep.NothingToPublish {
		if onOrigin {
			// Only for the report: a server that cannot be asked changes nothing here.
			if forge, err := opt.Connect(ctx); err == nil {
				rep.PR, _ = forge.Find(ctx, rep.Branch)
			}
		}
		return rep, ctx.Err()
	}

	folder := content.PlansDir + "/" + p.ID
	pull := NewPlanPull{Head: rep.Branch, Base: opt.Target, Title: "plan: publish " + p.ID,
		Body: fmt.Sprintf("This pull request holds the plan `%s`, in the folder `%s`.", p.ID, folder)}
	var forge PlanForge
	fail := func(problem string, cause error) error {
		e := &PlanPRError{Plan: p.ID, Branch: rep.Branch, Commit: rep.Commit, Problem: problem, OnOrigin: onOrigin, Unsure: unsure, Again: opt.Again, Err: cause}
		if cause != nil {
			e.Problem += ": " + redact(cause.Error(), tokens)
		}
		command := ""
		if forge != nil {
			command = forge.OpenCommand(pull)
		} else if opt.OpenCommand != nil {
			command = opt.OpenCommand(context.WithoutCancel(ctx), pull)
		}
		if command == "" {
			command = fmt.Sprintf("(open a pull request, or merge request, on the server of origin)\n    from:  %s\n    into:  %s\n    title: %s\n    body:  %s",
				pull.Head, pull.Base, pull.Title, pull.Body)
		}
		e.Steps = "  " + command
		if !onOrigin {
			e.Steps = "  git push origin " + rep.Branch + "\n" + e.Steps
		}
		return e
	}

	connected, err := opt.Connect(ctx)
	if err != nil {
		return rep, fail("its pull request cannot be opened", err)
	}
	forge = connected
	pr, err := forge.Find(ctx, rep.Branch)
	if err != nil {
		return rep, fail("agi cannot look for its pull request", err)
	}
	if pr != nil && pr.Merged && pr.MergeCommit != "" && pr.MergeCommit != rep.Commit {
		// A commit made after that merge is not in it: it is from an earlier publish of the plan. A
		// fast-forward merge has the plan commit itself as its merge commit.
		if _, err := git(nil, nil, "merge-base", "--is-ancestor", pr.MergeCommit, rep.Commit); err == nil {
			pr = nil
		}
	}
	if pr != nil && !pr.Open {
		how := "closed without a merge"
		if pr.Merged {
			how = fmt.Sprintf("merged into %s, and %s on origin does not hold this plan", pr.Base, opt.Target)
		}
		rep.PR = pr
		return rep, fail(fmt.Sprintf("its pull request %s was %s. This agi does not open another one for the same branch", pr.URL, how), nil)
	}
	if pr == nil && rep.Held {
		return rep, &PublishRefusedError{Plan: p.ID, Check: "plan branch",
			Problems: []string{fmt.Sprintf("%s on origin holds this plan, but it was not made for %s and has no open pull request", rep.Branch, opt.Target)},
			Fix:      "publish with the --base it was made for, or look at it with \"git log origin/" + rep.Branch + "\" and open the pull request by hand"}
	}
	if !onOrigin {
		// From a temporary checkout of the commit, so that pre-push hooks see what is pushed. The two
		// options keep the settings of the user from pushing tags or submodules too.
		leftover, err := WithCheckout(ctx, root, rep.Commit, opt.PlanCommitOptions, func(git func(args ...string) ([]byte, error)) error {
			_, err := git("push", "--no-follow-tags", "--recurse-submodules=no", "origin", "HEAD:refs/heads/"+rep.Branch)
			return err
		})
		if leftover != "" {
			rep.Leftovers = append(rep.Leftovers, leftover)
		}
		if err != nil {
			// The branch can be there all the same: the connection broke late, or the run was stopped.
			cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			if gitIn, _, tokenErr := opt.runners(cctx); tokenErr != nil {
				unsure = true
			} else if tip, lsErr := originTip(gitIn(root), rep.Branch); lsErr != nil {
				unsure = true
			} else {
				onOrigin = tip == rep.Commit
				unsure = !onOrigin && ctx.Err() != nil
			}
			return rep, fail("the push to origin failed", err)
		}
		onOrigin, rep.Pushed = true, true
	}
	if pr == nil {
		opened, err := forge.Open(ctx, pull)
		if err != nil {
			return rep, fail("opening its pull request failed", err)
		}
		pr, rep.Opened = &opened, true
	}
	rep.PR = pr
	return rep, nil
}

// fetchBranch fetches a branch of origin and returns its tip, or "" when origin does not have it.
func fetchBranch(git gitFunc, branch string) (string, error) {
	tip, err := originTip(git, branch)
	if err != nil || tip == "" {
		return "", err
	}
	tracking := "refs/remotes/origin/" + branch
	if _, err := git(nil, nil, "fetch", "-q", "--no-tags", "--no-recurse-submodules", "origin", "+refs/heads/"+branch+":"+tracking); err != nil {
		return "", err
	}
	return commitID(git, tracking)
}

// originTip asks origin for the tip of a branch, "" when it does not have it. It fetches nothing.
func originTip(git gitFunc, branch string) (string, error) {
	ref := "refs/heads/" + branch
	out, err := git(nil, nil, "ls-remote", "--heads", "origin", ref)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[1] == ref {
			return f[0], nil
		}
	}
	return "", nil
}
