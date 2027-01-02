package planstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// prForge is a PlanForge that holds the one pull request of the plan branch.
type prForge struct {
	pr      *PlanPull
	opened  []NewPlanPull
	openErr error
	onFind  func()
	onOpen  func() error
}

func (f *prForge) Find(context.Context, string) (*PlanPull, error) {
	if f.onFind != nil {
		f.onFind()
	}
	return f.pr, nil
}

func (f *prForge) Open(_ context.Context, n NewPlanPull) (PlanPull, error) {
	if f.onOpen != nil {
		if err := f.onOpen(); err != nil {
			return PlanPull{}, err
		}
	}
	if f.openErr != nil {
		return PlanPull{}, f.openErr
	}
	f.opened = append(f.opened, n)
	f.pr = &PlanPull{URL: "https://example.com/pr/1", Base: n.Base, Open: true}
	return *f.pr, nil
}

func (f *prForge) OpenCommand(NewPlanPull) string { return "open-by-hand" }

// prPushes is a GitRunner that records the arguments of each push.
func prPushes(pushes *[][]string) GitRunner {
	return ckGit{before: func(args []string) error {
		if slices.Contains(args, "push") {
			*pushes = append(*pushes, slices.Clone(args))
		}
		return nil
	}}
}

func prOptions(f *prForge, target string, pushes *[][]string) PlanPROptions {
	return PlanPROptions{
		PlanCommitOptions: PlanCommitOptions{Git: prPushes(pushes)},
		Target:            target,
		Connect:           func(context.Context) (PlanForge, error) { return f, nil },
		Again:             "agi publish again",
	}
}

// prRemoteTip is the plan branch of the bare remote, "" when it has none.
func prRemoteTip(t *testing.T, remote string) string {
	t.Helper()
	return pgit(t, remote, "for-each-ref", "--format=%(objectname)", ckRef)
}

// prRun publishes and asserts that it left no temporary checkout.
func prRun(t *testing.T, ctx context.Context, root string, p Plan, opt PlanPROptions) (PlanPRReport, error) {
	t.Helper()
	worktrees := pgit(t, root, "worktree", "list", "--porcelain")
	rep, err := PublishPlanPR(ctx, root, p, opt)
	ckNoLeftovers(t, root, worktrees)
	return rep, err
}

func prFirst(t *testing.T, root string, p Plan, f *prForge, target string) PlanPRReport {
	t.Helper()
	var pushes [][]string
	rep, err := prRun(t, context.Background(), root, p, prOptions(f, target, &pushes))
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Pushed || !rep.Opened || len(pushes) != 1 {
		t.Fatalf("report = %+v, pushes = %v", rep, pushes)
	}
	return rep
}

// prMerge merges the plan branch into main on the remote with a merge commit and returns it.
func prMerge(t *testing.T, remote string) string {
	t.Helper()
	other := ckClone(t, remote)
	pgit(t, other, "merge", "-q", "--no-ff", "-m", "merge plan", "origin/"+ckBranch)
	pgit(t, other, "push", "-q", "origin", "main")
	return pgit(t, other, "rev-parse", "HEAD")
}

func TestPublishPlanPRRefusesBeforeGit(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		repo         bool
	}{
		{"plan repo", "main", true},
		{"target is the plan branch", ckBranch, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, remote := ckRepo(t)
			p := ckWritten(t, root)
			if tc.repo {
				p.Repo = &planrepo.Clone{}
			}
			var calls [][]string
			opt := PlanPROptions{Target: tc.target,
				PlanCommitOptions: PlanCommitOptions{Git: ckGit{before: func(args []string) error {
					calls = append(calls, args)
					return nil
				}}},
				Connect: func(context.Context) (PlanForge, error) {
					t.Error("Connect was called")
					return &prForge{}, nil
				}}
			rep, err := prRun(t, context.Background(), root, p, opt)
			if err == nil || rep.Commit != "" {
				t.Fatalf("report = %+v, error = %v", rep, err)
			}
			var ref *PublishRefusedError
			if !tc.repo && (!errors.As(err, &ref) || ref.Check != "target branch") {
				t.Errorf("error = %v", err)
			}
			if len(calls) != 0 || ckTip(t, root) != "" || prRemoteTip(t, remote) != "" {
				t.Errorf("git calls = %v", calls)
			}
		})
	}
}

func TestPublishPlanPROrder(t *testing.T) {
	root, remote := ckRepo(t)
	p := ckWritten(t, root)
	var steps []string
	state := func(step string, pushed bool) {
		t.Helper()
		steps = append(steps, step)
		local, there := ckTip(t, root), prRemoteTip(t, remote)
		if local == "" || (pushed && there != local) || (!pushed && there != "") {
			t.Errorf("at %s: local = %q, remote = %q", step, local, there)
		}
	}
	f := &prForge{onFind: func() { state("find", false) }, onOpen: func() error { state("open", true); return nil }}
	var pushes [][]string
	opt := prOptions(f, "main", &pushes)
	opt.Connect = func(context.Context) (PlanForge, error) {
		state("connect", false)
		return f, nil
	}
	rep, err := prRun(t, context.Background(), root, p, opt)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(steps, []string{"connect", "find", "open"}) {
		t.Errorf("steps = %v", steps)
	}
	if !rep.Pushed || !rep.Opened || rep.PR == nil || rep.Commit != prRemoteTip(t, remote) {
		t.Errorf("report = %+v", rep)
	}
	if len(f.opened) != 1 || f.opened[0].Head != ckBranch || f.opened[0].Base != "main" || f.opened[0].Title != ckTitle {
		t.Errorf("opened = %+v", f.opened)
	}
}

func TestPublishPlanPRPushArguments(t *testing.T) {
	for _, hooks := range []string{"", "ckhooks"} {
		t.Run("hooksPath "+hooks, func(t *testing.T) {
			root, _ := ckRepo(t)
			p := ckWritten(t, root)
			if hooks != "" {
				pgit(t, root, "config", "core.hooksPath", hooks)
			}
			var pushes [][]string
			if _, err := prRun(t, context.Background(), root, p, prOptions(&prForge{}, "main", &pushes)); err != nil {
				t.Fatal(err)
			}
			if len(pushes) != 1 {
				t.Fatalf("pushes = %v", pushes)
			}
			args := pushes[0]
			if hooks != "" {
				if len(args) < 2 || args[0] != "-c" || !strings.HasPrefix(args[1], "core.hooksPath=") {
					t.Fatalf("args = %v", args)
				}
				args = args[2:]
			}
			want := []string{"push", "--no-follow-tags", "--recurse-submodules=no", "origin", "HEAD:" + ckRef}
			if !slices.Equal(args, want) {
				t.Errorf("args = %v, want %v", args, want)
			}
		})
	}
}

func TestPublishPlanPRHeld(t *testing.T) {
	for _, open := range []bool{true, false} {
		name := "no pull request"
		if open {
			name = "open pull request"
		}
		t.Run(name, func(t *testing.T) {
			root, remote := ckRepo(t)
			p := ckWritten(t, root)
			other := ckClone(t, remote)
			pgit(t, other, "checkout", "-q", "-b", "dev")
			ckFile(t, other, "dev.txt", "d\n")
			ckCommit(t, other, "only on dev", true)
			f := &prForge{}
			first := prFirst(t, root, p, f, "dev")
			if !open {
				f.pr = nil
			}
			f.opened = nil

			var pushes [][]string
			rep, err := prRun(t, context.Background(), root, p, prOptions(f, "main", &pushes))
			if open {
				if err != nil || !rep.Existing || !rep.Held || rep.Commit != first.Commit || rep.PR == nil || rep.PR != f.pr {
					t.Errorf("report = %+v, error = %v", rep, err)
				}
			} else {
				var ref *PublishRefusedError
				if !errors.As(err, &ref) || ref.Check != "plan branch" {
					t.Errorf("error = %v", err)
				}
			}
			if rep.Pushed || rep.Opened || len(pushes) != 0 || len(f.opened) != 0 || prRemoteTip(t, remote) != first.Commit {
				t.Errorf("report = %+v, pushes = %v, opened = %v", rep, pushes, f.opened)
			}
		})
	}
}

func TestPublishPlanPRMergedBefore(t *testing.T) {
	for _, known := range []bool{true, false} {
		name := "no merge commit"
		if known {
			name = "merge commit in the new commit"
		}
		t.Run(name, func(t *testing.T) {
			root, remote := ckRepo(t)
			p := ckWritten(t, root)
			f := &prForge{}
			prFirst(t, root, p, f, "main")
			merge := prMerge(t, remote)
			pgit(t, remote, "update-ref", "-d", ckRef)
			// The plan files are untracked here and the same as the merged ones.
			pgit(t, root, "fetch", "-q", "origin")
			pgit(t, root, "reset", "-q", "--hard", "origin/main")
			pubWrite(t, p, "tickets/T1.json", strings.Replace(pubTicket, "TITLE", "second", 1))
			f.pr.Open, f.pr.Merged, f.opened = false, true, nil
			if known {
				f.pr.MergeCommit = merge
			}

			var pushes [][]string
			rep, err := prRun(t, context.Background(), root, p, prOptions(f, "main", &pushes))
			if known {
				if err != nil || !rep.Pushed || !rep.Opened || len(f.opened) != 1 || prRemoteTip(t, remote) != rep.Commit {
					t.Errorf("report = %+v, error = %v", rep, err)
				}
				return
			}
			var pe *PlanPRError
			if !errors.As(err, &pe) {
				t.Fatalf("error = %v, report = %+v", err, rep)
			}
			if pe.OnOrigin || rep.Opened || len(pushes) != 0 || len(f.opened) != 0 || prRemoteTip(t, remote) != "" {
				t.Errorf("report = %+v, error = %v", rep, err)
			}
		})
	}
}

// A fast-forward merge has the plan commit itself as its merge commit: that is no earlier publish.
func TestPublishPlanPRFastForwardedElsewhere(t *testing.T) {
	root, _ := ckRepo(t)
	p := ckWritten(t, root)
	f := &prForge{}
	first := prFirst(t, root, p, f, "main")
	f.pr.Open, f.pr.Merged, f.pr.Base, f.pr.MergeCommit, f.opened = false, true, "dev", first.Commit, nil
	rep, err := prRun(t, context.Background(), root, p, prOptions(f, "main", nil))
	var pe *PlanPRError
	if !errors.As(err, &pe) || rep.Opened || len(f.opened) != 0 {
		t.Errorf("report = %+v, error = %v", rep, err)
	}
}

func TestPublishPlanPRCancelledPush(t *testing.T) {
	root, remote := ckRepo(t)
	p := ckWritten(t, root)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &prForge{}
	var pushes [][]string
	opt := prOptions(f, "main", &pushes)
	opt.Git = ckGit{before: func(args []string) error {
		if slices.Contains(args, "push") {
			cancel()
		}
		return nil
	}}
	rep, err := prRun(t, ctx, root, p, opt)
	var pe *PlanPRError
	if !errors.As(err, &pe) || !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, report = %+v", err, rep)
	}
	if pe.OnOrigin || rep.Pushed || len(f.opened) != 0 || len(rep.Leftovers) != 0 {
		t.Errorf("report = %+v, error = %v", rep, err)
	}
	if rep.Commit == "" || ckTip(t, root) != rep.Commit || prRemoteTip(t, remote) != "" {
		t.Errorf("local = %q, remote = %q, report = %+v", ckTip(t, root), prRemoteTip(t, remote), rep)
	}
}

// A run that is stopped does not wait for a hook that goes on.
func TestPublishPlanPRStoppedInAHook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hook that goes on keeps the temporary folders open")
	}
	root, _ := ckRepo(t)
	p := ckWritten(t, root)
	started := filepath.Join(t.TempDir(), "started")
	ckHook(t, filepath.Join(root, ".git", "hooks"), "pre-push", "echo x > '"+started+"'\nsleep 20")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(started); err == nil {
				cancel()
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	var pushes [][]string
	begin := time.Now()
	_, err := PublishPlanPR(ctx, root, p, prOptions(&prForge{}, "main", &pushes))
	var pe *PlanPRError
	if !errors.As(err, &pe) || !errors.Is(err, context.Canceled) || !pe.Unsure {
		t.Errorf("error = %v", err)
	}
	if took := time.Since(begin); took > 17*time.Second {
		t.Errorf("waited %s for the hook", took)
	}
}

// The push reports a failure, but origin has the branch.
func TestPublishPlanPRPushedAllTheSame(t *testing.T) {
	root, remote := ckRepo(t)
	p := ckWritten(t, root)
	f := &prForge{}
	var pushes [][]string
	opt := prOptions(f, "main", &pushes)
	opt.Git = ckGit{before: func(args []string) error {
		if slices.Contains(args, "push") {
			pgit(t, root, "push", "-q", "origin", ckRef+":"+ckRef)
			return errors.New("git push: the connection broke")
		}
		return nil
	}}
	rep, err := prRun(t, context.Background(), root, p, opt)
	var pe *PlanPRError
	if !errors.As(err, &pe) || !pe.OnOrigin || strings.Contains(pe.Steps, "git push") || prRemoteTip(t, remote) != rep.Commit {
		t.Fatalf("error = %v, report = %+v", err, rep)
	}
	rep, err = prRun(t, context.Background(), root, p, prOptions(f, "main", &pushes))
	if err != nil || rep.Pushed || !rep.Opened {
		t.Errorf("second run: report = %+v, error = %v", rep, err)
	}
}

func TestPublishPlanPRCancelledOpen(t *testing.T) {
	root, remote := ckRepo(t)
	p := ckWritten(t, root)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &prForge{onOpen: func() error { cancel(); return ctx.Err() }}
	var pushes [][]string
	rep, err := prRun(t, ctx, root, p, prOptions(f, "main", &pushes))
	var pe *PlanPRError
	if !errors.As(err, &pe) || !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, report = %+v", err, rep)
	}
	if !pe.OnOrigin || !strings.Contains(err.Error(), "The branch is pushed to origin") || strings.Contains(err.Error(), "git push") {
		t.Errorf("message = %q", err.Error())
	}
	if !rep.Pushed || prRemoteTip(t, remote) != rep.Commit {
		t.Errorf("report = %+v", rep)
	}

	f.onOpen, pushes = nil, nil
	again, err := prRun(t, context.Background(), root, p, prOptions(f, "main", &pushes))
	if err != nil {
		t.Fatal(err)
	}
	if again.Pushed || !again.Opened || len(pushes) != 0 || len(f.opened) != 1 || again.Commit != rep.Commit {
		t.Errorf("report = %+v, pushes = %v", again, pushes)
	}
}

func TestPublishPlanPRTeammateCommit(t *testing.T) {
	root, remote := ckRepo(t)
	p := ckWritten(t, root)
	f := &prForge{}
	prFirst(t, root, p, f, "main")
	other := ckClone(t, remote)
	pgit(t, other, "checkout", "-q", ckBranch)
	ckFile(t, other, ckDir+"/tickets/T1.json", strings.Replace(pubTicket, "TITLE", "theirs", 1))
	theirs := ckCommit(t, other, "teammate", true)
	f.opened = nil

	var pushes [][]string
	opt := prOptions(f, "main", &pushes)
	opt.Connect = func(context.Context) (PlanForge, error) {
		t.Error("Connect was called")
		return f, nil
	}
	rep, err := prRun(t, context.Background(), root, p, opt)
	var ref *PublishRefusedError
	if !errors.As(err, &ref) || ref.Check != "plan branch" {
		t.Fatalf("error = %v, report = %+v", err, rep)
	}
	if rep.Pushed || len(pushes) != 0 || len(f.opened) != 0 || prRemoteTip(t, remote) != theirs {
		t.Errorf("report = %+v, pushes = %v", rep, pushes)
	}
}

func TestPublishPlanPRRedactsToken(t *testing.T) {
	token := "agi_" + "Zq9x" + strings.Repeat("k7", 8)
	boom := errors.New("401: bad token " + token)
	for _, step := range []string{"connect", "open"} {
		t.Run(step, func(t *testing.T) {
			root, _ := ckRepo(t)
			p := ckWritten(t, root)
			f := &prForge{}
			var pushes [][]string
			opt := prOptions(f, "main", &pushes)
			opt.Tokens = func() ([]string, error) { return []string{token}, nil }
			if step == "connect" {
				opt.Connect = func(context.Context) (PlanForge, error) { return nil, boom }
			} else {
				f.openErr = boom
			}
			rep, err := prRun(t, context.Background(), root, p, opt)
			var pe *PlanPRError
			if !errors.As(err, &pe) || !errors.Is(err, boom) {
				t.Fatalf("error = %v, report = %+v", err, rep)
			}
			if msg := pe.Error(); strings.Contains(msg, token) || !strings.Contains(msg, "401: bad token") {
				t.Errorf("message = %q", msg)
			}
		})
	}
}

func TestPublishPlanPRNothingToPublish(t *testing.T) {
	root, remote := ckRepo(t)
	p := ckWritten(t, root)
	prFirst(t, root, p, &prForge{}, "main")
	prMerge(t, remote)

	connects := 0
	var pushes [][]string
	opt := prOptions(&prForge{}, "main", &pushes)
	opt.Connect = func(context.Context) (PlanForge, error) {
		connects++
		return nil, errors.New("no tool")
	}
	rep, err := prRun(t, context.Background(), root, p, opt)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.NothingToPublish || rep.PR != nil || rep.Pushed || rep.Opened || len(pushes) != 0 || connects != 1 {
		t.Errorf("report = %+v, pushes = %v, connects = %d", rep, pushes, connects)
	}
}

func TestCheckoutPublished(t *testing.T) {
	setup := func(t *testing.T) (root, remote string, p Plan, first PlanCommitReport) {
		root, remote = ckRepo(t)
		p = ckWritten(t, root)
		first, _ = ckPublish(t, root, p, PlanCommitOptions{})
		pgit(t, root, "push", "-q", "origin", ckBranch)
		return root, remote, p, first
	}
	t.Run("own commit", func(t *testing.T) {
		root, _, p, first := setup(t)
		pgit(t, root, "branch", "-q", "-D", ckBranch)
		rep, _ := ckPublish(t, root, p, PlanCommitOptions{Published: first.Commit})
		if !rep.Existing || rep.Held || rep.Commit != first.Commit || ckTip(t, root) != "" {
			t.Errorf("report = %+v", rep)
		}
	})
	t.Run("same files in more commits", func(t *testing.T) {
		root, remote, p, _ := setup(t)
		other := ckClone(t, remote)
		pgit(t, other, "checkout", "-q", ckBranch)
		ckFile(t, other, "other.txt", "o\n")
		tip := ckCommit(t, other, "more", true)
		pgit(t, root, "fetch", "-q", "origin")
		rep, _ := ckPublish(t, root, p, PlanCommitOptions{Published: tip})
		if !rep.Existing || !rep.Held || rep.Commit != tip {
			t.Errorf("report = %+v", rep)
		}
	})
	t.Run("changed plan", func(t *testing.T) {
		root, _, p, first := setup(t)
		pubWrite(t, p, "tickets/T1.json", strings.Replace(pubTicket, "TITLE", "second", 1))
		base, ancestor := ckBase(t, root, p)
		ckRefused(t, root, p, base, ancestor, PlanCommitOptions{Published: first.Commit}, "plan branch")
	})
}
