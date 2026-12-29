package planrepotest

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

const (
	Plan  = "plans/12-2026/shop/"
	Body  = Plan + "tickets/T1.md"
	Lines = "one\ntwo\nthree\nfour\nfive\nsix\nseven\n"
)

// machine is one side of a two-clone test.
type Machine struct {
	*testing.T
	M *Clone
	C *planrepo.Clone
}

// testLimit is long, so that a busy machine does not end the syncs of tests that are not about the limit.
const TestLimit = 5 * time.Minute

// machines gives two machines whose managed clones hold one plan with a ticket and its body.
func Machines(t *testing.T) (r *Repo, a, b *Machine) {
	r = Prepared(t, "a plan", func(r *Repo) {
		r.A.Write(Plan+"plan.json", "{}\n")
		r.A.Write(Plan+"tickets/T1.json", "{}\n")
		r.A.Write(Body, Lines)
		r.A.Write("sprints/roadmap.md", Lines)
		r.A.Commit("a plan")
		r.A.Git("push", "-q")
		r.A.Connect(r)
		r.B.Connect(r)
	})
	return r, &Machine{t, r.A, r.A.Connect(r).Clone}, &Machine{t, r.B, r.B.Connect(r).Clone}
}

func (m *Machine) Path(name string) string { return filepath.Join(m.C.Root, filepath.FromSlash(name)) }

func (m *Machine) Write(name, text string) { m.Helper(); WriteText(m.T, m.Path(name), text, 0o644) }

func (m *Machine) Read(name string) string { m.Helper(); return ReadText(m.T, m.Path(name)) }

// command is one agi command on the machine that does work. It returns what the sync said.
func (m *Machine) Command(noPush bool, work func()) string {
	m.Helper()
	m.M.Use()
	s := m.C.NewSync(noPush, TestLimit)
	said := []string{}
	note := func(err error) {
		if err != nil {
			said = append(said, err.Error())
		}
	}
	note(s.Before(m.Context()))
	if work != nil {
		work()
	}
	note(s.After(m.Context()))
	return strings.Join(append(s.Notes(), said...), "\n")
}

// quiet is command for a sync that has nothing to say.
func (m *Machine) Quiet(work func()) {
	m.Helper()
	if said := m.Command(false, work); said != "" {
		m.Fatalf("%s: %s", m.M.Name, said)
	}
}

func (m *Machine) Git(args ...string) string {
	m.Helper()
	m.M.Use()
	return strings.TrimSpace(MustGit(m.T, m.C, args...))
}

// online runs git as the person does, who may use every remote.
func (m *Machine) Online(args ...string) string {
	m.Helper()
	m.M.Use()
	return m.M.Git(append([]string{"-C", m.C.Root}, args...)...)
}

// clean checks that nothing waits on the machine and that no trace of a sync is left.
func (m *Machine) Clean() {
	m.Helper()
	if out := m.Git("status", "--porcelain"); out != "" {
		m.Errorf("%s: git status:\n%s", m.M.Name, out)
	}
	if out := m.Git("for-each-ref", "--format=%(refname)", "refs/agi"); out != "refs/agi/accepted\nrefs/agi/last" && out != "" {
		m.Errorf("%s: refs are left: %s", m.M.Name, out)
	}
	if left, _ := filepath.Glob(filepath.Join(m.C.Home, "sync-*")); len(left) > 0 {
		m.Errorf("%s: %v", m.M.Name, left)
	}
}

func Contains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("%q is missing in:\n%s", p, text)
		}
	}
}

// both lets a and b change one file before either sees the change of the other, and a push first.
func Both(a, b *Machine, name, ofA, ofB string) {
	a.Helper()
	a.Write(name, ofA)
	b.Write(name, ofB)
	a.Quiet(nil)
}

func Swap(old, new string) string { return strings.Replace(Lines, old+"\n", new+"\n", 1) }

const BroughtBack = "had been deleted on this machine"

// byHand commits everything that is staged, as a person does in the clone.
func (m *Machine) ByHand() {
	m.Helper()
	m.Git("commit", "-q", "-m", "by hand")
}

// unpushed gives a an edit of T1.md and a new ticket T9 that only its own commits hold.
func Unpushed(a *Machine) {
	a.Helper()
	if said := a.Command(true, func() {
		a.Write(Body, strings.Replace(Lines, "one", "ONE", 1))
		a.Write(Plan+"tickets/T9.json", "{\"id\":9}\n")
		a.Write(Plan+"tickets/T9.md", "nine\n")
	}); said != "" {
		a.Fatal(said)
	}
}

// arrived checks that both machines have the plan with the body text, and that nothing is left to do.
func Arrived(t *testing.T, a, b *Machine, text string) {
	t.Helper()
	b.Quiet(nil)
	a.Quiet(nil)
	for _, m := range []*Machine{a, b} {
		if got := m.Read(Body); got != text {
			t.Errorf("%s: the body is %q, want %q", m.M.Name, got, text)
		}
		for _, name := range []string{"plan.json", "tickets/T1.json"} {
			if m.Read(Plan+name) == "" {
				t.Errorf("%s: %s is gone", m.M.Name, name)
			}
		}
		m.Clean()
	}
}

// deleteForEveryone deletes files in the plan repo, without agi.
func DeleteForEveryone(r *Repo, names ...string) {
	r.A.Use()
	r.A.Git("pull", "-q")
	r.A.Git(append([]string{"rm", "-q"}, names...)...)
	r.A.Git("commit", "-q", "-m", "by hand")
	r.A.Git("push", "-q", "origin", "HEAD:main")
}

// upstream does work in a clone that agi does not know, and pushes it.
func Upstream(r *Repo, work func(git func(args ...string))) {
	r.A.Use()
	r.A.Git("pull", "-q")
	work(func(args ...string) { r.A.Git(args...) })
	r.A.Git("push", "-q", "origin", "HEAD:main")
}

// killed runs the first half of a command that is killed at a point, before it can say anything.
func (m *Machine) Killed(point string) {
	planrepo.SetAt(m.T, func(at, _ string) error {
		if at == point {
			return errors.New("killed")
		}
		return nil
	})
	m.M.Use()
	if err := m.C.NewSync(false, TestLimit).Before(m.Context()); err == nil || !strings.Contains(err.Error(), "killed") {
		m.Errorf("not killed at %s: %v", point, err)
	}
	planrepo.SetAt(m.T, func(string, string) error { return nil })
}

// readText returns the text of a file, "" when it is not there.
func ReadText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

func WriteText(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func MustGit(t *testing.T, c *planrepo.Clone, args ...string) string {
	t.Helper()
	out, err := c.Git(t.Context(), args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// MarkerID is a marker line that agi wrote.
var MarkerID = regexp.MustCompile(`(?m)^((?:<<<<<<< this machine|>>>>>>> plan repo)) [0-9a-f]{8}$`)
