// Package movepages_test tests pages and products that agi run plan move --pages copies into the plan repo, with two
// machines.
package movepages_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	_ "github.com/elvisgastelum/agent-config/internal/prd" // the step that settles PRD ids
)

const page = "sprints/sprint-2026-01.md"

func move(m *Machine, products []planrepo.Product, texts ...string) error {
	m.Helper()
	m.M.Use()
	ctx, leave, err := m.C.Enter(m.Context())
	if err != nil {
		m.Fatal(err)
	}
	defer leave()
	settings, err := m.C.SettingsToChange(ctx)
	if err != nil {
		return err
	}
	changed, _, err := planrepo.AddProducts(settings, products)
	if err != nil {
		return err
	}
	var pages []planrepo.Moved
	for i := 0; i < len(texts); i += 2 {
		pages = append(pages, planrepo.MovedPage(texts[i], []byte(texts[i+1])))
	}
	why, err := m.C.CheckMove(pages)
	if err := errors.Join(append(why, err)...); err != nil {
		return err
	}
	_, err = m.C.MovePages(ctx, changed, pages, nil)
	return err
}

func mustMove(m *Machine, products []planrepo.Product, texts ...string) func() {
	return func() {
		m.Helper()
		if err := move(m, products, texts...); err != nil {
			m.Fatal(err)
		}
	}
}

func product(id, name string) []planrepo.Product { return []planrepo.Product{{ID: id, Name: name}} }

// ids are the products on the machine with their names.
func ids(m *Machine) string {
	m.Helper()
	s, _, err := planrepo.Load(m.C.Root)
	if err != nil {
		m.Fatal(err)
	}
	var all []string
	for _, p := range s.Products {
		all = append(all, p.ID+"="+p.Name)
	}
	slices.Sort(all)
	return strings.Join(all, " ")
}

// TestTwoMachinesMovePages: neither machine saw the move of the other. Both products are there after it, the first
// name of a product counts, and so does the first copy of a page.
func TestTwoMachinesMovePages(t *testing.T) {
	_, a, b := Machines(t)
	before := ids(a)
	b.Command(true, mustMove(b, append(product("one", "B"), product("two", "Two")...), page, "of b\n", "sprints/sprint-same.md", "same\n"))
	a.Quiet(mustMove(a, append(product("one", "A"), product("three", "Three")...), page, "of a\n", "sprints/sprint-same.md", "same\n"))
	said := b.Command(false, nil)
	Contains(t, said, "another machine moved "+page+" first", "agi run plan move --pages --dry-run")
	if strings.Contains(said, "\n") {
		t.Errorf("more than one message: %s", said)
	}
	a.Quiet(nil)
	b.Quiet(nil)
	for _, m := range []*Machine{a, b} {
		if got, want := ids(m), strings.TrimSpace(before+" one=A three=Three two=Two"); got != want {
			t.Errorf("%s has the products %s, want %s", m.M.Name, got, want)
		}
		if got := m.Read(page); got != "of a\n" {
			t.Errorf("%s has the page %q", m.M.Name, got)
		}
		m.Clean()
	}
}

// TestWorkInALostPage: an edit of the copy that lost is kept, for a person to settle.
func TestWorkInALostPage(t *testing.T) {
	_, a, b := Machines(t)
	b.Command(true, mustMove(b, nil, page, "of b\n"))
	b.Command(true, func() { b.Write(page, "of b, edited\n") })
	a.Quiet(mustMove(a, nil, page, "of a\n"))
	b.Command(false, nil)
	Contains(t, b.Read(page), "of a\n", "of b, edited\n", "<<<<<<<")
}

// TestMovePagesStopped: agi is killed at each point of a move. The next sync shares no half page, and a rerun with
// what is missing does the rest.
func TestMovePagesStopped(t *testing.T) {
	for _, point := range []string{"settings", "move", "add pages"} {
		t.Run(point, func(t *testing.T) {
			_, a, b := Machines(t)
			a.M.Use()
			planrepo.SetAt(t, func(at, _ string) error {
				if at == point {
					return errors.New("killed")
				}
				return nil
			})
			if err := move(a, product("one", "One"), page, "text\n"); err == nil {
				t.Fatal("it was not killed")
			}
			planrepo.SetAt(t, func(string, string) error { return nil })
			a.Command(false, nil)
			a.Quiet(func() {
				a.M.Use()
				ctx, leave, err := a.C.Enter(a.Context())
				if err != nil {
					a.Fatal(err)
				}
				defer leave()
				settings, err := a.C.SettingsToChange(ctx)
				if err != nil {
					a.Fatal(err)
				}
				changed, _, err := planrepo.AddProducts(settings, product("one", "One"))
				if err != nil {
					a.Fatal(err)
				}
				unknown, err := a.C.UnknownPages(ctx)
				if err != nil {
					a.Fatal(err)
				}
				pages, known := []planrepo.Moved{planrepo.MovedPage(page, []byte("text\n"))}, []string(nil)
				if unknown[page] {
					pages, known = nil, []string{page}
				} else if point == "add pages" {
					t.Error("git knows the page")
				}
				if _, err := a.C.MovePages(ctx, changed, pages, known); err != nil {
					a.Fatal(err)
				}
			})
			b.Quiet(nil)
			if !strings.Contains(ids(b), "one=One") || b.Read(page) != "text\n" {
				t.Errorf("the other machine has %s", ids(b))
			}
			a.Clean()
			b.Clean()
		})
	}
}

// TestSettingsEditedByHand: only the text that a move wrote is shared, and never an edit in the clone.
func TestSettingsEditedByHand(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(mustMove(a, product("one", "One")))
	a.Write(planrepo.SettingsFile, strings.Replace(a.Read(planrepo.SettingsFile), `"One"`, `"Edited"`, 1))
	Contains(t, a.Command(false, nil), planrepo.SettingsFile)
	b.Quiet(nil)
	if got := ids(b); !strings.Contains(got, "one=One") {
		t.Errorf("shared: %s", got)
	}
	if err := move(a, product("two", "Two")); err == nil || !strings.Contains(err.Error(), "has a change that is not in the plan repo") {
		t.Errorf("err = %v", err)
	}
}

// TestSettingsSavedLate: an editor saves the text of a move again after somebody else changed the file.
func TestSettingsSavedLate(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(mustMove(a, product("one", "One")))
	old := a.Read(planrepo.SettingsFile)
	b.Quiet(mustMove(b, product("two", "Two")))
	a.Quiet(nil)
	a.Write(planrepo.SettingsFile, old)
	Contains(t, a.Command(false, nil), planrepo.SettingsFile)
	b.Quiet(nil)
	if got := ids(b); !strings.Contains(got, "two=Two") {
		t.Errorf("the other product is gone: %s", got)
	}
}
