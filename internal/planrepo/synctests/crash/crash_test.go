package crash_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestSyncAfterACrash stops a sync at each point, as a kill would. Meanwhile a body is edited and the remote
// moves on. The next command loses nothing and leaves no trace.
func TestSyncAfterACrash(t *testing.T) {
	crash := errors.New("crash")
	for _, c := range []struct {
		point, file string
		conflict    bool
	}{
		{"committed", "", false}, {"merge", "", false}, {"next", "", false}, {"file", Body, false},
		{"file", Plan + "tickets/T2.json", false}, {"removed", "", false}, {"index", "", false}, {"branch", "", false}, {"branch", "", true},
	} {
		t.Run(c.point+filepath.Base(c.file), func(t *testing.T) {
			_, a, b := Machines(t)
			a.Write(Plan+"tickets/T2.json", "{}\n")
			ours := Swap("six", "six b")
			if c.conflict {
				ours = Swap("two", "two b")
			}
			Both(a, b, Body, Swap("two", "two a"), ours)
			b.Write(Plan+"progress/events/E1.json", "{}\n")
			stopped := false
			planrepo.SetAt(t, func(point, file string) error {
				if stopped || point != c.point || c.file != "" && file != c.file {
					return nil
				}
				stopped = true
				return crash
			})
			b.M.Use()
			if err := b.C.NewSync(false, TestLimit).Before(t.Context()); !errors.Is(err, crash) {
				t.Fatalf("no crash: %v", err)
			}
			text := b.Read(Body) // whole, and either old or new
			if !c.conflict && text != ours && !strings.Contains(text, "two a") {
				t.Errorf("half a file: %q", text)
			}
			b.Write(Body, text+"later\n")
			a.Quiet(func() { a.Write(Plan+"tickets/T3.json", "{}\n"); a.Write(Body, a.Read(Body)[len("one\n"):]) })
			said := b.Command(false, nil)
			got := b.Read(Body)
			Contains(t, got, "later\n", "two a\n", " b\n")
			if c.conflict {
				Contains(t, said, Body)
				return
			}
			if said != "" || strings.Contains(got, "one\n") {
				t.Errorf("%s\n%s", said, got)
			}
			a.Quiet(nil)
			if a.Read(Body) != got || a.Read(Plan+"progress/events/E1.json") == "" || b.Read(Plan+"tickets/T3.json") == "" {
				t.Errorf("the machines differ:\n%s\n%s", a.Read(Body), got)
			}
			b.Clean()
		})
	}
}

// TestSyncStoppedWhileItRestores: a crash at any moment, and then a change of the same body from elsewhere.
func TestSyncStoppedWhileItRestores(t *testing.T) {
	for _, stop := range []struct {
		point string
		times int
	}{{"gone", 0}, {"next", 0}, {"removed", 0}, {"file", 0}, {"file", 1}, {"file", 2}, {"index", 0}, {"branch", 0}} {
		for _, byHand := range []bool{false, true} {
			if byHand && stop.point == "gone" {
				continue
			}
			t.Run(fmt.Sprintf("%s %d, commit %v", stop.point, stop.times, byHand), func(t *testing.T) {
				_, a, b := Machines(t)
				Unpushed(a)
				if byHand {
					a.Git("rm", "-q", "-r", Plan)
					a.ByHand()
				} else if err := os.RemoveAll(a.Path(Plan)); err != nil {
					t.Fatal(err)
				}
				n := 0
				planrepo.SetAt(t, func(point, _ string) error {
					if point == stop.point {
						if n++; n > stop.times {
							return errors.New("killed")
						}
					}
					return nil
				})
				Contains(t, a.Command(false, nil), "killed")
				planrepo.SetAt(t, func(string, string) error { return nil })
				b.Quiet(func() { b.Write(Body, strings.Replace(Lines, "seven", "SEVEN", 1)) })
				if said := a.Command(false, nil); said != "" && !strings.Contains(said, BroughtBack) || strings.Contains(said, "\n") {
					t.Errorf("the next command said %q", said)
				}
				Arrived(t, a, b, strings.Replace(strings.Replace(Lines, "one", "ONE", 1), "seven", "SEVEN", 1))
				if b.Read(Plan+"tickets/T9.md") != "nine\n" {
					t.Error("the new body is gone")
				}
			})
		}
	}
}

// TestSyncWhileAnEditorWrites changes a body at each point of a sync that brings in a change of it.
func TestSyncWhileAnEditorWrites(t *testing.T) {
	_, a, b := Machines(t)
	for i, point := range []string{"merge", "next", "file"} {
		const line = "one\n"
		mark := string(rune('A' + i))
		a.Quiet(func() { a.Write(Body, mark+a.Read(Body)) })
		done := false
		planrepo.SetAt(t, func(at, _ string) error {
			if at == point && !done {
				done = true
				b.Write(Body, b.Read(Body)+line)
			}
			return nil
		})
		b.Quiet(nil)
		b.Quiet(nil)
		if got := b.Read(Body); !done || !strings.HasPrefix(got, mark) || strings.Count(got, line) != i+2 {
			t.Errorf("%s: %q", point, got)
		}
		a.Quiet(nil)
		if a.Read(Body) != b.Read(Body) {
			t.Errorf("%s: the edit did not arrive", point)
		}
	}
	b.Clean()
}

// TestSyncAfterACommitInAHalfRestore: agi was killed after it wrote some of the files, and a person commits them.
func TestSyncAfterACommitInAHalfRestore(t *testing.T) {
	for files := range 4 {
		t.Run(fmt.Sprint(files), func(t *testing.T) {
			_, a, b := Machines(t)
			a.Git("rm", "-r", "-q", "-f", "plans")
			left := files
			planrepo.SetAt(t, func(at, _ string) error {
				if at == "file" {
					if left--; left < 0 {
						return errors.New("killed")
					}
				}
				return nil
			})
			a.M.Use()
			_ = a.C.NewSync(false, TestLimit).Before(t.Context())
			planrepo.SetAt(t, func(string, string) error { return nil })
			a.Git("add", ".")
			a.Git("commit", "-q", "--allow-empty", "-m", "by hand")
			a.Command(false, nil)
			Arrived(t, a, b, Lines)
		})
	}
}

// TestSyncThingsInTheWay: agi finds out before it starts to write, so it can go on with everything else later.
func TestSyncThingsInTheWay(t *testing.T) {
	_, a, b := Machines(t)
	b.Write("sprints/shop", "mine")
	a.Write("sprints/shop/one.md", "one")
	a.Git("add", "sprints")
	a.Quiet(nil)
	event := func() { b.Write(Plan+"progress/events/E1.json", "{}\n") }
	Contains(t, b.Command(false, event), "sprints/shop/one.md is new in the plan repo", b.Path("sprints/shop"))
	if b.Read("sprints/shop") != "mine" || b.Git("for-each-ref", "refs/agi/next") != "" || b.Git("status", "--porcelain") != "?? sprints/shop" {
		t.Error("agi began to write")
	}
	if err := os.Remove(b.Path("sprints/shop")); err != nil {
		t.Fatal(err)
	}
	b.Quiet(nil)
	b.Clean()

	// A file becomes a folder and back, each time with a crash after the removal and before the branch moves.
	crash := errors.New("crash")
	for i, point := range []string{"removed", "branch"} {
		for _, step := range []struct{ gone, new string }{{"sprints/shop/one.md", "sprints/shop"}, {"sprints/shop", "sprints/shop/one.md"}} {
			a.Git("rm", "-q", step.gone)
			a.Write(step.new, "text")
			a.Git("add", "sprints")
			a.Command(false, nil)
			b.M.Use()
			planrepo.SetAt(t, func(at, _ string) error {
				if at == point {
					return crash
				}
				return nil
			})
			if err := b.C.NewSync(false, TestLimit).Before(t.Context()); !errors.Is(err, crash) {
				t.Fatalf("%d: %v", i, err)
			}
			planrepo.SetAt(t, func(string, string) error { return nil })
			b.Quiet(nil)
			b.Clean()
			if b.Read(step.new) != "text" {
				t.Errorf("%s: %s did not arrive", point, step.new)
			}
		}
	}
	b.Write("sprints/shop/draft.md", "mine")
	a.Git("rm", "-q", "sprints/shop/one.md")
	a.Write("sprints/shop", "text")
	a.Git("add", "sprints")
	a.Command(false, nil)
	Contains(t, b.Command(false, nil), "sprints/shop is new in the plan repo", b.Path("sprints/shop/draft.md"))
	if b.Read("sprints/shop/one.md") != "text" || b.Read("sprints/shop/draft.md") != "mine" {
		t.Error("a page is gone")
	}
}
