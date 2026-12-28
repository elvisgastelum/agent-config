package app_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/gitsafe/planttest"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

const blockText = "<!-- BEGIN agent-config:fake-shared: managed by agent-config, edits inside this block are overwritten -->\nx\n<!-- END agent-config:fake-shared -->\n"

// noGit fails the test when the check asks for the repository.
func noGit(t *testing.T) func() (gitroot.Info, error) {
	return func() (gitroot.Info, error) {
		t.Helper()
		t.Error("the check resolved the repository")
		return gitroot.Info{}, nil
	}
}

func findInstall(t *testing.T, e *env, dir string, locate func() (gitroot.Info, error), items ...string) app.Install {
	t.Helper()
	in, err := e.a.Installs(dir, locate).Find(items)
	if err != nil {
		t.Fatalf("Find(%v) in %s: %v", items, dir, err)
	}
	return in
}

func wantInstall(t *testing.T, got app.Install, item string, scope app.InstallScope) {
	t.Helper()
	if got.Item != item || got.Scope != scope {
		t.Errorf("got %+v, want item %q scope %q", got, item, scope)
	}
}

func mkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func save(t *testing.T, e *env, entries ...config.Entry) {
	t.Helper()
	if err := e.a.SaveConfig(cfgWith(entries...)); err != nil {
		t.Fatal(err)
	}
}

// initRepo makes dir a repository with one commit.
func initRepo(t *testing.T, dir string) {
	t.Helper()
	planttest.Git(t, dir, "init", "-q")
	planttest.Git(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "x")
}

func TestInstalledNowhere(t *testing.T) {
	e := newEnv(t)
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-skill"), "", "")
	initRepo(t, e.proj)
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-skill", "fake-shared", "no-such-item"), "", "")
	save(t, e, entry("fake-skill", t.TempDir(), tiers.Claude), entry("fake-skill", filepath.Join(e.home, "gone"), tiers.Claude))
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-skill"), "", "")
	wantInstall(t, findInstall(t, e, e.proj, noGit(t)), "", "")
}

func TestInstalledUser(t *testing.T) {
	e := newEnv(t)
	install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude)), nil)
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-skill"), "fake-skill", app.InstalledUser)
	// Also from a folder that is gone.
	wantInstall(t, findInstall(t, e, filepath.Join(e.proj, "gone"), noGit(t), "fake-skill"), "fake-skill", app.InstalledUser)
}

func TestInstalledProject(t *testing.T) {
	e := newEnv(t)
	save(t, e, entry("fake-skill", e.proj, tiers.Claude))
	sub := mkdir(t, filepath.Join(e.proj, "a", "b"))
	// Also a project that is no repository.
	wantInstall(t, findInstall(t, e, sub, noGit(t), "fake-skill"), "fake-skill", app.InstalledProject)
	initRepo(t, e.proj)
	plans := mkdir(t, filepath.Join(e.proj, ".plans", "x"))
	mkdir(t, filepath.Join(plans, ".git"))
	put(t, filepath.Join(plans, ".git", "HEAD"), "ref: refs/heads/main\n")
	mkdir(t, filepath.Join(e.proj, "a", ".git")) // no repository
	for _, dir := range []string{e.proj, sub, plans} {
		in := findInstall(t, e, dir, noGit(t), "fake-skill")
		wantInstall(t, in, "fake-skill", app.InstalledProject)
		if in.Dir != e.proj {
			t.Errorf("Dir = %q, want %q", in.Dir, e.proj)
		}
	}
	// A repository inside the project is another project.
	nested := mkdir(t, filepath.Join(e.proj, "nested"))
	initRepo(t, nested)
	wantInstall(t, findInstall(t, e, nested, noGit(t), "fake-skill"), "", "")
}

func TestInstalledProjectThroughSymlink(t *testing.T) {
	e := newEnv(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(e.proj, link); err != nil {
		t.Skip(err)
	}
	save(t, e, entry("fake-skill", link, tiers.Claude))
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-skill"), "fake-skill", app.InstalledProject)
}

func TestInstalledMainCheckout(t *testing.T) {
	e := newEnv(t)
	initRepo(t, e.proj)
	pkg := mkdir(t, filepath.Join(e.proj, "pkg"))
	wt := filepath.Join(t.TempDir(), "wt")
	planttest.Git(t, e.proj, "worktree", "add", "-q", "-b", "wt", wt)
	wtPkg := mkdir(t, filepath.Join(wt, "pkg"))

	// No install in any project: git is not needed.
	wantInstall(t, findInstall(t, e, wt, noGit(t), "fake-skill"), "", "")
	save(t, e, entry("fake-skill", e.proj, tiers.Claude), entry("fake-shared", pkg, tiers.Codex))
	wantInstall(t, findInstall(t, e, wt, noGit(t), "fake-hook"), "", "")

	wantInstall(t, findInstall(t, e, wt, nil, "fake-skill"), "fake-skill", app.InstalledMainCheckout)
	wantInstall(t, findInstall(t, e, wtPkg, nil, "fake-skill"), "fake-skill", app.InstalledMainCheckout)
	// A folder of the worktree answers for the same folder of the main checkout only.
	wantInstall(t, findInstall(t, e, wt, nil, "fake-shared"), "", "")
	wantInstall(t, findInstall(t, e, wtPkg, nil, "fake-shared"), "fake-shared", app.InstalledMainCheckout)

	// One check resolves the repository once.
	calls := 0
	check := e.a.Installs(wt, func() (gitroot.Info, error) { calls++; return gitroot.Resolve(wt) })
	for range 3 {
		if _, err := check.Find([]string{"fake-skill"}); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Errorf("resolved the repository %d times", calls)
	}

	// Without a main checkout the answer is no; when git fails there is none.
	wantInstall(t, findInstall(t, e, wt, func() (gitroot.Info, error) { return gitroot.Info{}, gitroot.ErrNoWorkTree }, "fake-skill"), "", "")
	boom := errors.New("boom")
	_, err := e.a.Installs(wt, func() (gitroot.Info, error) { return gitroot.Info{}, boom }).Find([]string{"fake-skill"})
	if !errors.Is(err, app.ErrInstalledUnknown) || !errors.Is(err, boom) {
		t.Errorf("git failed: %v", err)
	}
}

func TestInstalledCommittedFiles(t *testing.T) {
	e := newEnv(t)
	skill := skillPath(e, tiers.OpenCode, e.proj)
	put(t, skill, "text of another version\n")
	// The files count only in a checkout.
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-skill"), "", "")
	initRepo(t, e.proj)
	sub := mkdir(t, filepath.Join(e.proj, "a", "b"))
	wantInstall(t, findInstall(t, e, sub, noGit(t), "fake-skill"), "fake-skill", app.InstalledCommitted)

	agents := filepath.Join(e.proj, "a", "AGENTS.md")
	put(t, agents, "# mentions agent-config:fake-shared\n")
	wantInstall(t, findInstall(t, e, sub, noGit(t), "fake-shared"), "", "")
	put(t, agents, "# mine\n\n"+blockText)
	wantInstall(t, findInstall(t, e, sub, noGit(t), "fake-shared"), "fake-shared", app.InstalledCommitted)
	// Folders beside and below the current one do not count.
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-shared"), "", "")

	if err := os.Remove(skill); err != nil {
		t.Fatal(err)
	}
	mkdir(t, skill) // a folder is no file
	wantInstall(t, findInstall(t, e, sub, noGit(t), "fake-skill"), "", "")
}

// TestInstalledCommittedDevice: a repository that links its instructions file to an endless device
// does not hang the check.
func TestInstalledCommittedDevice(t *testing.T) {
	if _, err := os.Stat("/dev/zero"); err != nil {
		t.Skip("no /dev/zero")
	}
	e := newEnv(t)
	initRepo(t, e.proj)
	if err := os.Symlink("/dev/zero", filepath.Join(e.proj, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-shared"), "", "")
}

// TestInstalledSharedCommand: any of the items that declare a command makes it available.
func TestInstalledSharedCommand(t *testing.T) {
	e := newEnv(t)
	initRepo(t, e.proj)
	save(t, e, entry("fake-skill", "", tiers.Claude))
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-shared", "fake-hook", "fake-skill"), "fake-skill", app.InstalledUser)
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-shared", "fake-hook"), "", "")
	put(t, filepath.Join(e.proj, "AGENTS.md"), blockText)
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-hook", "fake-shared"), "fake-shared", app.InstalledCommitted)
}

func TestInstalledUnreadableSources(t *testing.T) {
	e := newEnv(t)
	initRepo(t, e.proj)
	install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude)), nil)
	cfgPath, manifestPath := e.a.Paths().ConfigPath(), e.a.Paths().StatePaths().Manifest
	unknown := func(name string, parts ...string) {
		t.Helper()
		_, err := e.a.Installs(e.proj, noGit(t)).Find([]string{"fake-shared"})
		if !errors.Is(err, app.ErrInstalledUnknown) {
			t.Errorf("%s: err = %v, want ErrInstalledUnknown", name, err)
			return
		}
		for _, part := range append(parts, "fake-shared") {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: %q does not name %q", name, err, part)
			}
		}
	}

	// The records answer for a configuration that is broken or gone.
	for _, text := range []string{"{", "null", "[]", ""} {
		put(t, cfgPath, text)
		wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-skill"), "fake-skill", app.InstalledUser)
		unknown("config "+text, "config.json")
	}
	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-skill"), "fake-skill", app.InstalledUser)
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-shared"), "", "")

	// Without either, the committed files still answer.
	put(t, manifestPath, "{")
	unknown("manifest", "manifest.json")
	put(t, cfgPath, "{")
	unknown("both", "config.json", "manifest.json")
	put(t, filepath.Join(e.proj, "AGENTS.md"), blockText)
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-shared"), "fake-shared", app.InstalledCommitted)

	// A good configuration decides alone: a record without an entry is a file an uninstall kept.
	save(t, e)
	wantInstall(t, findInstall(t, e, e.proj, noGit(t), "fake-skill"), "", "")

	if _, err := e.a.Installs(filepath.Join(e.proj, "gone"), noGit(t)).Find([]string{"fake-skill"}); !errors.Is(err, app.ErrInstalledUnknown) {
		t.Errorf("folder that is gone: %v", err)
	}
}
