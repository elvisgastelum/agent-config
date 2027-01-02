package planstore

import (
	"context"
	"errors"
	"os"
	osexec "os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

const (
	ckDir    = ".plans/12-2026/demo"
	ckBranch = "plan/12-2026-demo"
	ckRef    = "refs/heads/" + ckBranch
	ckTitle  = "plan: publish 12-2026/demo"
)

// ckTemp gives the test its own temporary folder, so leftovers can be seen.
func ckTemp(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, dir)
	}
}

// ckRepo is pubRepo with a bare origin and its own temporary folder.
func ckRepo(t *testing.T) (root, remote string) {
	t.Helper()
	root, remote = pubRepo(t, true)
	ckTemp(t)
	return root, remote
}

// ckWritten starts a plan in root, marks it written and adds one ticket.
func ckWritten(t *testing.T, root string) Plan {
	t.Helper()
	p := pubPlan(t, root)
	if _, err := Query(context.Background(), p, "UPDATE plan SET status = 'written' WHERE id = 1", Options{}); err != nil {
		t.Fatal(err)
	}
	pubWrite(t, p, "tickets/T1.json", strings.Replace(pubTicket, "TITLE", "first", 1))
	return p
}

func ckFile(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func ckRemove(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
}

func ckRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// ckClone clones remote into a new folder.
func ckClone(t *testing.T, remote string) string {
	t.Helper()
	dir := t.TempDir()
	pgit(t, dir, "clone", "-q", remote, ".")
	return dir
}

// ckCommit commits everything in dir, pushes when push is set and returns the new commit.
func ckCommit(t *testing.T, dir, msg string, push bool) string {
	t.Helper()
	pgit(t, dir, "add", "-A")
	pgit(t, dir, "commit", "-q", "-m", msg)
	if push {
		pgit(t, dir, "push", "-q", "origin", "HEAD")
	}
	return pgit(t, dir, "rev-parse", "HEAD")
}

// ckFiles lists the paths that rev holds.
func ckFiles(t *testing.T, root, rev string) []string {
	t.Helper()
	return strings.Fields(pgit(t, root, "ls-tree", "-r", "--name-only", rev))
}

// ckChanged lists the paths that the commit rev changed.
func ckChanged(t *testing.T, root, rev string) []string {
	t.Helper()
	return strings.Fields(pgit(t, root, "diff-tree", "-r", "--no-commit-id", "--name-only", "--no-renames", rev))
}

// ckShow is the trimmed content of path in rev.
func ckShow(t *testing.T, root, rev, path string) string {
	t.Helper()
	return pgit(t, root, "show", rev+":"+path)
}

func ckTip(t *testing.T, root string) string {
	t.Helper()
	return pgit(t, root, "for-each-ref", "--format=%(objectname)", ckRef)
}

// ckNoLeftovers asserts that no temporary checkout or folder is left.
func ckNoLeftovers(t *testing.T, root, worktrees string) {
	t.Helper()
	for _, pattern := range []string{"agi-plan-*", "agi-publish-*"} {
		left, err := filepath.Glob(filepath.Join(os.TempDir(), pattern))
		if err != nil {
			t.Fatal(err)
		}
		if len(left) > 0 {
			t.Errorf("temporary folders left: %v", left)
		}
	}
	if got := pgit(t, root, "worktree", "list", "--porcelain"); got != worktrees {
		t.Errorf("worktree list changed:\nbefore:\n%s\nafter:\n%s", worktrees, got)
	}
}

// ckState is what a plan commit must leave alone in root, the plan branch aside. The index is read
// after pubSnap, whose git status may refresh it.
func ckState(t *testing.T, root string) string {
	t.Helper()
	snap := pubSnap(t, root)
	index := pgit(t, root, "rev-parse", "--git-path", "index")
	if !filepath.IsAbs(index) {
		index = filepath.Join(root, index)
	}
	return snap + "\n--\n" + pgit(t, root, "symbolic-ref", "HEAD") + "\n--\n" + ckRead(t, index)
}

// ckRun calls CommitPlanBranch and asserts that the checkout stayed as it was, with no leftovers.
func ckRun(t *testing.T, ctx context.Context, root string, p Plan, base, ancestor string, opt PlanCommitOptions) (PlanCommitReport, error) {
	t.Helper()
	index := pgit(t, root, "rev-parse", "--git-path", "index")
	if !filepath.IsAbs(index) {
		index = filepath.Join(root, index)
	}
	worktrees := pgit(t, root, "worktree", "list", "--porcelain")
	before := ckState(t, root)
	indexBefore := ckRead(t, index)
	rep, err := CommitPlanBranch(ctx, root, p, base, ancestor, opt)
	if ckRead(t, index) != indexBefore {
		t.Error("the index file changed")
	}
	if after := ckState(t, root); after != before {
		t.Errorf("the checkout changed:\nbefore:\n%q\nafter:\n%q", before, after)
	}
	ckNoLeftovers(t, root, worktrees)
	return rep, err
}

// ckBase is PlanCommitBase on origin's main.
func ckBase(t *testing.T, root string, p Plan) (base, ancestor string) {
	t.Helper()
	base, ancestor, err := PlanCommitBase(context.Background(), root, p, "main", PlanCommitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return base, ancestor
}

func ckPublish(t *testing.T, root string, p Plan, opt PlanCommitOptions) (PlanCommitReport, string) {
	t.Helper()
	base, ancestor := ckBase(t, root, p)
	rep, err := ckRun(t, context.Background(), root, p, base, ancestor, opt)
	if err != nil {
		t.Fatal(err)
	}
	return rep, base
}

// ckRefused expects a refusal on check, with the plan branch and the checkout unchanged.
func ckRefused(t *testing.T, root string, p Plan, base, ancestor string, opt PlanCommitOptions, check string) *PublishRefusedError {
	t.Helper()
	tip := ckTip(t, root)
	rep, err := ckRun(t, context.Background(), root, p, base, ancestor, opt)
	var ref *PublishRefusedError
	if !errors.As(err, &ref) {
		t.Fatalf("error = %v, report = %+v, want a refusal on %s", err, rep, check)
	}
	if ref.Check != check {
		t.Fatalf("check = %q, want %q: %v", ref.Check, check, err)
	}
	if got := ckTip(t, root); got != tip {
		t.Errorf("plan branch = %q, want %q", got, tip)
	}
	if rep.Commit != "" {
		t.Errorf("report = %+v", rep)
	}
	return ref
}

func ckHook(t *testing.T, dir, name, script string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// ckGit is ExecGit with a callback that may replace or precede a call.
type ckGit struct {
	before func(args []string) error
}

func (g ckGit) Git(ctx context.Context, dir string, env []string, stdin []byte, args ...string) ([]byte, error) {
	if err := g.before(args); err != nil {
		return nil, err
	}
	return ExecGit{}.Git(ctx, dir, env, stdin, args...)
}

func TestCheckoutPlanCommitBase(t *testing.T) {
	ctx := context.Background()
	t.Run("newer origin commit", func(t *testing.T) {
		root, remote := ckRepo(t)
		p := ckWritten(t, root)
		forked := pgit(t, root, "rev-parse", "HEAD")
		other := ckClone(t, remote)
		ckFile(t, other, "other.txt", "o\n")
		tip := ckCommit(t, other, "newer", true)
		ckFile(t, root, "local.txt", "l\n")
		pgit(t, root, "add", "local.txt")
		pgit(t, root, "commit", "-q", "-m", "unpushed")

		base, ancestor, err := PlanCommitBase(ctx, root, p, "main", PlanCommitOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if base != tip || ancestor != forked || ancestor == pgit(t, root, "rev-parse", "HEAD") {
			t.Errorf("base = %s (want %s), ancestor = %s (want %s)", base, tip, ancestor, forked)
		}
		if got := pgit(t, root, "rev-parse", "refs/remotes/origin/main"); got != tip {
			t.Errorf("origin/main = %s, want %s", got, tip)
		}
	})
	t.Run("unrelated history", func(t *testing.T) {
		root, remote := ckRepo(t)
		p := ckWritten(t, root)
		other := ckClone(t, remote)
		pgit(t, other, "checkout", "-q", "--orphan", "lone")
		ckFile(t, other, "lone.txt", "x\n")
		tip := ckCommit(t, other, "lone", true)
		base, ancestor, err := PlanCommitBase(ctx, root, p, "lone", PlanCommitOptions{})
		if err != nil || base != tip || ancestor != "" {
			t.Errorf("base = %s (want %s), ancestor = %q, error = %v", base, tip, ancestor, err)
		}
	})
	t.Run("refusals", func(t *testing.T) {
		root, _ := ckRepo(t)
		p := ckWritten(t, root)
		refuse := func(target string) {
			t.Helper()
			base, ancestor, err := PlanCommitBase(ctx, root, p, target, PlanCommitOptions{})
			var ref *PublishRefusedError
			if !errors.As(err, &ref) || ref.Check != "target branch" || base != "" || ancestor != "" {
				t.Errorf("target %q: base = %q, ancestor = %q, error = %v", target, base, ancestor, err)
			}
		}
		for _, target := range []string{"", "absent", "bad..name"} {
			refuse(target)
		}
		pgit(t, root, "remote", "remove", "origin")
		refuse("main")
	})
}

func TestCheckoutFirstPublish(t *testing.T) {
	root, remote := ckRepo(t)
	p := ckWritten(t, root)
	remoteRefs := pgit(t, remote, "for-each-ref")
	rep, base := ckPublish(t, root, p, PlanCommitOptions{})

	if rep.Branch != ckBranch || rep.Existing || rep.NothingToPublish || rep.Leftover != "" || rep.Commit == "" {
		t.Fatalf("report = %+v", rep)
	}
	if got := ckTip(t, root); got != rep.Commit {
		t.Errorf("plan branch = %s, want %s", got, rep.Commit)
	}
	if got := pgit(t, root, "rev-list", "--parents", "-n", "1", rep.Commit); got != rep.Commit+" "+base {
		t.Errorf("parents = %q, want only base %s", got, base)
	}
	files := ckChanged(t, root, rep.Commit)
	if rep.Files != len(files) || !slices.Contains(files, ckDir+"/plan.json") || !slices.Contains(files, ckDir+"/tickets/T1.json") {
		t.Errorf("Files = %d, changed = %v", rep.Files, files)
	}
	for _, f := range files {
		if !strings.HasPrefix(f, ckDir+"/") || strings.Contains(f, ".sqlite") {
			t.Errorf("commit changes %s", f)
		}
	}
	if msg := pgit(t, root, "log", "-1", "--format=%B", rep.Commit); msg != ckTitle {
		t.Errorf("message = %q", msg)
	}
	if got := pgit(t, remote, "for-each-ref"); got != remoteRefs {
		t.Errorf("the remote changed:\n%s", got)
	}
}

func TestCheckoutCustomMessage(t *testing.T) {
	root, _ := ckRepo(t)
	p := ckWritten(t, root)
	rep, _ := ckPublish(t, root, p, PlanCommitOptions{Message: "plan: it's demo"})
	if msg := pgit(t, root, "log", "-1", "--format=%B", rep.Commit); msg != "plan: it's demo" {
		t.Errorf("message = %q", msg)
	}
}

func TestCheckoutRefusals(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (string, string, Plan) {
		root, remote := ckRepo(t)
		return root, remote, ckWritten(t, root)
	}
	refused := func(t *testing.T, root string, p Plan, opt PlanCommitOptions, check string) *PublishRefusedError {
		t.Helper()
		base, ancestor := ckBase(t, root, p)
		return ckRefused(t, root, p, base, ancestor, opt, check)
	}
	t.Run("status", func(t *testing.T) {
		root, _ := ckRepo(t)
		p := pubPlan(t, root)
		refused(t, root, p, PlanCommitOptions{}, "status")
	})
	t.Run("plan.json missing", func(t *testing.T) {
		root, _, p := setup(t)
		ckRemove(t, root, ckDir+"/plan.json")
		ref := refused(t, root, p, PlanCommitOptions{}, "plan")
		if !strings.Contains(ref.Error(), "restore the plan first") {
			t.Errorf("message = %q", ref.Error())
		}
	})
	t.Run("SQLite only", func(t *testing.T) {
		root, _, p := setup(t)
		p.Format = FormatSQLite
		refused(t, root, p, PlanCommitOptions{}, "plan")
	})
	t.Run("plan repo", func(t *testing.T) {
		root, _, p := setup(t)
		base, ancestor := ckBase(t, root, p)
		p.Repo = &planrepo.Clone{}
		rep, err := ckRun(t, ctx, root, p, base, ancestor, PlanCommitOptions{})
		if err == nil || rep.Commit != "" || ckTip(t, root) != "" {
			t.Errorf("error = %v, report = %+v", err, rep)
		}
	})
	t.Run("dangling reference", func(t *testing.T) {
		root, _, p := setup(t)
		pubWrite(t, p, "blocks/T1--T2.json", "{\"blocker\": \"T1\", \"blocked\": \"T2\"}\n")
		refused(t, root, p, PlanCommitOptions{}, "schema")
	})
	t.Run("broken record", func(t *testing.T) {
		root, _, p := setup(t)
		pubWrite(t, p, "tickets/T1.json", "{not json")
		ref := refused(t, root, p, PlanCommitOptions{}, "schema")
		if !strings.Contains(ref.Error(), "T1.json") {
			t.Errorf("message = %q", ref.Error())
		}
	})
	t.Run("foreign keys", func(t *testing.T) {
		root, _, p := setup(t)
		db, err := Open(p.DB)
		if err != nil {
			t.Fatal(err)
		}
		if err := Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO blocks (blocker, blocked) VALUES ('X1', 'X2')"); err != nil {
			t.Fatal(err)
		}
		conn.Close()
		db.Close()
		ref := refused(t, root, p, PlanCommitOptions{}, "foreign keys")
		if !strings.Contains(ref.Fix, p.DB) {
			t.Errorf("fix = %q", ref.Fix)
		}
	})
	t.Run("secrets", func(t *testing.T) {
		root, _, p := setup(t)
		token := "agi_" + "Zq9x" + strings.Repeat("k7", 8)
		pubWrite(t, p, "tickets/T1.json", strings.Replace(pubTicket, "TITLE", token, 1))
		ref := refused(t, root, p, PlanCommitOptions{Tokens: func() ([]string, error) { return []string{token}, nil }}, "secrets")
		msg := ref.Error()
		if !strings.Contains(msg, ckDir+"/tickets/T1.json:3: a stored agi credential") {
			t.Errorf("message = %q", msg)
		}
		if strings.Contains(msg, token) {
			t.Error("the refusal holds the token")
		}
	})
	t.Run("base tracks plan.sqlite", func(t *testing.T) {
		root, remote, p := setup(t)
		other := ckClone(t, remote)
		ckFile(t, other, ckDir+"/plan.sqlite", "not a database\n")
		pgit(t, other, "add", "-f", "--", ckDir+"/plan.sqlite")
		ckCommit(t, other, "oops", true)
		ref := refused(t, root, p, PlanCommitOptions{}, "files")
		if !strings.Contains(strings.Join(ref.Problems, "\n"), ckDir+"/plan.sqlite") {
			t.Errorf("problems = %v", ref.Problems)
		}
	})
}

// ckShared is a repository whose main, pushed to origin, holds the written plan with notes a to d,
// and a second clone of origin.
func ckShared(t *testing.T) (root, other string, p Plan) {
	t.Helper()
	root, remote := ckRepo(t)
	p = ckWritten(t, root)
	for _, name := range []string{"a", "b", "c", "d"} {
		pubWrite(t, p, "notes/"+name+".txt", name+" old\n")
	}
	ckCommit(t, root, "plan", true)
	return root, ckClone(t, remote), p
}

func TestCheckoutThreeWay(t *testing.T) {
	const notes = ckDir + "/notes/"
	t.Run("merge", func(t *testing.T) {
		root, other, p := ckShared(t)
		ancestorWant := pgit(t, root, "rev-parse", "HEAD")
		ckRemove(t, other, notes+"a.txt")
		ckFile(t, other, notes+"b.txt", "b base\n")
		tip := ckCommit(t, other, "on base", true)
		ckFile(t, root, notes+"c.txt", "c local\n")
		ckRemove(t, root, notes+"d.txt")
		ckFile(t, root, notes+"e.txt", "e local\n")

		base, ancestor := ckBase(t, root, p)
		if base != tip || ancestor != ancestorWant {
			t.Fatalf("base = %s, ancestor = %s", base, ancestor)
		}
		rep, err := ckRun(t, context.Background(), root, p, base, ancestor, PlanCommitOptions{})
		if err != nil {
			t.Fatal(err)
		}
		files := ckFiles(t, root, rep.Commit)
		for _, gone := range []string{"a.txt", "d.txt"} {
			if slices.Contains(files, notes+gone) {
				t.Errorf("commit holds %s", gone)
			}
		}
		for name, want := range map[string]string{"b.txt": "b base", "c.txt": "c local", "e.txt": "e local"} {
			if got := ckShow(t, root, rep.Commit, notes+name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		want := []string{notes + "c.txt", notes + "d.txt", notes + "e.txt"}
		if got := ckChanged(t, root, rep.Commit); !slices.Equal(got, want) || rep.Files != 3 {
			t.Errorf("changed = %v, Files = %d, want %v", got, rep.Files, want)
		}
	})
	t.Run("diverged", func(t *testing.T) {
		root, other, p := ckShared(t)
		ckFile(t, other, notes+"a.txt", "a base\n")
		ckFile(t, other, notes+"b.txt", "b base\n")
		ckRemove(t, other, notes+"c.txt")
		ckCommit(t, other, "on base", true)
		ckFile(t, root, notes+"a.txt", "a local\n")
		ckRemove(t, root, notes+"b.txt")
		ckFile(t, root, notes+"c.txt", "c local\n")

		base, ancestor := ckBase(t, root, p)
		ref := ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, "diverged files")
		want := []string{
			notes + "a.txt: changed here and on the base",
			notes + "b.txt: deleted here, changed on the base",
			notes + "c.txt: changed here, deleted on the base",
		}
		if !slices.Equal(ref.Problems, want) {
			t.Errorf("problems = %v, want %v", ref.Problems, want)
		}
	})
	t.Run("no ancestor", func(t *testing.T) {
		root, other, p := ckShared(t)
		ckFile(t, other, notes+"base.txt", "base only\n")
		ckCommit(t, other, "on base", true)
		ckFile(t, root, notes+"local.txt", "local only\n")
		base, _ := ckBase(t, root, p)
		rep, err := ckRun(t, context.Background(), root, p, base, "", PlanCommitOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if got := ckShow(t, root, rep.Commit, notes+"base.txt"); got != "base only" {
			t.Errorf("base.txt = %q", got)
		}
		if got := ckShow(t, root, rep.Commit, notes+"local.txt"); got != "local only" {
			t.Errorf("local.txt = %q", got)
		}
		if got := ckChanged(t, root, rep.Commit); !slices.Equal(got, []string{notes + "local.txt"}) {
			t.Errorf("changed = %v", got)
		}

		pgit(t, root, "branch", "-q", "-D", ckBranch)
		ckFile(t, root, notes+"a.txt", "a local\n")
		ref := ckRefused(t, root, p, base, "", PlanCommitOptions{}, "diverged files")
		if !slices.Equal(ref.Problems, []string{notes + "a.txt: changed here and on the base"}) {
			t.Errorf("problems = %v", ref.Problems)
		}
	})
}

func TestCheckoutSessionBranchCommits(t *testing.T) {
	root, _ := ckRepo(t)
	p := ckWritten(t, root)
	pgit(t, root, "checkout", "-q", "-b", "session")
	ckCommit(t, root, "plan on the session", false)
	rep, base := ckPublish(t, root, p, PlanCommitOptions{})
	for _, path := range []string{ckDir + "/plan.json", ckDir + "/tickets/T1.json"} {
		if !slices.Contains(ckChanged(t, root, rep.Commit), path) {
			t.Errorf("commit lacks %s", path)
		}
	}
	if got := pgit(t, root, "rev-parse", rep.Commit+"^"); got != base {
		t.Errorf("parent = %s, want %s", got, base)
	}
}

func TestCheckoutDirtyCheckout(t *testing.T) {
	root, _ := ckRepo(t)
	ckFile(t, root, "staged.txt", "s old\n")
	ckFile(t, root, "unstaged.txt", "u old\n")
	ckCommit(t, root, "tracked", true)
	p := ckWritten(t, root)
	ckFile(t, root, "unpushed.txt", "x\n")
	pgit(t, root, "add", "unpushed.txt")
	pgit(t, root, "commit", "-q", "-m", "unpushed")
	unpushed := pgit(t, root, "rev-parse", "HEAD")
	ckFile(t, root, "staged.txt", "s new\n")
	pgit(t, root, "add", "staged.txt")
	ckFile(t, root, "unstaged.txt", "u new\n")
	ckFile(t, root, "untracked.txt", "n\n")
	pubWrite(t, p, "settings.local.json", "{}\n")
	if _, err := os.Stat(p.DB); err != nil {
		t.Fatalf("setup: no working copy: %v", err)
	}
	pgit(t, root, "add", "-f", "--", p.DB, ckDir+"/settings.local.json")

	rep, base := ckPublish(t, root, p, PlanCommitOptions{})
	for _, f := range ckChanged(t, root, rep.Commit) {
		if !strings.HasPrefix(f, ckDir+"/") {
			t.Errorf("commit changes %s", f)
		}
	}
	for _, f := range ckFiles(t, root, rep.Commit) {
		if strings.Contains(f, ".sqlite") || strings.HasSuffix(f, "settings.local.json") ||
			f == "unpushed.txt" || f == "untracked.txt" {
			t.Errorf("commit holds %s", f)
		}
	}
	if s, u := ckShow(t, root, rep.Commit, "staged.txt"), ckShow(t, root, rep.Commit, "unstaged.txt"); s != "s old" || u != "u old" {
		t.Errorf("staged.txt = %q, unstaged.txt = %q", s, u)
	}
	if got := pgit(t, root, "rev-parse", rep.Commit+"^"); got != base || got == unpushed {
		t.Errorf("parent = %s, base = %s", got, base)
	}
	for name, want := range map[string]string{"staged.txt": "s new\n", "unstaged.txt": "u new\n", "untracked.txt": "n\n"} {
		if got := ckRead(t, filepath.Join(root, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestCheckoutGitignore(t *testing.T) {
	t.Run("changed", func(t *testing.T) {
		root, _ := ckRepo(t)
		p := ckWritten(t, root)
		body := ckRead(t, filepath.Join(root, ".plans", ".gitignore")) + "extra-entry\n"
		ckFile(t, root, ".plans/.gitignore", body)
		rep, _ := ckPublish(t, root, p, PlanCommitOptions{})
		if got := ckShow(t, root, rep.Commit, ".plans/.gitignore"); got != strings.TrimSpace(body) {
			t.Errorf(".gitignore = %q", got)
		}
	})
	t.Run("deleted", func(t *testing.T) {
		root, _ := ckRepo(t)
		p := ckWritten(t, root)
		// Without it git no longer ignores the working copy.
		ckFile(t, root, ".git/info/exclude", "*.sqlite*\n")
		ckRemove(t, root, ".plans/.gitignore")
		rep, base := ckPublish(t, root, p, PlanCommitOptions{})
		if got, want := ckShow(t, root, rep.Commit, ".plans/.gitignore"), ckShow(t, root, base, ".plans/.gitignore"); got != want {
			t.Errorf(".gitignore = %q, want %q", got, want)
		}
		if slices.Contains(ckChanged(t, root, rep.Commit), ".plans/.gitignore") {
			t.Error("the commit changes .plans/.gitignore")
		}
	})
}

// ckHooked is a repository with a tracked file, a written plan and its hooks folder.
func ckHooked(t *testing.T) (root, hooks string, p Plan) {
	t.Helper()
	root, _ = ckRepo(t)
	ckFile(t, root, "tracked.txt", "t\n")
	ckCommit(t, root, "tracked", true)
	return root, filepath.Join(root, ".git", "hooks"), ckWritten(t, root)
}

func TestCheckoutHookRunsInCheckout(t *testing.T) {
	root, hooks, p := ckHooked(t)
	seen := filepath.ToSlash(filepath.Join(t.TempDir(), "pwd"))
	ckHook(t, hooks, "pre-commit", "pwd > '"+seen+"'")
	rep, _ := ckPublish(t, root, p, PlanCommitOptions{})
	if rep.Commit == "" {
		t.Fatalf("report = %+v", rep)
	}
	if got := strings.TrimSpace(ckRead(t, seen)); !strings.Contains(got, "agi-plan-") {
		t.Errorf("the hook ran in %q, want the temporary checkout", got)
	}
}

func TestCheckoutRelativeHooksPath(t *testing.T) {
	root, _, p := ckHooked(t)
	seen := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	ckHook(t, filepath.Join(root, "ckhooks"), "pre-commit", "echo ran > '"+seen+"'")
	pgit(t, root, "config", "core.hooksPath", "ckhooks")
	rep, _ := ckPublish(t, root, p, PlanCommitOptions{})
	if got := strings.TrimSpace(ckRead(t, seen)); got != "ran" {
		t.Errorf("marker = %q", got)
	}
	if slices.ContainsFunc(ckFiles(t, root, rep.Commit), func(f string) bool { return strings.HasPrefix(f, "ckhooks/") }) {
		t.Error("the commit holds the hooks")
	}
}

func TestCheckoutHookRefusals(t *testing.T) {
	const ticket = ckDir + "/tickets/T1.json"
	cases := []struct {
		name, hook, script, check, shows string
	}{
		{"fails", "pre-commit", "echo ck-hook-says-no >&2\nexit 1", "commit", "ck-hook-says-no"},
		{"needs node_modules", "pre-commit", "test -f node_modules/x || { echo 'node_modules is missing' >&2; exit 1; }", "commit", "node_modules is missing"},
		{"changes and adds a plan file", "pre-commit", "printf ' ' >> " + ticket + "\ngit add " + ticket, "hooks", "a git hook changed"},
		{"changes a tracked file", "pre-commit", "echo more >> tracked.txt", "hooks", "a git hook changed"},
		{"adds a commit", "post-commit", "[ -n \"$CK_HOOK\" ] && exit 0\nCK_HOOK=1 git commit -q --allow-empty -m more", "hooks", "a git hook changed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, hooks, p := ckHooked(t)
			ckFile(t, root, ".git/info/exclude", "node_modules/\n")
			ckFile(t, root, "node_modules/x", "x\n")
			ckHook(t, hooks, tc.hook, tc.script)
			base, ancestor := ckBase(t, root, p)
			ref := ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, tc.check)
			if !strings.Contains(strings.Join(ref.Problems, "\n"), tc.shows) {
				t.Errorf("problems = %v, want %q", ref.Problems, tc.shows)
			}
			if !strings.Contains(ref.Fix, "git worktree add") {
				t.Errorf("fix = %q", ref.Fix)
			}
		})
	}
}

func TestCheckoutSigningFailureRefused(t *testing.T) {
	root, _, p := ckHooked(t)
	pgit(t, root, "config", "commit.gpgsign", "true")
	pgit(t, root, "config", "gpg.program", filepath.ToSlash(filepath.Join(t.TempDir(), "no-gpg")))
	base, ancestor := ckBase(t, root, p)
	ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, "commit")
}

func TestCheckoutManualFix(t *testing.T) {
	root, hooks, p := ckHooked(t)
	ckHook(t, hooks, "pre-commit", "exit 1")
	base, ancestor := ckBase(t, root, p)
	ref := ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, "commit")
	ckRemove(t, hooks, "pre-commit")

	dir, tree, ran := root, "", 0
	for _, line := range strings.Split(ref.Fix, "\n") {
		line = strings.TrimSpace(line)
		if rel, ok := strings.CutPrefix(line, "cd "); ok {
			dir = filepath.Join(root, filepath.FromSlash(rel))
			continue
		}
		rest, ok := strings.CutPrefix(line, "git ")
		if !ok {
			continue
		}
		args := strings.Fields(rest)
		if title, quoted := strings.CutPrefix(rest, "commit -m "); quoted {
			args = []string{"commit", "-m", strings.Trim(title, "'")}
		}
		if args[0] == "read-tree" {
			tree = args[len(args)-1]
		}
		cmd := osexec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", line, err, out)
		}
		ran++
	}
	if ran != 3 || tree == "" {
		t.Fatalf("ran %d git commands from the fix:\n%s", ran, ref.Fix)
	}
	commit := ckTip(t, root)
	if got := pgit(t, root, "rev-parse", commit+"^{tree}"); got != tree {
		t.Errorf("tree = %s, want %s", got, tree)
	}
	if got := pgit(t, root, "rev-parse", commit+"^"); got != base {
		t.Errorf("parent = %s, want %s", got, base)
	}
	if !slices.Contains(ckChanged(t, root, commit), ckDir+"/plan.json") {
		t.Errorf("changed = %v", ckChanged(t, root, commit))
	}
	pgit(t, root, "worktree", "remove", "--force", dir)
	// agi takes the commit made by hand as the plan.
	rep, err := ckRun(t, context.Background(), root, p, base, ancestor, PlanCommitOptions{})
	if err != nil || !rep.Existing || rep.Commit != commit {
		t.Errorf("report = %+v, error = %v", rep, err)
	}
}

func TestCheckoutPlanBranchExisting(t *testing.T) {
	root, remote := ckRepo(t)
	p := ckWritten(t, root)
	first, base := ckPublish(t, root, p, PlanCommitOptions{})
	count := pgit(t, root, "rev-list", "--all", "--count")

	again, _ := ckPublish(t, root, p, PlanCommitOptions{})
	if !again.Existing || again.Commit != first.Commit || ckTip(t, root) != first.Commit {
		t.Errorf("second report = %+v", again)
	}
	if got := pgit(t, root, "rev-list", "--all", "--count"); got != count {
		t.Errorf("commits = %s, want %s", got, count)
	}

	other := ckClone(t, remote)
	ckFile(t, other, "other.txt", "o\n")
	ckCommit(t, other, "unrelated", true)
	moved, newBase := ckPublish(t, root, p, PlanCommitOptions{})
	if newBase == base || !moved.Existing || moved.Commit != first.Commit || ckTip(t, root) != first.Commit {
		t.Errorf("report after the base moved = %+v", moved)
	}
}

// The target gained the same .plans/.gitignore as the unmerged plan branch.
func TestCheckoutPlanBranchExistingIgnoreOnBase(t *testing.T) {
	root, remote := ckRepo(t)
	p := ckWritten(t, root)
	body := ckRead(t, filepath.Join(root, ".plans", ".gitignore")) + "extra\n"
	ckFile(t, root, ".plans/.gitignore", body)
	first, _ := ckPublish(t, root, p, PlanCommitOptions{})
	other := ckClone(t, remote)
	ckFile(t, other, ".plans/.gitignore", body)
	ckCommit(t, other, "same ignore", true)
	again, _ := ckPublish(t, root, p, PlanCommitOptions{})
	if !again.Existing || again.Commit != first.Commit {
		t.Fatalf("report = %+v, want the existing commit %s", again, first.Commit)
	}
}

func TestCheckoutPlanBranchRefusals(t *testing.T) {
	t.Run("changed plan with an unmerged branch", func(t *testing.T) {
		root, _ := ckRepo(t)
		p := ckWritten(t, root)
		ckPublish(t, root, p, PlanCommitOptions{})
		pubWrite(t, p, "notes/new.txt", "new\n")
		base, ancestor := ckBase(t, root, p)
		ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, "plan branch")
	})
	t.Run("same plan with an unrelated file", func(t *testing.T) {
		root, _ := ckRepo(t)
		p := ckWritten(t, root)
		ckPublish(t, root, p, PlanCommitOptions{})
		wt := filepath.Join(t.TempDir(), "wt")
		pgit(t, root, "worktree", "add", "-q", wt, ckBranch)
		ckFile(t, wt, "unrelated.txt", "u\n")
		pgit(t, wt, "add", "unrelated.txt")
		pgit(t, wt, "commit", "-q", "--amend", "--no-edit")
		pgit(t, root, "worktree", "remove", "--force", wt)
		base, ancestor := ckBase(t, root, p)
		ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, "plan branch")
	})
	t.Run("same plan after a secret was added and removed", func(t *testing.T) {
		root, _ := ckRepo(t)
		p := ckWritten(t, root)
		rep, _ := ckPublish(t, root, p, PlanCommitOptions{})
		wt := filepath.Join(t.TempDir(), "wt")
		pgit(t, root, "worktree", "add", "-q", wt, ckBranch)
		ckFile(t, wt, ".plans/12-2026/demo/notes/leak.txt", "stored-token-value-123456\n")
		ckCommit(t, wt, "leak", false)
		ckRemove(t, wt, ".plans/12-2026/demo/notes/leak.txt")
		ckCommit(t, wt, "drop the leak", false)
		pgit(t, root, "worktree", "remove", "--force", wt)
		if diff := pgit(t, root, "diff", rep.Commit, ckBranch); diff != "" {
			t.Fatalf("the branch tip differs from the plan: %s", diff)
		}
		base, ancestor := ckBase(t, root, p)
		ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, "plan branch")
	})
	t.Run("only the branch changes .gitignore", func(t *testing.T) {
		root, _ := ckRepo(t)
		p := ckWritten(t, root)
		ckPublish(t, root, p, PlanCommitOptions{})
		wt := filepath.Join(t.TempDir(), "wt")
		pgit(t, root, "worktree", "add", "-q", wt, ckBranch)
		ckFile(t, wt, ".plans/.gitignore", ckRead(t, filepath.Join(wt, ".plans", ".gitignore"))+"stored-token-value-123456\n")
		pgit(t, wt, "add", ".plans/.gitignore")
		pgit(t, wt, "commit", "-q", "--amend", "--no-edit")
		pgit(t, root, "worktree", "remove", "--force", wt)
		base, ancestor := ckBase(t, root, p)
		ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, "plan branch")
	})
	t.Run("a published .gitignore change is reverted here", func(t *testing.T) {
		root, _ := ckRepo(t)
		p := ckWritten(t, root)
		before := ckRead(t, filepath.Join(root, ".plans", ".gitignore"))
		ckFile(t, root, ".plans/.gitignore", before+"extra\n")
		ckPublish(t, root, p, PlanCommitOptions{})
		ckFile(t, root, ".plans/.gitignore", before)
		base, ancestor := ckBase(t, root, p)
		ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, "plan branch")
	})
	t.Run("a base change is reverted here after the publish", func(t *testing.T) {
		const note = ".plans/12-2026/demo/notes/a.txt"
		root, remote := ckRepo(t)
		p := ckWritten(t, root)
		ckFile(t, root, note, "v1\n")
		ckCommit(t, root, "plan", true)
		pubWrite(t, p, "notes/b.txt", "b\n")
		ckPublish(t, root, p, PlanCommitOptions{})
		other := ckClone(t, remote)
		ckFile(t, other, note, "v2\n")
		ckCommit(t, other, "v2", true)
		pgit(t, root, "pull", "-q", "--ff-only", "origin", "main")
		ckFile(t, root, note, "v1\n")
		base, ancestor := ckBase(t, root, p)
		ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, "plan branch")
	})
	t.Run("an unmerged published change is set back over a newer base change", func(t *testing.T) {
		const note = ".plans/12-2026/demo/notes/a.txt"
		root, remote := ckRepo(t)
		p := ckWritten(t, root)
		ckFile(t, root, note, "top0\nmid\nmid\nmid\nend0\n")
		ckCommit(t, root, "plan", true)
		ckFile(t, root, note, "top1\nmid\nmid\nmid\nend0\n")
		ckPublish(t, root, p, PlanCommitOptions{})
		other := ckClone(t, remote)
		ckFile(t, other, note, "top0\nmid\nmid\nmid\nend2\n")
		ckCommit(t, other, "end2", true)
		pgit(t, root, "checkout", "-q", "--", note)
		pgit(t, root, "pull", "-q", "--ff-only", "origin", "main")
		ckFile(t, root, note, "top1\nmid\nmid\nmid\nend0\n")
		base, ancestor := ckBase(t, root, p)
		ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, "plan branch")
	})
	t.Run("checked out and needing a move", func(t *testing.T) {
		root, _ := ckRepo(t)
		p := ckWritten(t, root)
		wt := filepath.Join(t.TempDir(), "wt")
		pgit(t, root, "worktree", "add", "-q", "-b", ckBranch, wt)
		base, ancestor := ckBase(t, root, p)
		ref := ckRefused(t, root, p, base, ancestor, PlanCommitOptions{}, "plan branch")
		if !strings.Contains(ref.Error(), "is checked out") {
			t.Errorf("message = %q", ref.Error())
		}
	})
}

func TestCheckoutPlanBranchMovedForward(t *testing.T) {
	root, remote := ckRepo(t)
	p := ckWritten(t, root)
	pgit(t, root, "branch", ckBranch, "main")
	old := ckTip(t, root)
	other := ckClone(t, remote)
	ckFile(t, other, "other.txt", "o\n")
	ckCommit(t, other, "newer", true)
	rep, base := ckPublish(t, root, p, PlanCommitOptions{})
	if base == old || rep.Existing || ckTip(t, root) != rep.Commit {
		t.Fatalf("report = %+v", rep)
	}
	if got := pgit(t, root, "rev-parse", rep.Commit+"^"); got != base {
		t.Errorf("parent = %s, want %s", got, base)
	}
}

func TestCheckoutNothingToPublish(t *testing.T) {
	root, _, p := ckShared(t)
	rep, _ := ckPublish(t, root, p, PlanCommitOptions{})
	if !rep.NothingToPublish || rep.Commit != "" || rep.Files != 0 || ckTip(t, root) != "" {
		t.Errorf("report = %+v, plan branch = %q", rep, ckTip(t, root))
	}
}

func TestCheckoutLinkedWorktree(t *testing.T) {
	root, _ := ckRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	pgit(t, root, "worktree", "add", "-q", "-b", "feat", wt)
	mainPlan := pubPlan(t, root)
	pubWrite(t, mainPlan, "notes/main.txt", "main only\n")
	p := ckWritten(t, wt)
	pubWrite(t, p, "notes/wt.txt", "worktree only\n")
	rootState := ckState(t, root)

	rep, base := ckPublish(t, wt, p, PlanCommitOptions{})
	files := ckChanged(t, wt, rep.Commit)
	if !slices.Contains(files, ckDir+"/notes/wt.txt") || slices.Contains(files, ckDir+"/notes/main.txt") {
		t.Errorf("changed = %v", files)
	}
	if ckTip(t, root) != rep.Commit || pgit(t, wt, "rev-parse", rep.Commit+"^") != base {
		t.Errorf("report = %+v", rep)
	}
	if ckState(t, root) != rootState {
		t.Error("the main checkout changed")
	}
}

func TestCheckoutCancelledDuringCommit(t *testing.T) {
	root, _ := ckRepo(t)
	p := ckWritten(t, root)
	base, ancestor := ckBase(t, root, p)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancelled := false
	opt := PlanCommitOptions{Git: ckGit{before: func(args []string) error {
		if slices.Contains(args, "commit") {
			cancelled = true
			cancel()
		}
		return nil
	}}}
	_, err := ckRun(t, ctx, root, p, base, ancestor, opt)
	if !cancelled || !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled = %v, error = %v", cancelled, err)
	}
	if got := ckTip(t, root); got != "" {
		t.Errorf("plan branch = %s, want none", got)
	}
}

func TestCheckoutWorktreeAddFailureRefused(t *testing.T) {
	root, _ := ckRepo(t)
	p := ckWritten(t, root)
	base, ancestor := ckBase(t, root, p)
	opt := PlanCommitOptions{Git: ckGit{before: func(args []string) error {
		if slices.Contains(args, "worktree") && slices.Contains(args, "add") {
			return errors.New("git worktree: injected failure")
		}
		return nil
	}}}
	ref := ckRefused(t, root, p, base, ancestor, opt, "checkout")
	if !strings.Contains(ref.Error(), "injected failure") {
		t.Errorf("message = %q", ref.Error())
	}
}
