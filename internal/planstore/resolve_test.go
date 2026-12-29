package planstore

import (
	"errors"
	"os"
	osexec "os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := osexec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "init.defaultBranch=main", "-c", "init.templateDir=", "-c", "commit.gpgsign=false"}, args...)
	cmd := osexec.Command("git", full...)
	cmd.Dir = dir
	var env []string
	for _, kv := range paths.FromOS().Environ() {
		switch strings.ToUpper(strings.SplitN(kv, "=", 2)[0]) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE":
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func real(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", p, err)
	}
	return filepath.Clean(r)
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitCmd(t, dir, "init")
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, dir, "add", "f.txt")
	gitCmd(t, dir, "commit", "-m", "init")
	return dir
}

func put(t *testing.T, base, id, file, body string) {
	t.Helper()
	dir := filepath.Join(base, ".plans", filepath.FromSlash(id))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestValidateName(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"team-sync", "12-2026/team-sync"} {
		if err := ValidateName(ok); err != nil {
			t.Errorf("ValidateName(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", "..", "../x", "12-2026/..", "a/../b", "/abs", "/12-2026/x",
		`C:\x`, "C:x", `\\srv\share`, `a\b`, "a/b/c", "./x", "a//b", "a/", "a\x00b"} {
		if err := ValidateName(bad); !errors.Is(err, ErrInvalidName) {
			t.Errorf("ValidateName(%q) = %v, want ErrInvalidName", bad, err)
		}
	}
}

func TestResolveInvalidNameTouchesNothing(t *testing.T) {
	t.Parallel()
	run := func(dir string, args ...string) (string, error) {
		t.Fatal("git ran for an invalid name")
		return "", nil
	}
	if _, err := ResolveWith(run, t.TempDir(), "../x"); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("got %v, want ErrInvalidName", err)
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	put(t, repo, "12-2026/team-sync", "plan.sqlite", "")
	put(t, repo, "11-2026/team-sync", "plan.sqlite", "")
	put(t, repo, "12-2026/json-plan", "plan.json", "{}")
	put(t, repo, "12-2026/json-plan", "plan.sqlite", "")
	put(t, repo, "01-2027/only-json", "plan.json", "{}")
	sub := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	root := real(t, repo)
	allIDs := []string{"01-2027/only-json", "12-2026/json-plan", "12-2026/team-sync", "11-2026/team-sync"}

	cases := []struct {
		name, dir, plan string
		want            *Plan
		wantErr         any
	}{
		{name: "slug", dir: repo, plan: "json-plan", want: &Plan{ID: "12-2026/json-plan", Format: FormatText}},
		{name: "id", dir: repo, plan: "11-2026/team-sync", want: &Plan{ID: "11-2026/team-sync", Format: FormatSQLite}},
		{name: "subdir", dir: sub, plan: "json-plan", want: &Plan{ID: "12-2026/json-plan", Format: FormatText}},
		{name: "ambiguous", dir: repo, plan: "team-sync", wantErr: &AmbiguousError{}},
		{name: "unknown", dir: repo, plan: "nope", wantErr: &UnknownError{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Resolve(c.dir, c.plan)
			switch e := c.wantErr.(type) {
			case *AmbiguousError:
				var ae *AmbiguousError
				if !errors.As(err, &ae) {
					t.Fatalf("got %v, want AmbiguousError", err)
				}
				if want := []string{"12-2026/team-sync", "11-2026/team-sync"}; !reflect.DeepEqual(ae.Candidates, want) {
					t.Fatalf("candidates %v, want %v", ae.Candidates, want)
				}
				for _, id := range ae.Candidates {
					if !strings.Contains(err.Error(), id) {
						t.Fatalf("error %q does not name candidate %s", err, id)
					}
				}
				_ = e
			case *UnknownError:
				var ue *UnknownError
				if !errors.As(err, &ue) {
					t.Fatalf("got %v, want UnknownError", err)
				}
				if !reflect.DeepEqual(ue.Plans, allIDs) {
					t.Fatalf("plans %v, want %v", ue.Plans, allIDs)
				}
				for _, id := range ue.Plans {
					if !strings.Contains(err.Error(), id) {
						t.Fatalf("error %q does not name plan %s", err, id)
					}
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
				if got.ID != c.want.ID || got.Format != c.want.Format {
					t.Fatalf("got %+v, want %+v", got, c.want)
				}
				dir := filepath.Join(root, ".plans", filepath.FromSlash(got.ID))
				if got.Dir != dir || got.DB != filepath.Join(dir, "plan.sqlite") {
					t.Fatalf("paths %+v, want dir %s", got, dir)
				}
				if parts := strings.Split(got.ID, "/"); got.Month != parts[0] || got.Slug != parts[1] {
					t.Fatalf("month/slug %+v", got)
				}
			}
		})
	}
}

func TestResolveWorktree(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gitCmd(t, repo, "worktree", "add", "-b", "wt", wt)
	main, tree := real(t, repo), real(t, wt)
	put(t, tree, "12-2026/wt-json", "plan.json", "{}")
	put(t, repo, "12-2026/wt-json", "plan.sqlite", "")
	put(t, repo, "12-2026/team-sync", "plan.sqlite", "")
	put(t, repo, "12-2026/main-json", "plan.json", "{}")
	sub := filepath.Join(wt, "x", "y")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := Resolve(sub, "wt-json")
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != FormatText ||
		got.Dir != filepath.Join(tree, ".plans", "12-2026", "wt-json") ||
		got.DB != filepath.Join(main, ".plans", "12-2026", "wt-json", "plan.sqlite") {
		t.Fatalf("text plan: %+v", got)
	}

	got, err = Resolve(sub, "12-2026/team-sync")
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != FormatSQLite || got.Dir != filepath.Join(main, ".plans", "12-2026", "team-sync") {
		t.Fatalf("sqlite plan: %+v", got)
	}

	// A plan.json that only main has is not text from the worktree.
	if _, err := Resolve(sub, "main-json"); !isUnknown(err) {
		t.Fatalf("main-only json without sqlite: got %v, want UnknownError", err)
	}
	put(t, repo, "12-2026/main-json", "plan.sqlite", "")
	got, err = Resolve(sub, "main-json")
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != FormatSQLite {
		t.Fatalf("main-only json with sqlite: %+v", got)
	}

	// A marked cache without this checkout's plan.json points at main.
	cache := filepath.Join(repo, ".plans", "12-2026", "main-json", "plan.sqlite")
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	makeStore(t, cache, true)
	_, err = Resolve(sub, "main-json")
	var ce *CacheWithoutPlanError
	if !errors.As(err, &ce) {
		t.Fatalf("marked cache: got %v, want CacheWithoutPlanError", err)
	}
	if ce.RunFrom != main || ce.Checkout != tree || !strings.Contains(err.Error(), main) {
		t.Fatalf("marked cache: %+v / %v", ce, err)
	}
	listed, err := ListPlans(gitroot.Info{Root: tree, MainCheckout: main})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range planIDs(listed) {
		if id == "12-2026/main-json" {
			t.Fatalf("orphan cache listed: %v", planIDs(listed))
		}
	}
}

func isUnknown(err error) bool {
	var ue *UnknownError
	return errors.As(err, &ue)
}

func TestResolveEmptyRepo(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	_, err := Resolve(repo, "x")
	var ue *UnknownError
	if !errors.As(err, &ue) || len(ue.Plans) != 0 || !strings.Contains(err.Error(), "no plans") {
		t.Fatalf("got %v", err)
	}
}

func TestResolveNotInRepo(t *testing.T) {
	if _, err := osexec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", real(t, filepath.Dir(dir)))
	_, err := Resolve(dir, "x")
	var ne *NotInRepoError
	if !errors.As(err, &ne) {
		t.Fatalf("got %v, want NotInRepoError", err)
	}
	if !errors.Is(err, gitroot.ErrNotInRepo) || !strings.Contains(err.Error(), "--project <dir>") {
		t.Fatalf("got %v", err)
	}
}

func TestNotInRepoMessage(t *testing.T) {
	if _, err := osexec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	cases := []struct {
		name, want string
		setup      func(t *testing.T) string
	}{
		{
			name: "bare repo",
			want: "is in a git repository with no working tree; ",
			setup: func(t *testing.T) string {
				dir := t.TempDir()
				gitCmd(t, dir, "init", "--bare")
				return dir
			},
		},
		{
			name: "outside any repo",
			want: "is not inside a git repository; ",
			setup: func(t *testing.T) string {
				dir := t.TempDir()
				t.Setenv("GIT_CEILING_DIRECTORIES", real(t, filepath.Dir(dir)))
				return dir
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := c.setup(t)
			_, err := Resolve(dir, "x")
			var ne *NotInRepoError
			if !errors.As(err, &ne) {
				t.Fatalf("got %v, want NotInRepoError", err)
			}
			if !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "--project <dir>") {
				t.Fatalf("message %q, want %q and the --project hint", err, c.want)
			}
		})
	}
}

func TestResolveSkipsUnreadableMonth(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("mode 0 directories do not block reads on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads mode 0 directories")
	}
	repo := newRepo(t)
	put(t, repo, "11-2026/ok", "plan.json", "{}")
	locked := filepath.Join(repo, ".plans", "12-2026")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	// Restore the mode before t.TempDir cleanup removes the repo.
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	got, err := Resolve(repo, "ok")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "11-2026/ok" || got.Format != FormatText {
		t.Fatalf("got %+v, want 11-2026/ok text plan", got)
	}
}

func TestResolveSkipsSymlinkedPlan(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	outside := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(outside, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(repo, ".plans", "12-2026", "linked")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(linkDir, "plan.json")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	_, err := Resolve(repo, "linked")
	var ue *UnknownError
	if !errors.As(err, &ue) {
		t.Fatalf("got %v, want UnknownError", err)
	}
	if len(ue.Plans) != 0 {
		t.Fatalf("plans %v, want none", ue.Plans)
	}
}

func TestResolveSkipsSymlinkedPlansDirs(t *testing.T) {
	t.Parallel()
	// outsidePlan builds an outside directory holding 12-2026/p/plan.json.
	outsidePlan := func(t *testing.T) string {
		outside := t.TempDir()
		if err := os.MkdirAll(filepath.Join(outside, "12-2026", "p"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(outside, "12-2026", "p", "plan.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		return outside
	}
	expectUnknownNoPlans := func(t *testing.T, repo string) {
		t.Helper()
		_, err := Resolve(repo, "p")
		var ue *UnknownError
		if !errors.As(err, &ue) {
			t.Fatalf("got %v, want UnknownError", err)
		}
		if len(ue.Plans) != 0 {
			t.Fatalf("plans %v, want none", ue.Plans)
		}
	}

	t.Run("plans symlink", func(t *testing.T) {
		repo := newRepo(t)
		if err := os.Symlink(outsidePlan(t), filepath.Join(repo, ".plans")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		expectUnknownNoPlans(t, repo)
	})

	t.Run("month symlink", func(t *testing.T) {
		repo := newRepo(t)
		if err := os.MkdirAll(filepath.Join(repo, ".plans"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(outsidePlan(t), "12-2026"), filepath.Join(repo, ".plans", "12-2026")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		expectUnknownNoPlans(t, repo)
	})
}

func TestListPlansOrderIsStableForSameMonth(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	put(t, repo, "1-2026/x", "plan.json", "{}")
	put(t, repo, "01-2026/x", "plan.json", "{}")
	first, err := ListPlans(gitroot.Info{Root: repo, MainCheckout: repo})
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 {
		t.Fatalf("plans %v, want 2", planIDs(first))
	}
	if ids := planIDs(first); !reflect.DeepEqual(ids, []string{"01-2026/x", "1-2026/x"}) {
		t.Fatalf("order %v, want [01-2026/x 1-2026/x]", ids)
	}
	want := planIDs(first)
	for i := 0; i < 20; i++ {
		got, err := ListPlans(gitroot.Info{Root: repo, MainCheckout: repo})
		if err != nil {
			t.Fatal(err)
		}
		if ids := planIDs(got); !reflect.DeepEqual(ids, want) {
			t.Fatalf("iteration %d: order %v, want %v", i, ids, want)
		}
		_, err = Resolve(repo, "x")
		var ae *AmbiguousError
		if !errors.As(err, &ae) {
			t.Fatalf("iteration %d: got %v, want AmbiguousError", i, err)
		}
		if !reflect.DeepEqual(ae.Candidates, want) {
			t.Fatalf("iteration %d: candidates %v, want %v", i, ae.Candidates, want)
		}
	}
}
