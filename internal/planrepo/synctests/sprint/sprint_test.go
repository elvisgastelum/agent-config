// Package sprint_test has two machines that change sprint pages through one plan repo.
package sprint_test

import (
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

const (
	one   = "sprints/sprint-2026-01.md"
	two   = "sprints/sprint-2026-02.md"
	other = Plan + "progress/events/"
)

// pages gives both machines the two pages.
func pages(t *testing.T) (a, b *Machine) {
	t.Helper()
	_, a, b = Machines(t)
	a.Quiet(func() {
		ctx, leave, err := a.C.Enter(a.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer leave()
		for _, name := range []string{one, two} {
			if err := a.C.AddPage(ctx, name, []byte(Lines)); err != nil {
				t.Fatal(err)
			}
		}
	})
	b.Quiet(nil)
	return a, b
}

// both checks that both machines hold want and that nothing is left to do.
func both(t *testing.T, a, b *Machine, want map[string]string) {
	t.Helper()
	a.Quiet(nil)
	b.Quiet(nil)
	for _, m := range []*Machine{a, b} {
		for name, text := range want {
			if got := m.Read(name); got != text {
				t.Errorf("%s: %s is %q, want %q", m.M.Name, name, got, text)
			}
		}
		m.Clean()
	}
}

func TestPageBesideAnotherChange(t *testing.T) {
	a, b := pages(t)
	// b pushes while the command of a runs.
	said := a.Command(false, func() {
		a.Write(one, Swap("two", "two a"))
		b.Quiet(func() { b.Write(other+"E1.json", "{}\n") })
		a.M.Use()
	})
	if said != "" {
		t.Error(said)
	}
	both(t, a, b, map[string]string{one: Swap("two", "two a"), other + "E1.json": "{}\n"})
}

func TestTwoPages(t *testing.T) {
	a, b := pages(t)
	Both(a, b, other+"E1.json", "{}\n", "{}\n")
	a.Write(one, Swap("two", "two a"))
	b.Write(two, Swap("six", "six b"))
	a.Quiet(nil)
	b.Quiet(nil)
	both(t, a, b, map[string]string{one: Swap("two", "two a"), two: Swap("six", "six b")})
}

func TestSamePage(t *testing.T) {
	a, b := pages(t)
	theirs := Swap("two", "two a")
	Both(a, b, one, theirs, Swap("six", "six b"))
	said := b.Command(false, func() { b.Write(other+"E1.json", "{}\n") })
	Contains(t, said, one+" was changed on this machine and in the plan repo", b.Path(one))
	mixed := b.Read(one)
	if !planrepo.HasConflictMarkers(mixed) {
		t.Fatalf("no marker lines:\n%s", mixed)
	}
	a.Quiet(nil)
	if a.Read(one) != theirs || a.Read(other+"E1.json") == "" {
		t.Errorf("a has %q and %q", a.Read(one), a.Read(other+"E1.json"))
	}
	settled := Swap("two", "two settled")
	b.Write(one, settled)
	b.Quiet(nil)
	both(t, a, b, map[string]string{one: settled})
}
