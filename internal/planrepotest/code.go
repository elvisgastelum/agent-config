package planrepotest

import (
	"os"
	"path/filepath"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// PlanRemote is the remote that a code repo made by Connect names. The managed clone really comes from
// the bare remote of the Repo, because settings accept no file URL.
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
// The first call commits and pushes the settings file of the plan repo.
func (c *Clone) Connect(r *Repo) *Code {
	c.t.Helper()
	c.Use()
	c.Git("pull", "-q", "--ff-only")
	if _, err := os.Stat(c.path(planrepo.SettingsFile)); err != nil {
		c.Write(planrepo.SettingsFile, Settings)
		c.Commit("settings")
		c.Git("push", "-q")
	}
	code := &Code{Dir: filepath.Join(filepath.Dir(c.Dir), "code"), DataDir: paths.FromOS().DataDir()}
	c.Git("init", "-q", code.Dir)
	settings := filepath.Join(code.Dir, ".plans", "settings.json")
	c.must(os.MkdirAll(filepath.Dir(settings), 0o755))
	c.must(os.WriteFile(settings, []byte(`{"planRepo": {"remote": "`+PlanRemote+`", "product": "app"}}`+"\n"), 0o644))
	c.Git("-C", code.Dir, "add", ".")
	c.Git("-C", code.Dir, "commit", "-q", "-m", "connect")
	clone, err := planrepo.Find(code.DataDir, code.Dir)
	c.must(err)
	c.must(clone.Prepare())
	c.Git("clone", "-q", r.URL(), clone.Root)
	code.Clone = clone
	c.t.Chdir(code.Dir)
	return code
}

func (c *Clone) must(err error) {
	c.t.Helper()
	if err != nil {
		c.t.Fatal(err)
	}
}
