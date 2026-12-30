// Package move_test tests folders that agi run plan move copies into the plan repo, with two machines.
package move_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

const moved = "plans/11-2026/old"

// folder is a plan as a code repo has it, with other files on top.
func folder(more ...string) planrepo.Moved {
	files := map[string][]byte{"plan.json": []byte("{}\n"), "tickets/T1.json": []byte("{\"id\":1}\n"), "tickets/T1.md": []byte("one\n")}
	for i := 0; i < len(more); i += 2 {
		files[more[i]] = []byte(more[i+1])
	}
	return planrepo.Moved{Dir: moved, Files: files}
}

func move(m *Machine, folders ...planrepo.Moved) error {
	m.Helper()
	_, leave, err := m.C.Enter(m.Context())
	if err != nil {
		m.Fatal(err)
	}
	defer leave()
	why, err := m.C.CheckMove(folders)
	if err := errors.Join(append(why, err)...); err != nil {
		return err
	}
	_, err = m.C.Move(folders)
	return err
}

func mustMove(m *Machine, folders ...planrepo.Moved) func() {
	return func() {
		m.Helper()
		if err := move(m, folders...); err != nil {
			m.Fatal(err)
		}
	}
}

// files are the names of the files of the moved folder on the machine.
func files(m *Machine) string {
	m.Helper()
	var names []string
	for _, pattern := range []string{"*.*", "*/*.*", "*/*/*.*"} {
		found, err := filepath.Glob(filepath.Join(m.Path(moved), pattern))
		if err != nil {
			m.Fatal(err)
		}
		for _, f := range found {
			rel, _ := filepath.Rel(m.Path(moved), f)
			names = append(names, filepath.ToSlash(rel))
		}
	}
	slices.Sort(names)
	return strings.Join(names, " ")
}

func same(t *testing.T, a, b *Machine, want string) {
	t.Helper()
	a.Quiet(nil)
	b.Quiet(nil)
	for _, m := range []*Machine{a, b} {
		if got := files(m); got != want {
			t.Errorf("%s has %s, want %s", m.M.Name, got, want)
		}
		m.Clean()
	}
}

// TestMoveIsOneCommit: all folders of a move arrive on the other machine with one commit.
func TestMoveIsOneCommit(t *testing.T) {
	r, a, b := Machines(t)
	second := folder()
	second.Dir = "plans/12-2026/other"
	a.Quiet(mustMove(a, folder(), second))
	if n := r.A.Git("--git-dir="+r.Remote, "log", "--format=%h", "main", "--", moved, second.Dir); strings.Contains(n, "\n") {
		t.Errorf("more than one commit:\n%s", n)
	}
	same(t, a, b, "plan.json tickets/T1.json tickets/T1.md")
	if b.Read(second.Dir+"/tickets/T1.md") != "one\n" {
		t.Error("the second folder did not arrive")
	}
}

// TestTwoMachinesMoveOnePlan: neither machine saw the copy of the other when it moved.
func TestTwoMachinesMoveOnePlan(t *testing.T) {
	const engine = "engines/11-2026/old/plan.sqlite"
	for _, c := range []struct {
		name  string
		other planrepo.Moved
		yield bool
	}{
		{"the same", folder(), false},
		{"another record", folder("plan.json", "{\"title\":\"b\"}\n"), true},
		{"another body", folder("tickets/T1.md", "two\n"), true},
		{"more files", folder("tickets/T2.json", "{}\n", "progress/events/E1.json", "{}\n"), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, a, b := Machines(t)
			if said := b.Command(true, mustMove(b, c.other)); said != "" { // as if the remote was away
				t.Fatal(said)
			}
			WriteText(t, filepath.Join(b.C.Home, engine), "engine", 0o600)
			a.Quiet(mustMove(a, folder()))
			said := b.Command(false, nil)
			if c.yield {
				Contains(t, said, "another machine moved "+moved+" first", "agi run plan move --dry-run")
			} else if said != "" {
				t.Errorf("it said %q", said)
			}
			if strings.Contains(said, "\n") {
				t.Errorf("more than one message: %s", said)
			}
			if _, err := os.Lstat(filepath.Join(b.C.Home, engine)); errors.Is(err, os.ErrNotExist) != c.yield {
				t.Errorf("the engine: %v", err)
			}
			same(t, a, b, "plan.json tickets/T1.json tickets/T1.md")
			if b.Read(moved+"/plan.json") != "{}\n" || b.Read(moved+"/tickets/T1.md") != "one\n" {
				t.Error("the files are not those of the first machine")
			}
		})
	}
}

// TestLostMoveAfterACrash: the machine whose copy goes is killed at each point of the merge.
func TestLostMoveAfterACrash(t *testing.T) {
	for _, point := range []string{"merge", "next", "removed", "file", "index", "branch"} {
		t.Run(point, func(t *testing.T) {
			_, a, b := Machines(t)
			b.Command(true, mustMove(b, folder("plan.json", "{\"title\":\"b\"}\n", "tickets/T2.json", "{}\n")))
			a.Quiet(mustMove(a, folder()))
			b.Killed(point)
			Contains(t, b.Command(false, nil), "another machine moved")
			same(t, a, b, "plan.json tickets/T1.json tickets/T1.md")
		})
	}
}

// TestWorkInALostMove: work in the copy that lost is never dropped.
func TestWorkInALostMove(t *testing.T) {
	_, a, b := Machines(t)
	b.Command(true, mustMove(b, folder("tickets/T2.json", "{}\n")))
	b.Command(true, func() { b.Write(moved+"/progress/events/E9.json", "{}\n") })
	a.Quiet(mustMove(a, folder()))
	b.Quiet(nil)
	same(t, a, b, "plan.json progress/events/E9.json tickets/T1.json tickets/T1.md tickets/T2.json")
}

// TestWorkDuringALostMerge: somebody works in the copy between the commit of a sync and its merge. The copy stays, with
// the work, and nobody is told that it went.
func TestWorkDuringALostMerge(t *testing.T) {
	for _, c := range []struct{ name, file, text, added string }{
		{"a new event", "progress/events/E9.json", "{}\n", "progress/events/E9.json "},
		{"an edited body", "tickets/T2.md", "two, longer\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, a, b := Machines(t)
			b.Command(true, mustMove(b, folder("tickets/T2.json", "{}\n", "tickets/T2.md", "two\n")))
			a.Quiet(mustMove(a, folder()))
			done := false
			planrepo.SetAt(t, func(point, _ string) error {
				if point == "merge" && !done {
					done = true
					b.Write(moved+"/"+c.file, c.text)
				}
				return nil
			})
			b.Quiet(nil)
			same(t, a, b, "plan.json "+c.added+"tickets/T1.json tickets/T1.md tickets/T2.json tickets/T2.md")
			if got := a.Read(moved + "/" + c.file); got != c.text {
				t.Errorf("the work is %q", got)
			}
		})
	}
}

// TestHeldFileInALostMove: a file that agi holds back is work too.
func TestHeldFileInALostMove(t *testing.T) {
	_, a, b := Machines(t)
	b.Command(true, mustMove(b, folder("tickets/T2.json", "{}\n")))
	b.Write(moved+"/tickets/T2.md", "<<<<<<< a\nx\n=======\ny\n>>>>>>> b\n")
	a.Quiet(mustMove(a, folder()))
	said := b.Command(false, nil)
	Contains(t, said, "tickets/T2.md")
	if strings.Contains(said, "another machine moved") || b.Read(moved+"/tickets/T2.json") != "{}\n" {
		t.Errorf("the copy went: %s", said)
	}
}

// TestMoveStopped: agi is killed between two folders. What is there is whole, and a rerun does the rest.
func TestMoveStopped(t *testing.T) {
	_, a, b := Machines(t)
	second := folder()
	second.Dir = "plans/12-2026/other"
	a.M.Use()
	planrepo.SetAt(t, func(point, file string) error {
		if point == "move" && file == second.Dir {
			return errors.New("killed")
		}
		return nil
	})
	if err := move(a, folder(), second); err == nil {
		t.Fatal("it was not killed")
	}
	planrepo.SetAt(t, func(string, string) error { return nil })
	WriteText(t, filepath.Join(a.C.Home, "move", "0", "plan.json"), "left", 0o600)
	if _, err := os.Lstat(a.Path(second.Dir)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the second folder: %v", err)
	}
	a.Quiet(mustMove(a, second))
	if _, err := os.Lstat(filepath.Join(a.C.Home, "move")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the temporary folder: %v", err)
	}
	same(t, a, b, "plan.json tickets/T1.json tickets/T1.md")
	if b.Read(second.Dir+"/plan.json") != "{}\n" {
		t.Error("the second folder did not arrive")
	}
}

// TestMoveRefuses: a name that would stop the sync of the whole clone does not get into it.
func TestMoveRefuses(t *testing.T) {
	_, a, _ := Machines(t)
	a.M.Use()
	at := func(dir string) planrepo.Moved { m := folder(); m.Dir = dir; return m }
	for _, c := range []struct {
		name string
		m    planrepo.Moved
		want string
	}{
		{"it is there", at("plans/12-2026/shop"), "already"},
		{"another case", at("plans/12-2026/SHOP"), "ignores case"},
		{"no month", at("plans/2026/old"), "<MM-yyyy>"},
		{"a device", at("plans/11-2026/nul"), "device"},
		{"a hidden folder", at("plans/11-2026/.old"), "dot"},
		{"a long name", at("plans/11-2026/" + strings.Repeat("a", 300)), "longer"},
		{"two cases", folder("tickets/t1.json", "{}\n"), "ignores case"},
		{"an unknown file", folder("notes.txt", "x"), "notes.txt"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := move(a, c.m)
			if err == nil {
				t.Fatal("it moved")
			}
			Contains(t, err.Error(), c.want)
		})
	}
	twice := at("plans/11-2026/Old")
	if err := move(a, folder(), twice); err == nil || !strings.Contains(err.Error(), "ignores case") {
		t.Errorf("two folders: %v", err)
	}
	a.Quiet(nil)
	a.Clean()
}
