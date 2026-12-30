package planrepotest

import (
	"os"
	"path/filepath"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// PlanRemote is the remote that a code repo made by Connect names, and the origin of its managed clone.
// The git config of the machines leads it to the bare remote of the Repo.
const PlanRemote = "https://git.example.com/team/plans.git"

// Settings is a plan-repo.json that every build accepts.
const Settings = `{"format": 1, "minAgiVersion": "0.30.0", "products": [{"id": "app"}], "hosts": {"git.example.com": "git"}}` + "\n"

// Code is a code repo on one machine, connected to the plan repo.
type Code struct {
	Dir     string
	DataDir string          // paths.DataDir of the machine
	Clone   *planrepo.Clone // the managed clone of the machine
}

// Connect makes a code repo on machine c, which it puts in use, and the managed clone of the plan repo.
// The first call commits and pushes the settings file of the plan repo. agi reaches the remote until the
// test ends. In a Repo of Prepared, whose prepare called it already, it changes no file.
func (c *Clone) Connect(r *Repo) *Code {
	c.t.Helper()
	c.Use()
	code := &Code{Dir: filepath.Join(filepath.Dir(c.Dir), "code"), DataDir: paths.FromOS().DataDir()}
	if _, err := os.Stat(code.Dir); err != nil {
		c.makeCode(code.Dir)
	}
	clone, err := planrepo.Find(code.DataDir, code.Dir)
	c.must(err)
	planrepo.AllowFileRemotes(c.t)
	c.must(clone.Make(c.t.Context(), Yes))
	code.Clone = clone
	c.t.Chdir(code.Dir)
	return code
}

func (c *Clone) makeCode(dir string) {
	c.t.Helper()
	c.Git("pull", "-q", "--ff-only")
	if _, err := os.Stat(c.path(planrepo.SettingsFile)); err != nil {
		c.Write(planrepo.SettingsFile, Settings)
		c.Commit("settings")
		c.Git("push", "-q")
	}
	c.Git("init", "-q", dir)
	settings := filepath.Join(dir, ".plans", "settings.json")
	c.must(os.MkdirAll(filepath.Dir(settings), 0o755))
	c.must(os.WriteFile(settings, []byte(`{"planRepo": {"remote": "`+PlanRemote+`", "product": "app"}}`+"\n"), 0o644))
	c.Git("-C", dir, "add", ".")
	c.Git("-C", dir, "commit", "-q", "-m", "connect")
}

// Yes is a planrepo.Ask of a person who agrees to everything.
func Yes(string) (bool, error) { return true, nil }

func (c *Clone) must(err error) {
	c.t.Helper()
	if err != nil {
		c.t.Fatal(err)
	}
}

// Empty replaces the remote by one without any commit, as a git server makes it, and lets agi reach it until the
// test ends. The clones in Dir of the machines keep the history of the old one.
func (r *Repo) Empty() {
	t := r.A.t
	t.Helper()
	r.A.must(os.RemoveAll(r.Remote))
	r.A.Git("init", "-q", "--bare", "-b", "main", r.Remote)
	planrepo.AllowFileRemotes(t)
}

// CodeRepo makes a code repo on machine c that is not connected to a plan repo, puts both in use and returns its
// folder.
func (c *Clone) CodeRepo(name string) string {
	c.t.Helper()
	c.Use()
	dir := filepath.Join(filepath.Dir(c.Dir), name)
	c.Git("init", "-q", dir)
	c.t.Chdir(dir)
	return dir
}
