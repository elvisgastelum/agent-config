// Package prds_test has two machines that make, number and remove PRDs through one plan repo.
package prds_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/prd"
)

const (
	dir                = "prds/app/"
	alpha              = dir + "alpha.md"
	beta               = dir + "beta.md"
	gamma              = dir + "gamma.md"
	id1, id2, id3, id4 = "PRD-APP-001", "PRD-APP-002", "PRD-APP-003", "PRD-APP-004"
)

// text is a small PRD that names its own id twice, once in lower case.
func text(name, id, extra string) string {
	return "---\nid: " + id + "\ntitle: " + name + "\nstatus: draft\n---\nThis is " + id + ", also written " + strings.ToLower(id) + ".\n" + extra
}

// inClone does work with the clone locked, as a command of agi does.
func inClone(m *Machine, work func(ctx context.Context) error) error {
	m.Helper()
	m.M.Use()
	ctx, leave, err := m.C.Enter(m.Context())
	if err != nil {
		m.Fatal(err)
	}
	defer leave()
	return work(ctx)
}

func addText(m *Machine, name, content string) error {
	m.Helper()
	return inClone(m, func(ctx context.Context) error { return m.C.AddPage(ctx, name, []byte(content)) })
}

func add(m *Machine, name, id, extra string) {
	m.Helper()
	if err := addText(m, name, text(name, id, extra)); err != nil {
		m.Fatal(err)
	}
}

func idOf(m *Machine, name string) string {
	m.Helper()
	fm, _, err := prd.ParseFrontmatter([]byte(m.Read(name)))
	if err != nil {
		m.Fatalf("%s: %s: %v", m.M.Name, name, err)
	}
	return fm.ID
}

// same checks that both machines hold the pages with these ids and one text, and that nothing is left to do.
func same(t *testing.T, a, b *Machine, ids map[string]string) {
	t.Helper()
	for _, m := range []*Machine{a, b, a} { // a may bring in what b wrote
		m.Command(false, nil)
	}
	for name, id := range ids {
		for _, m := range []*Machine{a, b} {
			if got := idOf(m, name); got != id {
				t.Errorf("%s: %s has the id %q, want %q", m.M.Name, name, got, id)
			}
			if planrepo.HasConflictMarkers(m.Read(name)) {
				t.Errorf("%s: %s is in conflict", m.M.Name, name)
			}
		}
		if a.Read(name) != b.Read(name) {
			t.Errorf("%s differs:\n%s\n%s", name, a.Read(name), b.Read(name))
		}
	}
	a.Clean()
	b.Clean()
	a.Quiet(nil)
	b.Quiet(nil)
}

// TestSameIDAtOnce: b pushes its PRD while the command of a runs, so the page of a takes the next number.
func TestSameIDAtOnce(t *testing.T) {
	_, a, b := Machines(t)
	said := a.Command(false, func() {
		add(a, alpha, id1, "")
		b.Quiet(func() {
			add(b, beta, id1, "")
			b.Write("sprints/roadmap.md", "do "+id1+"\n")
			b.Write(Plan+"tickets/T1.json", `{"title":"`+id1+`"}`+"\n")
		})
		a.M.Use()
	})
	Contains(t, said, alpha+" has the id "+id2+" now: "+beta+" had "+id1+" first", Plan+"tickets/T1.json", "sprints/roadmap.md")
	same(t, a, b, map[string]string{alpha: id2, beta: id1})
	if got := a.Read(alpha); strings.Contains(strings.ToUpper(got), id1) {
		t.Errorf("the old id is left:\n%s", got)
	}
	Contains(t, a.Read(alpha), "This is "+id2+", also written "+id2)
}

func TestRejectedPushIsRetried(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() {
		add(a, alpha, id1, "")
		b.Quiet(func() { b.Write("sprints/roadmap.md", "new\n") })
		a.M.Use()
	})
	b.Quiet(nil)
	if got := b.Read(alpha); got != text(alpha, id1, "") {
		t.Errorf("b has %q", got)
	}
}

func TestIDEditedByHand(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() {
		add(a, alpha, id1, "")
		add(a, beta, id2, "")
		add(a, gamma, id3, "")
	})
	b.Quiet(nil)
	b.Write(beta, strings.Replace(b.Read(beta), "id: "+id2, "id: "+id1, 1))
	Contains(t, b.Command(false, nil), beta+" has the id "+id4+" now: "+alpha+" had "+id1+" first")
	same(t, a, b, map[string]string{alpha: id1, beta: id4, gamma: id3})
}

// TestPushedWithoutAgi: each machine settles alone, and both give the pushed page the same number.
func TestPushedWithoutAgi(t *testing.T) {
	r, a, b := Machines(t)
	if said := a.Command(true, func() { add(a, gamma, id2, "") }); said != "" {
		t.Fatal(said)
	}
	Upstream(r, func(git func(args ...string)) {
		r.A.Write(alpha, text(alpha, id1, ""))
		r.A.Write(beta, text(beta, id1, ""))
		git("add", "-A")
		git("commit", "-q", "-m", "by hand")
	})
	Contains(t, a.Command(true, nil), beta+" has the id "+id2+" now", gamma+" has the id "+id3+" now")
	Contains(t, b.Command(true, nil), beta+" has the id "+id2+" now")
	same(t, a, b, map[string]string{alpha: id1, beta: id2, gamma: id3})
}

func TestTwoUnpushed(t *testing.T) {
	_, a, b := Machines(t)
	said := a.Command(false, func() {
		add(a, alpha, id1, "")
		add(a, beta, id1, "")
	})
	Contains(t, said, beta+" has the id "+id2+" now: "+alpha+" had "+id1+" first")
	b.Quiet(nil) // the first push had the new id already
	if got := idOf(b, beta); got != id2 {
		t.Errorf("b has %q", got)
	}
	same(t, a, b, map[string]string{alpha: id1, beta: id2})
}

func TestConflictAndMalformedPage(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() { add(a, alpha, id1, "one\n") })
	b.Quiet(nil)
	Both(a, b, alpha, text(alpha, id1, "of a\n"), text(alpha, id1, "of b\n"))
	b.Command(false, nil)
	held := b.Read(alpha)
	if !planrepo.HasConflictMarkers(held) {
		t.Fatalf("no conflict:\n%s", held)
	}
	said := b.Command(false, func() {
		if err := addText(b, beta, "---\nid: "+id1+"\ntitle: [\n---\n"); err != nil {
			t.Fatal(err)
		}
	})
	Contains(t, said, beta+" has the id "+id2+" now: "+alpha+" had "+id1+" first")
	if strings.Contains(said, alpha+" has the id") || b.Read(alpha) != held {
		t.Errorf("the page in conflict was touched: %s\n%s", said, b.Read(alpha))
	}
	a.Quiet(nil)
	Contains(t, a.Read(beta), "id: "+id2+"\n")
}

func TestIDThatAgiCannotRewrite(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() { add(a, alpha, id1, "") })
	b.Quiet(nil)
	said := b.Command(false, func() {
		if err := addText(b, beta, "---\nid: \"PRD-APP-\\x30\\x30\\x31\"\n---\n"); err != nil {
			t.Fatal(err)
		}
	})
	Contains(t, said, beta+" has the id "+id1, "agi cannot change it", "the next number is "+id2)
	a.Quiet(nil)
	if got := a.Read(beta); got != "" {
		t.Errorf("the page reached the remote: %q", got)
	}
	b.Write(beta, "---\nid: "+id2+"\n---\n") // the person mends it between two commands
	b.Quiet(nil)
	same(t, a, b, map[string]string{alpha: id1, beta: id2})
}

func TestRemovePage(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() {
		add(a, alpha, id1, "")
		add(a, beta, id2, "")
	})
	b.Quiet(nil)
	remove := func(name string) error {
		return inClone(a, func(ctx context.Context) error {
			_, err := a.C.RemovePage(ctx, name)
			return err
		})
	}
	a.Quiet(func() {
		if err := remove(alpha); err != nil {
			t.Error(err)
		}
	})
	b.Quiet(nil)
	if got := b.Read(alpha); got != "" {
		t.Errorf("b still has %q", got)
	}
	a.Write(beta, "not committed\n")
	if err := remove(beta); err == nil || !strings.Contains(err.Error(), "could not commit yet") {
		t.Errorf("err = %v", err)
	}
	if a.Read(beta) != "not committed\n" {
		t.Error("the text is gone")
	}
}

func TestAddPage(t *testing.T) {
	_, a, b := Machines(t)
	WriteText(t, a.Path(".git/info/exclude"), "*.md\n", 0o644)
	a.Quiet(func() { add(a, alpha, id1, "") })
	b.Quiet(nil)
	if b.Read(alpha) == "" {
		t.Error("an ignored page did not arrive")
	}
	var exists *planrepo.PageExistsError
	for _, name := range []string{alpha, dir + "Alpha.md"} {
		if err := addText(a, name, "x\n"); !errors.As(err, &exists) || exists.Name != alpha {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"notes/x.md", Plan + "tickets/T2.md", "prds/x.md"} {
		if err := addText(a, name, "x\n"); err == nil || !strings.Contains(err.Error(), "cannot be the name of a page") {
			t.Errorf("%s: %v", name, err)
		}
	}
	var secret *planrepo.SecretError
	if err := addText(a, beta, "ghp_"+strings.Repeat("a", 36)+"\n"); !errors.As(err, &secret) {
		t.Errorf("err = %v", err)
	}
	for _, name := range []string{beta, "notes/x.md"} {
		if got := a.Read(name); got != "" {
			t.Errorf("a refused page was written: %s: %q", name, got)
		}
	}
}
