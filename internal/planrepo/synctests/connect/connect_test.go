package connect_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// at is the plan repo of a code repo on machine m, which it puts in use.
func at(t *testing.T, m *Clone) *planrepo.Clone {
	t.Helper()
	m.CodeRepo("repo")
	c, err := planrepo.At(paths.FromOS().DataDir(), PlanRemote)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func settings(t *testing.T, ids ...string) []byte {
	t.Helper()
	var list []planrepo.Product
	for _, id := range ids {
		list = append(list, planrepo.Product{ID: id})
	}
	data, err := planrepo.NewSettings(list, map[string]planrepo.Provider{"git.example.com": planrepo.ProviderGit})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// scratch is a clone of the remote that agi does not know, made by the other machine.
func scratch(t *testing.T, r *Repo) (dir string, git func(args ...string) string) {
	t.Helper()
	dir = t.TempDir()
	r.B.Git("clone", "-q", r.URL(), dir)
	return dir, func(args ...string) string {
		t.Helper()
		return r.B.Git(append([]string{"-C", dir}, args...)...)
	}
}

// publish commits one file to the main branch of the remote.
func publish(t *testing.T, r *Repo, name, text string) {
	t.Helper()
	dir, git := scratch(t, r)
	WriteText(t, filepath.Join(dir, name), text, 0o644)
	git("add", "-A")
	git("commit", "-q", "-m", "by hand")
	git("push", "-q", "origin", "HEAD:refs/heads/main")
}

func remote(r *Repo, args ...string) string {
	return r.A.Git(append([]string{"--git-dir=" + r.Remote}, args...)...)
}

func refs(r *Repo) string { return remote(r, "for-each-ref") }

func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s is there: %v", path, err)
	}
}

// holds checks that the remote has one commit, with want as its only file, and that the clone is on it.
func holds(t *testing.T, r *Repo, c *planrepo.Clone, want []byte) {
	t.Helper()
	if n := remote(r, "rev-list", "--count", "--all"); n != "1" {
		t.Errorf("%s commits", n)
	}
	if files := remote(r, "ls-tree", "-r", "--name-only", "main"); files != planrepo.SettingsFile {
		t.Errorf("files: %q", files)
	}
	file := filepath.Join(t.TempDir(), "want")
	WriteText(t, file, string(want), 0o644)
	if got, hash := remote(r, "rev-parse", "main:"+planrepo.SettingsFile), r.A.Git("hash-object", "--no-filters", file); got != hash {
		t.Errorf("the remote has other bytes: %s", remote(r, "cat-file", "-p", got))
	}
	if got := ReadText(t, filepath.Join(c.Root, planrepo.SettingsFile)); got != string(want) {
		t.Errorf("the clone has %q", got)
	}
	if head := strings.TrimSpace(MustGit(t, c, "rev-parse", "HEAD")); head != remote(r, "rev-parse", "main") {
		t.Errorf("the clone is on %s", head)
	}
	if out := MustGit(t, c, "status", "--porcelain"); out != "" {
		t.Errorf("git status: %s", out)
	}
	gone(t, filepath.Join(c.Home, "new"))
}

func productIDs(o planrepo.Opened) string {
	var ids []string
	for _, p := range o.Settings.Products {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, " ")
}

func TestCreate(t *testing.T) {
	r := New(t)
	r.Empty()
	want := settings(t, "app")
	c := at(t, r.A)
	o, err := c.Create(t.Context(), want, Yes, TestLimit)
	if err != nil || !o.Created || productIDs(o) != "app" {
		t.Fatalf("Created %v, products %q, %v", o.Created, productIDs(o), err)
	}
	holds(t, r, c, want)
	was := refs(r)
	o, err = c.Create(t.Context(), settings(t, "other"), Yes, TestLimit)
	if err != nil || o.Created || productIDs(o) != "app" || refs(r) != was {
		t.Errorf("again: Created %v, products %q, %v", o.Created, productIDs(o), err)
	}

	// Another machine gets the one that is there.
	b := at(t, r.B)
	o, err = b.Create(t.Context(), settings(t, "other"), Yes, TestLimit)
	if err != nil || o.Created || productIDs(o) != "app" || refs(r) != was {
		t.Fatalf("second machine: Created %v, products %q, %v", o.Created, productIDs(o), err)
	}
	holds(t, r, b, want)
}

// TestCreateAtOnce: somebody else pushes the first commit right before this push.
func TestCreateAtOnce(t *testing.T) {
	r := New(t)
	r.Empty()
	winner := settings(t, "win")
	c := at(t, r.A)
	planrepo.OnlySteps(t)
	calls := 0
	planrepo.BeforeCommit(1, "race", func(context.Context, *planrepo.Clone, []planrepo.CommitFile) error {
		if calls++; calls == 1 {
			publish(t, r, planrepo.SettingsFile, string(winner))
		}
		return nil
	})
	o, err := c.Create(t.Context(), settings(t, "lose"), Yes, TestLimit)
	if err != nil || o.Created || productIDs(o) != "win" || calls != 1 {
		t.Fatalf("Created %v, products %q, %d calls, %v", o.Created, productIDs(o), calls, err)
	}
	holds(t, r, c, winner)
}

func TestCreateRefuses(t *testing.T) {
	readme := func(t *testing.T, r *Repo) {
		r.Empty()
		publish(t, r, "README.md", "hello\n")
	}
	for _, tc := range []struct {
		name   string
		remote func(t *testing.T, r *Repo)
	}{
		{"a README", readme},
		{"an empty commit", func(t *testing.T, _ *Repo) { planrepo.AllowFileRemotes(t) }},
		{"a tag alone", func(t *testing.T, r *Repo) {
			r.Empty()
			_, git := scratch(t, r)
			git("commit", "-q", "--allow-empty", "-m", "tagged")
			git("push", "-q", "origin", "HEAD:refs/tags/v1")
		}},
		{"a symlink", func(t *testing.T, r *Repo) {
			r.Empty()
			dir, git := scratch(t, r)
			WriteText(t, filepath.Join(dir, "target"), "elsewhere", 0o644)
			// Not a link on disk, which Windows may not allow.
			git("update-index", "--add", "--cacheinfo", "120000,"+git("hash-object", "-w", "target")+",link")
			git("commit", "-q", "-m", "link")
			git("push", "-q", "origin", "HEAD:refs/heads/main")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(t)
			tc.remote(t, r)
			was := refs(r)
			c := at(t, r.A)
			_, err := c.Create(t.Context(), settings(t, "app"), Yes, TestLimit)
			var refused *planrepo.NotEmptyError
			if !errors.As(err, &refused) {
				t.Errorf("err = %v", err)
			}
			if now := refs(r); now != was {
				t.Errorf("the remote changed:\n%s", now)
			}
			gone(t, c.Root)
			gone(t, filepath.Join(c.Home, "new"))
		})
	}
}

func TestCreateFails(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, r *Repo)
		check func(err error) bool
	}{
		{"a step", func(t *testing.T, _ *Repo) {
			planrepo.OnlySteps(t)
			planrepo.BeforeCommit(1, "scan", func(context.Context, *planrepo.Clone, []planrepo.CommitFile) error {
				return errors.New("a secret")
			})
		}, func(err error) bool {
			var step *planrepo.StepError
			return errors.As(err, &step) && step.Step == "scan"
		}},
		{"no name", func(t *testing.T, r *Repo) {
			config := filepath.Join(t.TempDir(), "gitconfig")
			WriteText(t, config, "[url \""+r.URL()+"\"]\n\tinsteadOf = "+PlanRemote+"\n", 0o600)
			t.Setenv("GIT_CONFIG_GLOBAL", config)
		}, func(err error) bool { return errors.Is(err, planrepo.ErrNoIdentity) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(t)
			r.Empty()
			c := at(t, r.A)
			tc.setup(t, r)
			if _, err := c.Create(t.Context(), settings(t, "app"), Yes, TestLimit); !tc.check(err) {
				t.Errorf("err = %v", err)
			}
			if now := refs(r); now != "" {
				t.Errorf("the remote changed:\n%s", now)
			}
			gone(t, c.Root)
			gone(t, filepath.Join(c.Home, "new"))
		})
	}
}

func TestAsk(t *testing.T) {
	r := New(t)
	r.Empty()
	c := at(t, r.A)
	data := settings(t, "app")
	var unconfirmed *planrepo.UnconfirmedError
	if _, err := c.Create(t.Context(), data, nil, TestLimit); !errors.As(err, &unconfirmed) || unconfirmed.Declined {
		t.Errorf("Create without a person: %v", err)
	}
	if _, err := c.Open(t.Context(), nil, TestLimit); !errors.As(err, &unconfirmed) || unconfirmed.Declined {
		t.Errorf("Open without a person: %v", err)
	}
	gone(t, c.Home)
	no := func(string) (bool, error) { return false, nil }
	if _, err := c.Create(t.Context(), data, no, TestLimit); !errors.As(err, &unconfirmed) || !unconfirmed.Declined {
		t.Errorf("declined: %v", err)
	}
	gone(t, c.Root)
	if now := refs(r); now != "" {
		t.Fatalf("the remote changed:\n%s", now)
	}
	asked := 0
	ask := func(string) (bool, error) { asked++; return true, nil }
	if _, err := c.Create(t.Context(), data, ask, TestLimit); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Open(t.Context(), ask, TestLimit); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Create(t.Context(), data, ask, TestLimit); err != nil {
		t.Fatal(err)
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
}

func TestOpenWithoutAPlanRepo(t *testing.T) {
	for _, tc := range []struct {
		name  string
		empty bool
	}{{"empty", true}, {"a README", false}} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(t)
			r.Empty()
			if !tc.empty {
				publish(t, r, "README.md", "hello\n")
			}
			was := refs(r)
			c := at(t, r.A)
			_, err := c.Open(t.Context(), Yes, TestLimit)
			var none *planrepo.NoPlanRepoError
			if !errors.As(err, &none) || none.Empty != tc.empty {
				t.Errorf("err = %v", err)
			}
			if refs(r) != was {
				t.Error("the remote changed")
			}
			gone(t, c.Root)
			gone(t, filepath.Join(c.Home, "new"))
		})
	}
}

func TestOpenBringsUpToDate(t *testing.T) {
	r := New(t)
	r.Empty()
	c := at(t, r.A)
	if _, err := c.Create(t.Context(), settings(t, "app"), Yes, TestLimit); err != nil {
		t.Fatal(err)
	}
	publish(t, r, planrepo.SettingsFile, string(settings(t, "app", "web")))
	o, err := c.Open(t.Context(), Yes, TestLimit)
	if err != nil || productIDs(o) != "app web" {
		t.Fatalf("products %q, %v", productIDs(o), err)
	}
	if err := os.Rename(r.Remote, r.Remote+".away"); err != nil {
		t.Fatal(err)
	}
	o, err = c.Open(t.Context(), Yes, TestLimit)
	if err != nil || productIDs(o) != "app web" {
		t.Fatalf("offline: products %q, %v", productIDs(o), err)
	}
	// A test build also notes that it has no release version.
	said := strings.Join(o.Notes, "\n")
	if n := strings.Count(said, "could not reach the plan repo"); n != 1 {
		t.Errorf("%d notes about the remote:\n%s", n, said)
	}
}

func TestPickProduct(t *testing.T) {
	r := New(t)
	c := at(t, r.A)
	for _, tc := range []struct {
		name     string
		have     []string
		id, want string // want "" is a *ProductError
	}{
		{"the only one", []string{"app"}, "", "app"},
		{"named", []string{"app", "web"}, "web", "web"},
		{"none chosen", []string{"app", "web"}, "", ""},
		{"unknown", []string{"app", "web"}, "shop", ""},
		{"no products", nil, "", ""},
		{"no products, named", nil, "app", ""},
	} {
		o := planrepo.Opened{Clone: c}
		for _, id := range tc.have {
			o.Settings.Products = append(o.Settings.Products, planrepo.Product{ID: id})
		}
		got, err := o.PickProduct(tc.id)
		if tc.want != "" {
			if err != nil || got != tc.want {
				t.Errorf("%s: %q, %v", tc.name, got, err)
			}
			continue
		}
		var bad *planrepo.ProductError
		if !errors.As(err, &bad) || got != "" {
			t.Errorf("%s: %q, %v", tc.name, got, err)
			continue
		}
		Contains(t, err.Error(), tc.have...)
	}
}

func TestTooNew(t *testing.T) {
	newer := strings.Replace(Settings, `"format": 1`, `"format": 99`, 1)
	for _, tc := range []struct {
		name string
		use  func(ctx context.Context, c *planrepo.Clone, data []byte) error
	}{
		{"open", func(ctx context.Context, c *planrepo.Clone, _ []byte) error {
			_, err := c.Open(ctx, Yes, TestLimit)
			return err
		}},
		{"create", func(ctx context.Context, c *planrepo.Clone, data []byte) error {
			_, err := c.Create(ctx, data, Yes, TestLimit)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(t)
			r.Empty()
			publish(t, r, planrepo.SettingsFile, newer)
			was := refs(r)
			c := at(t, r.A)
			err := tc.use(t.Context(), c, settings(t, "app"))
			if !errors.Is(err, planrepo.ErrTooOld) {
				t.Fatalf("err = %v", err)
			}
			if staging := filepath.Join(c.Home, "new"); strings.Contains(err.Error(), staging) {
				t.Errorf("it names the staging folder: %v", err)
			} else {
				gone(t, staging)
			}
			gone(t, c.Root)
			if refs(r) != was {
				t.Error("the remote changed")
			}
		})
	}
}

// TestCreateNamesAWrongDefaultBranch: a plain bare repository may have another default branch, which other machines
// would look for.
func TestCreateNamesAWrongDefaultBranch(t *testing.T) {
	r := New(t)
	r.Empty()
	r.A.Git("--git-dir="+r.Remote, "symbolic-ref", "HEAD", "refs/heads/master")
	settings, err := planrepo.NewSettings([]planrepo.Product{{ID: "app"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.A.Use()
	clone, err := planrepo.At(paths.FromOS().DataDir(), PlanRemote)
	if err != nil {
		t.Fatal(err)
	}
	o, err := clone.Create(t.Context(), settings, Yes, planrepo.DefaultSyncLimit)
	if err != nil || !o.Created || !strings.Contains(strings.Join(o.Notes, "\n"), "git symbolic-ref HEAD refs/heads/main") {
		t.Fatalf("created %v, notes %q, error %v", o.Created, o.Notes, err)
	}
	r.A.Git("--git-dir="+r.Remote, "symbolic-ref", "HEAD", "refs/heads/main")
	r.B.Use()
	if clone, err = planrepo.At(paths.FromOS().DataDir(), PlanRemote); err != nil {
		t.Fatal(err)
	}
	if _, err := clone.Open(t.Context(), Yes, planrepo.DefaultSyncLimit); err != nil {
		t.Error(err)
	}
}
