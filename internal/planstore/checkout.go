package planstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitsafe"
)

// PlanBranch is the branch that a plan is published on: plan/<MM-yyyy>-<name>.
func PlanBranch(p Plan) string { return "plan/" + strings.ReplaceAll(p.ID, "/", "-") }

// PlanCommitOptions tunes PlanCommitBase, CommitPlanBranch and WithCheckout.
type PlanCommitOptions struct {
	Git     GitRunner                // nil -> ExecGit{}
	Tokens  func() ([]string, error) // stored credential tokens to look for; nil -> none. Never printed.
	Message string                   // commit title; "" -> "plan: publish <plan id>"
	// Published is the commit of the plan branch on origin, "" when origin does not have it. With it,
	// CommitPlanBranch makes no commit: it reports Published as Existing when that holds the plan, and
	// refuses a changed plan.
	Published string
}

// PlanCommitReport says what CommitPlanBranch did.
type PlanCommitReport struct {
	Branch           string // the plan branch, without refs/heads/
	Commit           string // the commit that holds the plan, at the tip of Branch; "" with NothingToPublish
	Files            int    // paths the new commit changed
	Existing         bool   // Branch already held this plan, so no commit was made
	Held             bool   // with Existing: Published has the same plan files, but is not a commit of its own on base
	NothingToPublish bool   // the base already holds this plan: no commit, no branch
	Leftover         string // the temporary checkout when it could not be removed; "" normally
}

// runners returns git for a folder, with redacted errors, and the tokens it redacts.
func (opt PlanCommitOptions) runners(ctx context.Context) (func(dir string) gitFunc, []string, error) {
	var tokens []string
	if opt.Tokens != nil {
		var err error
		if tokens, err = opt.Tokens(); err != nil {
			return nil, nil, fmt.Errorf("cannot read the stored agi credentials to check for them: %w", err)
		}
	}
	return func(dir string) gitFunc {
		return func(env []string, stdin []byte, args ...string) ([]byte, error) {
			out, err := opt.runner().Git(ctx, dir, env, stdin, args...)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, errors.New(redact(err.Error(), tokens))
			}
			return out, nil
		}
	}, tokens, nil
}

func (opt PlanCommitOptions) runner() GitRunner {
	if opt.Git == nil {
		return ExecGit{}
	}
	return opt.Git
}

// PlanCommitBase fetches target, a branch of origin, and returns the commits that a first publish of
// a plan needs: base, the tip of origin/<target>, and ancestor, the merge base of HEAD and base. The
// ancestor is "" when they share no history. An empty target or one that origin does not have is refused.
func PlanCommitBase(ctx context.Context, root string, p Plan, target string, opt PlanCommitOptions) (base, ancestor string, err error) {
	gitIn, tokens, err := opt.runners(ctx)
	if err != nil {
		return "", "", err
	}
	git := gitIn(root)
	refuse := func(problem string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &PublishRefusedError{Plan: p.ID, Check: "target branch", Problems: []string{problem},
			Fix: "choose a branch that exists on origin, then publish again"}
	}
	if target == "" {
		return "", "", refuse("no target branch is given")
	}
	ref := "refs/heads/" + target
	if _, err := git(nil, nil, "check-ref-format", ref); err != nil {
		return "", "", refuse(fmt.Sprintf("%q is not a branch name", redact(target, tokens)))
	}
	if _, err := git(nil, nil, "remote", "get-url", "origin"); err != nil {
		return "", "", refuse("there is no remote named origin")
	}
	out, err := git(nil, nil, "ls-remote", "--heads", "origin", ref)
	if err != nil {
		return "", "", fmt.Errorf("cannot read the branches of origin: %w", err)
	}
	found := false
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		found = found || (len(f) == 2 && f[1] == ref)
	}
	if !found {
		return "", "", refuse("origin has no branch " + redact(target, tokens))
	}
	tracking := "refs/remotes/origin/" + target
	if _, err := git(nil, nil, "fetch", "-q", "--no-tags", "--no-recurse-submodules", "origin", "+"+ref+":"+tracking); err != nil {
		return "", "", fmt.Errorf("cannot fetch %s from origin: %w", redact(target, tokens), err)
	}
	if base, err = commitID(git, tracking); err != nil {
		return "", "", err
	}
	if _, err := git(nil, nil, "rev-parse", "-q", "--verify", "HEAD"); err != nil {
		return base, "", ctx.Err() // no commit yet
	}
	ancestor, err = mergeBase(git, "HEAD", base)
	return base, ancestor, err
}

// mergeBase returns the best common ancestor of two commits, or "" when they share no history.
func mergeBase(git gitFunc, a, b string) (string, error) {
	out, err := git(nil, nil, "merge-base", a, b)
	if err != nil {
		// git says nothing and exits with 1 when there is none.
		if strings.HasSuffix(err.Error(), "exit status 1") {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// CommitPlanBranch commits the folder of the JSON plan p, as it is in the checkout root, on the
// local branch PlanBranch(p), on top of the commit base. Nothing is pushed. The checkout keeps its
// HEAD, branch, index and files, and nothing of it but the plan files gets into the commit: other
// changes and unpushed commits stay where they are.
//
// base and ancestor come from the caller: for a first publish from PlanCommitBase. ancestor is the
// commit whose plan files the checkout started from, "" for none; mergePlanFiles has the rules.
// .plans/.gitignore is compared the same way, but is never deleted.
//
// It refuses with a *PublishRefusedError, and moves no branch, when the plan is not a written JSON
// plan of this repository, when a file diverged, when a check of Publish fails on the resulting
// folder, when the plan branch holds other commits than base or is checked out, and when a hook
// fails or changes files. Hooks and signing run in a temporary checkout of base (WithCheckout),
// which holds only tracked files: a hook that needs node_modules, say, fails there.
//
// A second call for an unchanged plan makes no second commit: it reports the one of the plan branch
// as Existing.
func CommitPlanBranch(ctx context.Context, root string, p Plan, base, ancestor string, opt PlanCommitOptions) (PlanCommitReport, error) {
	rep := PlanCommitReport{Branch: PlanBranch(p)}
	if p.Repo != nil {
		return rep, p.errInRepo("publish is for plans in this repository's " + content.PlansDir)
	}
	refuse := func(check, fix string, problems ...string) error {
		return &PublishRefusedError{Plan: p.ID, Check: check, Problems: problems, Fix: fix}
	}
	gitIn, tokens, err := opt.runners(ctx)
	if err != nil {
		return rep, err
	}
	git := gitIn(root)

	// 1. plan
	if p.Format != FormatText {
		return rep, refuse("plan", fmt.Sprintf("run \"agi run plan import --plan %s\" to make it a JSON plan first", p.ID),
			"the plan is stored only as SQLite")
	}
	if ok, err := isRegular(filepath.Join(p.Dir, PlanJSON)); err != nil {
		return rep, err
	} else if !ok {
		folder := content.PlansDir + "/" + p.ID
		return rep, refuse("plan",
			fmt.Sprintf("restore the plan first, for example from its plan branch with \"git restore --source=%s -- %s\" (or --source=origin/%s), then publish again",
				rep.Branch, folder, rep.Branch),
			folder+"/"+PlanJSON+" is missing")
	}
	rel, ok := relInside(root, p.Dir)
	if !ok {
		return rep, refuse("plan", "run agi from the checkout that holds the plan, or pass --project <dir>",
			"the plan directory is outside the project")
	}
	data, err := os.ReadFile(filepath.Join(p.Dir, PlanJSON))
	if err != nil {
		return rep, fmt.Errorf("planstore: publish: %w", err)
	}
	const schemaFix = "fix the record file the problem names, or run \"agi run plan import\" if the engine holds the right data"
	row, err := decodeRecord(data, PlanJSON)
	if err != nil {
		return rep, refuse("schema", schemaFix, redact(err.Error(), tokens))
	}
	if status, _ := row["status"].(string); status != PlanWritten {
		return rep, refuse("status", "finish the plan and set its status to "+PlanWritten+", then publish again",
			fmt.Sprintf("the status of the plan is %q, not %q", redact(status, tokens), PlanWritten))
	}
	if base, err = commitID(git, base); err != nil {
		return rep, fmt.Errorf("planstore: publish: base commit: %w", err)
	}
	if ancestor != "" {
		if ancestor, err = commitID(git, ancestor); err != nil {
			return rep, fmt.Errorf("planstore: publish: ancestor commit: %w", err)
		}
	}

	// 2. compare the three versions of the folder
	gi := content.PlansDir + "/.gitignore"
	ancestorFiles, err := commitFiles(git, ancestor, rel, gi)
	if err != nil {
		return rep, err
	}
	baseFiles, err := commitFiles(git, base, rel, gi)
	if err != nil {
		return rep, err
	}
	local, problems, err := localPlanFiles(git, root, rel, ancestorFiles, baseFiles)
	if err != nil {
		return rep, err
	}
	if len(problems) > 0 {
		return rep, refuse("files", "make each one a regular file that git does not ignore and that has no conflict, then publish again", problems...)
	}
	if !local[gi].exists() { // not part of the plan, so its deletion is not published
		delete(ancestorFiles, gi)
		delete(baseFiles, gi)
	}
	changes, diverged := mergePlanFiles(local, ancestorFiles, baseFiles)
	if len(diverged) > 0 {
		return rep, refuse("diverged files",
			fmt.Sprintf("the plan changed both here and on the base %s: bring these files to one version, for example by merging the target branch with git, then publish again", shortSHA(base)),
			diverged...)
	}
	tree, err := changedTree(git, base, changes)
	if err != nil {
		return rep, err
	}

	// 3. the checks of Publish, on the folder that the commit will hold
	entries, err := treeEntries(git, tree, rel, gi)
	if err != nil {
		return rep, err
	}
	blobs, err := readBlobs(git, entries)
	if err != nil {
		return rep, err
	}
	if err := checkResult(ctx, p.ID, rel, entries, blobs); err != nil {
		if ctx.Err() != nil {
			return rep, ctx.Err()
		}
		return rep, refuse("schema", schemaFix, redact(err.Error(), tokens))
	}
	if ok, err := isRegular(p.DB); err == nil && ok {
		if err := checkWorkingCopy(ctx, p.DB); err != nil {
			return rep, refuse("foreign keys",
				fmt.Sprintf("the SQLite working copy %s has dangling references; repair it with agi run query, or delete it (it is gitignored; agi run query rebuilds it from the JSON)", p.DB),
				redact(err.Error(), tokens))
		}
	}
	changed := map[string]bool{}
	for _, c := range changes {
		changed[c.path] = true
	}
	var bad []string
	var scan []treeEntry
	var scanBytes [][]byte
	for i, e := range entries {
		if neverPublished(e.path) {
			bad = append(bad, e.path+" is tracked by git on the base")
		}
		if changed[e.path] {
			scan, scanBytes = append(scan, e), append(scanBytes, blobs[i])
		}
	}
	if len(bad) > 0 {
		return rep, refuse("files", "remove it from the target branch with \"git rm --cached <path>\" and commit, then publish again", bad...)
	}
	if found := scanBlobs(scan, scanBytes, tokens); len(found) > 0 {
		return rep, refuse("secrets", "remove the value (rotate it if it was ever pushed), then publish again", found...)
	}
	if len(changes) == 0 {
		rep.NothingToPublish = true
		return rep, nil
	}

	if opt.Published != "" {
		same, _, err := comparePlanBranch(git, opt.Published, base, tree, rel, changed)
		if err != nil {
			return rep, err
		}
		if !same {
			if rep.Held, err = holdsPlan(git, opt.Published, rel, local); err != nil {
				return rep, err
			}
		}
		if same || rep.Held {
			rep.Commit, rep.Existing = opt.Published, true
			return rep, nil
		}
		return rep, refuse("plan branch",
			fmt.Sprintf("this agi cannot publish a changed plan again yet; look at the published one with \"git log origin/%s\", and add your changes to that branch with plain git", rep.Branch),
			fmt.Sprintf("the plan was published before, and the branch %s on origin (%s) holds another version of it", rep.Branch, shortSHA(opt.Published)))
	}

	// 4. the plan branch: made here, or moved forward from a commit that base holds
	ref := "refs/heads/" + rep.Branch
	old, err := branchTip(git, ref)
	if err != nil {
		return rep, err
	}
	if old != "" {
		same, forward, err := comparePlanBranch(git, old, base, tree, rel, changed)
		if err != nil {
			return rep, err
		}
		if same {
			rep.Commit, rep.Existing = old, true
			return rep, nil
		}
		if !forward {
			return rep, refuse("plan branch",
				fmt.Sprintf("look at it with \"git log %s\"; push or delete it with plain git, then publish again", rep.Branch),
				fmt.Sprintf("the local branch %s holds other commits (%s), which a new plan commit would drop", rep.Branch, shortSHA(old)))
		}
	}
	out, err := git(nil, nil, "worktree", "list", "--porcelain")
	if err != nil {
		return rep, err
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == "branch "+ref {
			return rep, refuse("plan branch", "switch that checkout to another branch with git, then publish again",
				fmt.Sprintf("the branch %s is checked out, and moving it would change that checkout", rep.Branch))
		}
	}

	// 5. commit in a temporary checkout
	title := opt.Message
	if title == "" {
		title = "plan: publish " + p.ID
	}
	fix := manualCommit(rep.Branch, old != "", base, tree, title)
	commit, entered := "", false
	rep.Leftover, err = WithCheckout(ctx, root, base, opt, func(git func(args ...string) ([]byte, error)) error {
		entered = true
		if _, err := git("read-tree", "--reset", "-u", tree); err != nil {
			return err
		}
		touched := func() (string, error) {
			out, err := git("diff", "--name-only", "-z", "--no-ext-diff", "--ignore-submodules=all")
			return string(out), err
		}
		before, err := touched()
		if err != nil {
			return err
		}
		if _, err := git("commit", "-q", "-m", title); err != nil {
			if ctx.Err() != nil {
				return err
			}
			return refuse("commit", fix, "git could not make the commit; a hook or signing may have failed: "+err.Error())
		}
		got, err := git("rev-parse", "HEAD^{tree}")
		if err != nil {
			return err
		}
		parents, err := git("rev-list", "--parents", "-n", "1", "HEAD")
		if err != nil {
			return err
		}
		after, err := touched()
		if err != nil {
			return err
		}
		ids := strings.Fields(string(parents))
		if strings.TrimSpace(string(got)) != tree || len(ids) != 2 || ids[1] != base || after != before {
			return refuse("hooks", fix, "a git hook changed the files or the commit after the checks ran")
		}
		commit = ids[0]
		return nil
	})
	if err != nil {
		if !entered && ctx.Err() == nil {
			return rep, refuse("checkout", fix, "the temporary checkout could not be made: "+err.Error())
		}
		return rep, err
	}

	// 6. move the branch, only from where it was
	was := old
	if was == "" {
		was = strings.Repeat("0", len(commit))
	}
	if _, err := git(nil, nil, "update-ref", "-m", title, ref, commit, was); err != nil {
		return rep, fmt.Errorf("the plan commit %s was made, but the branch %s could not be moved to it: %w", shortSHA(commit), rep.Branch, err)
	}
	rep.Commit, rep.Files = commit, len(changes)
	return rep, nil
}

// manualCommit is the fix of a commit that failed in the temporary checkout: the plain git steps that
// make it by hand from tree, which git keeps for at least two weeks. With exists the plan branch is
// already there, and base holds its commits.
func manualCommit(branch string, exists bool, base, tree, title string) string {
	create := "-b"
	if exists {
		create = "-B"
	}
	dir := "../" + strings.ReplaceAll(branch, "/", "-")
	return strings.Join([]string{
		"The commit is made in a temporary checkout that holds only the files git tracks, so a hook that needs others, such as node_modules, fails there.",
		"No branch was moved. Fix the cause and publish again, or commit the checked plan files by hand, from the project folder:",
		fmt.Sprintf("  git worktree add %s %s %s %s", create, branch, dir, base),
		"  cd " + dir,
		"  git read-tree -m -u HEAD " + tree,
		"  (install what the hook needs there, such as node_modules)",
		"  git commit -m '" + strings.ReplaceAll(title, "'", `'\''`) + "'",
	}, "\n")
}

// WithCheckout makes a temporary checkout of commit, detached, and calls fn with a git that runs in
// it, so hooks and signing run there as they do in the checkout root. It removes the checkout when
// fn returns, also after a failure or a cancelled ctx; leftover is its path when that did not work.
// A relative core.hooksPath stays the folder in root: the hooks in it may be generated files that
// git does not track, which a new checkout would silently lack.
func WithCheckout(ctx context.Context, root, commit string, opt PlanCommitOptions, fn func(git func(args ...string) ([]byte, error)) error) (leftover string, err error) {
	gitIn, _, err := opt.runners(ctx)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "agi-plan-")
	if err != nil {
		return "", fmt.Errorf("planstore: publish: %w", err)
	}
	defer func() {
		// A cancelled run still cleans up.
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if !removeCheckout(cctx, opt.runner(), root, dir) {
			leftover = dir
		}
	}()
	// For a path inside a .plans, git runs in the project that holds it (gitsafe.Folder): then the
	// commands below would hit the user's checkout.
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("planstore: publish: %w", err)
	}
	if gitsafe.OutsidePlans(resolved) != resolved {
		return "", fmt.Errorf("the temporary folder %s is inside a %s folder; set TMPDIR to another one", dir, content.PlansDir)
	}
	var config []string
	if out, err := gitIn(root)(nil, nil, "config", "--type=path", "--get", "core.hooksPath"); err == nil {
		hooks := strings.TrimSpace(string(out))
		if hooks != "" && !filepath.IsAbs(hooks) && !strings.HasPrefix(hooks, "/") {
			config = []string{"-c", "core.hooksPath=" + filepath.Join(root, filepath.FromSlash(hooks))}
		}
	}
	run := func(git gitFunc, args ...string) ([]byte, error) {
		out, err := git(nil, nil, append(append([]string{}, config...), args...)...)
		if err != nil && len(config) > 0 && ctx.Err() == nil {
			// The runner names its first argument; name the command instead.
			err = errors.New(strings.Replace(err.Error(), "git -c:", "git "+args[0]+":", 1))
		}
		return out, err
	}
	if _, err := run(gitIn(root), "worktree", "add", "-q", "--detach", dir, commit); err != nil {
		return "", err
	}
	return "", fn(func(args ...string) ([]byte, error) { return run(gitIn(dir), args...) })
}

// removeCheckout removes the temporary checkout dir and its entry in the repository of root, and
// reports whether the folder is gone. It never prunes: that would also drop other missing worktrees.
func removeCheckout(ctx context.Context, runner GitRunner, root, dir string) bool {
	remove := func() error {
		_, err := runner.Git(ctx, root, nil, nil, "worktree", "remove", "--force", "--force", dir)
		return err
	}
	if remove() != nil {
		// Windows keeps a folder while a process that just ended still holds a file in it.
		for i := 0; i < 10 && os.RemoveAll(dir) != nil; i++ {
			time.Sleep(100 * time.Millisecond)
		}
		_ = remove() // of a missing folder: only the entry, when there is one
	}
	return os.RemoveAll(dir) == nil
}

// checkResult runs the import checks on the plan folder rel that entries and blobs hold.
func checkResult(ctx context.Context, id, rel string, entries []treeEntry, blobs [][]byte) error {
	dir, err := os.MkdirTemp("", "agi-publish-")
	if err != nil {
		return fmt.Errorf("planstore: publish: %w", err)
	}
	defer os.RemoveAll(dir)
	if err := writePlanDir(dir, rel, entries, blobs); err != nil {
		return err
	}
	return checkPlanDir(ctx, id, dir)
}

// comparePlanBranch compares the plan branch at old with a new commit on base: tree is its tree and
// changed the paths it changes. same: old already holds the same plan in one commit of its own,
// which changes nothing but plan files and makes every change of the new one. More commits are never
// the same: a secret or another file could be in one and gone in the next, and still be pushed.
// forward: base holds old, so a commit on base drops nothing of it.
func comparePlanBranch(git gitFunc, old, base, tree, rel string, changed map[string]bool) (same, forward bool, err error) {
	start, err := mergeBase(git, old, base)
	if err != nil {
		return false, false, err
	}
	if start == old {
		return false, true, nil
	}
	if start == "" {
		return false, false, nil
	}
	parents, err := git(nil, nil, "rev-list", "--parents", "-n", "1", old)
	if err != nil {
		return false, false, err
	}
	if ids := strings.Fields(string(parents)); len(ids) != 2 || ids[1] != start {
		return false, false, nil
	}
	diff := func(a, b string, paths ...string) ([]string, error) {
		out, err := git(rootEnv, nil, append([]string{"diff-tree", "-r", "--name-only", "-z", "--no-renames", a, b, "--"}, paths...)...)
		return splitZ(out), err
	}
	own, err := diff(start, old)
	if err != nil {
		return false, false, err
	}
	gi := content.PlansDir + "/.gitignore"
	paths := []string{rel}
	made := map[string]bool{}
	for _, path := range own {
		made[path] = true
		if path == gi {
			paths = append(paths, gi)
		} else if !strings.HasPrefix(path, rel+"/") {
			return false, false, nil
		}
	}
	// A change that old does not make would be lost: old only looks the same because it is older.
	for path := range changed {
		if !made[path] {
			return false, false, nil
		}
	}
	// Nor may base have changed such a path since old forked: merging old would lose a revert of it.
	since, err := diff(start, base, rel, gi)
	if err != nil {
		return false, false, err
	}
	for _, path := range since {
		if changed[path] {
			return false, false, nil
		}
	}
	if other, err := diff(old, tree, paths...); err != nil || len(other) > 0 {
		return false, false, err
	}
	return true, false, nil
}

// holdsPlan reports whether the plan folder rel of commit has exactly the files of local.
func holdsPlan(git gitFunc, commit, rel string, local planFiles) (bool, error) {
	held, err := commitFiles(git, commit, rel)
	if err != nil {
		return false, err
	}
	n := 0
	for path, f := range local {
		if !f.exists() || !strings.HasPrefix(path, rel+"/") {
			continue
		}
		if held[path] != f {
			return false, nil
		}
		n++
	}
	return n == len(held), nil
}

// branchTip returns the commit of the full ref name, or "" when there is no such branch.
func branchTip(git gitFunc, ref string) (string, error) {
	out, err := git(nil, nil, "for-each-ref", "--format=%(refname) %(objectname)", ref)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == ref {
			return f[1], nil
		}
	}
	return "", nil
}

// commitID resolves rev to the full id of a commit.
func commitID(git gitFunc, rev string) (string, error) {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return "", fmt.Errorf("%q is not a commit", rev)
	}
	out, err := git(nil, nil, "rev-parse", "-q", "--verify", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("%q is not a commit: %w", rev, err)
	}
	return strings.TrimSpace(string(out)), nil
}
