package dropped_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestSyncNamesDeletedText: a page or a body stays deleted, and a note names a text that nobody else has.
func TestSyncNamesDeletedText(t *testing.T) {
	_, a, b := Machines(t)
	a.Command(true, func() { a.Write(Body, "only here\n") })
	said := a.Command(false, func() { _ = os.Remove(a.Path(Body)) })
	Contains(t, said, Body+" was deleted on this machine", "was never shared")
	_, show, _ := strings.Cut(said, " show ")
	show, _, _ = strings.Cut(show, " still")
	if got := a.Git("show", show); got != "only here" {
		t.Errorf("git show %s: %q", show, got)
	}
	a.Quiet(nil)
	b.Quiet(nil)
	if b.Read(Body) != "" {
		t.Error("the body is still there")
	}
}

// TestSyncNamesDroppedCommits: git keeps what a reset or an amend dropped only for itself, so a note names it.
func TestSyncNamesDroppedCommits(t *testing.T) {
	const dropped = "has a text that was never shared, in commit"
	for name, c := range map[string]struct {
		do   func(a *Machine)
		says bool
	}{
		"reset":          {func(a *Machine) { a.Git("reset", "-q", "--hard", "HEAD~1") }, true},
		"reset and edit": {func(a *Machine) { a.Git("reset", "-q", "--hard", "HEAD~1"); a.Write(Body, Lines+"other\n") }, true},
		"amend without it": {func(a *Machine) {
			a.Git("checkout", "HEAD~1", "--", Body)
			a.Write(Plan+"tickets/T2.json", "{}\n")
			a.Git("add", ".")
			a.Git("commit", "-q", "--amend", "-m", "by hand")
		}, true},
		"amend with more": {func(a *Machine) {
			a.Write(Body, Lines+"only here\nmore\n")
			a.Git("commit", "-q", "-a", "--amend", "-m", "by hand")
		}, false},
		"soft reset": {func(a *Machine) { a.Git("reset", "-q", "--soft", "HEAD~1") }, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := Machines(t)
			a.Command(true, func() { a.Write(Body, Lines+"only here\n") })
			c.do(a)
			said := a.Command(false, nil)
			if !c.says {
				if said != "" {
					t.Error(said)
				}
			} else {
				Contains(t, said, Body+" "+dropped)
				_, show, _ := strings.Cut(said, " show ")
				show, _, _ = strings.Cut(show, " shows")
				Contains(t, a.Git("show", show), "only here")
			}
			a.Quiet(nil)
			b.Quiet(nil)
			a.Clean()
		})
	}
	// What was shared is not lost.
	_, a, b := Machines(t)
	a.Quiet(func() { a.Write(Body, Lines+"shared\n") })
	b.Quiet(func() { b.Write(Body, Lines+"changed\n") })
	a.Quiet(nil)
	a.Git("reset", "-q", "--hard", "HEAD~2")
	a.Quiet(nil)
	Arrived(t, a, b, Lines+"changed\n")
}

// TestSyncKeepsTheRecordOfAKeptBody: somebody deleted the ticket for everyone while its body changed here.
func TestSyncKeepsTheRecordOfAKeptBody(t *testing.T) {
	const record = Plan + "tickets/T1.json"
	for name, c := range map[string]struct{ deleted []string }{
		"both": {[]string{record, Body}}, "the record": {[]string{record}},
	} {
		t.Run(name, func(t *testing.T) {
			r, a, b := Machines(t)
			DeleteForEveryone(r, c.deleted...)
			a.Write(Body, Lines+"mine\n")
			Contains(t, a.Command(false, nil), record+" was deleted in the plan repo")
			a.Quiet(nil)
			Arrived(t, a, b, Lines+"mine\n")
		})
	}
	t.Run("a new body", func(t *testing.T) {
		r, a, b := Machines(t)
		a.Quiet(func() { a.Write(Plan+"tickets/T2.json", "{}\n") })
		b.Quiet(nil)
		DeleteForEveryone(r, Plan+"tickets/T2.json")
		b.Write(Plan+"tickets/T2.md", "mine\n")
		Contains(t, b.Command(false, nil), "tickets/T2.json was deleted in the plan repo")
		a.Quiet(nil)
		if a.Read(Plan+"tickets/T2.json") == "" || a.Read(Plan+"tickets/T2.md") != "mine\n" {
			t.Error("the ticket did not arrive with its body")
		}
	})
}

// TestSyncOfABodyWithoutARecord: an edit of it must not delete it.
func TestSyncOfABodyWithoutARecord(t *testing.T) {
	t.Run("shared", func(t *testing.T) {
		r, a, b := Machines(t)
		DeleteForEveryone(r, Plan+"tickets/T1.json")
		a.Quiet(nil)
		a.Quiet(func() { a.Write(Body, Lines+"mine\n") })
		b.Quiet(nil)
		if a.Read(Body) != Lines+"mine\n" || b.Read(Body) != Lines+"mine\n" {
			t.Errorf("%q and %q", a.Read(Body), b.Read(Body))
		}
	})
	t.Run("a damaged record", func(t *testing.T) {
		r, a, b := Machines(t)
		DeleteForEveryone(r, Plan+"tickets/T1.json")
		a.Quiet(nil)
		a.Write(Plan+"tickets/T1.json", "{")
		a.Git("add", ".")
		a.ByHand()
		Contains(t, a.Command(false, nil), "is not valid JSON", "Repair or delete")
		_ = os.Remove(a.Path(Plan + "tickets/T1.json"))
		a.Write(Body, Lines+"mine\n")
		Contains(t, a.Command(false, nil), "tickets/T1.json was deleted on this machine")
		b.Quiet(nil)
		if a.Read(Body) != Lines+"mine\n" || b.Read(Body) != Lines+"mine\n" {
			t.Errorf("%q and %q", a.Read(Body), b.Read(Body))
		}
	})
	t.Run("another case", func(t *testing.T) {
		_, a, b := Machines(t)
		a.Git("mv", Plan+"tickets/T1.json", Plan+"tickets/moving")
		a.Git("mv", Plan+"tickets/moving", Plan+"tickets/t1.json")
		a.ByHand()
		a.Write(Body, Lines+"mine\n")
		a.Quiet(nil) // the person may name a record so
		b.Quiet(nil)
		if b.Read(Body) != Lines+"mine\n" || b.Read(Plan+"tickets/t1.json") == "" {
			t.Errorf("the body is %q", b.Read(Body))
		}
	})
	t.Run("not shared", func(t *testing.T) {
		_, a, b := Machines(t)
		for _, half := range []string{"{", strings.Repeat(" ", 33<<20)} {
			a.Write(Plan+"tickets/T8.json", half)
			a.Write(Plan+"tickets/T8.md", "eight\n")
			Contains(t, a.Command(false, nil), "tickets/T8.json", "tickets/T8.md describes T8.json, which is not shared yet")
			b.Quiet(nil)
			if b.Read(Plan+"tickets/T8.md") != "" {
				t.Fatal("the body arrived without its record")
			}
		}
		a.Quiet(func() { a.Write(Plan+"tickets/T8.json", "{}\n") })
		b.Quiet(nil)
		if b.Read(Plan+"tickets/T8.md") != "eight\n" {
			t.Error("the body did not arrive")
		}
		// The record is shared, and only its new version is damaged.
		a.Write(Plan+"tickets/T8.json", "{")
		Contains(t, a.Command(false, func() { a.Write(Plan+"tickets/T8.md", "8\n") }), "tickets/T8.json is not valid JSON")
		b.Quiet(nil)
		if b.Read(Plan+"tickets/T8.md") != "8\n" {
			t.Error("the new text did not arrive")
		}
	})
}

// TestSyncAfterAResetThatKeepsTheFiles: git does not know the files then, but they are what the plan repo has.
func TestSyncAfterAResetThatKeepsTheFiles(t *testing.T) {
	r, a, b := Machines(t)
	change := func(text string) {
		Upstream(r, func(git func(args ...string)) {
			r.A.Write("README.md", text)
			r.A.Write("sprints/new.md", text)
			git("add", ".")
			git("commit", "-q", "-m", "by hand")
		})
	}
	change("one\n")
	a.Quiet(nil)
	a.Git("reset", "-q", "HEAD~1")
	a.Command(false, func() { a.Write(Plan+"tickets/T2.json", "{}\n") })
	a.Quiet(nil)
	b.Quiet(nil)
	if b.Read(Plan+"tickets/T2.json") == "" {
		t.Fatal("the new ticket did not arrive")
	}
	_ = os.Remove(a.Path("README.md"))
	change("two\n")
	a.Command(false, nil)
	if got := a.Read("README.md"); got != "two\n" {
		t.Errorf("README.md is %q", got)
	}
	a.Write("README.md", "mine\n")
	change("three\n")
	Contains(t, a.Command(false, nil), "README.md was changed in the plan repo", "Move "+a.Path("README.md")+" out of the clone")
	_ = os.Remove(a.Path("README.md"))
	a.Quiet(nil)
	if a.Read("README.md") != "three\n" || a.Read("sprints/new.md") != "three\n" {
		t.Errorf("%q and %q", a.Read("README.md"), a.Read("sprints/new.md"))
	}
}

// TestSyncNamesTheTextOfADeletedBranch: the plan branch is gone, and with it every commit of this machine.
func TestSyncNamesTheTextOfADeletedBranch(t *testing.T) {
	_, a, _ := Machines(t)
	a.Command(true, func() { a.Write(Body, Lines+"only here\n") })
	a.Git("update-ref", "-d", "HEAD")
	a.Git("read-tree", "--empty")
	_ = os.RemoveAll(a.Path("plans"))
	Contains(t, a.Command(false, nil), Body+" has a text that was never shared")
	a.Quiet(nil)
	if a.Read(Body) != Lines {
		t.Errorf("the body is %q", a.Read(Body))
	}
}

// TestSyncNamesTheDeletedTextOfADroppedCommit: agi was killed before it could bring the plan back, and then the
// commit that deleted it went away too.
func TestSyncNamesTheDeletedTextOfADroppedCommit(t *testing.T) {
	_, a, b := Machines(t)
	a.Write(Body, Lines+"only here\n")
	a.Git("add", ".")
	a.ByHand()
	a.Git("rm", "-r", "-q", Plan)
	a.ByHand()
	planrepo.SetAt(t, func(at, _ string) error {
		if at == "file" {
			return errors.New("killed")
		}
		return nil
	})
	a.M.Use()
	_ = a.C.NewSync(false, TestLimit).Before(t.Context())
	planrepo.SetAt(t, func(string, string) error { return nil })
	a.Git("reset", "-q", "--hard", "HEAD~2")
	Contains(t, a.Command(false, nil), Body+" has a text that was never shared")
	Arrived(t, a, b, Lines)
}

// TestSyncNamesTheTextOfAKilledCommit: agi committed it and was killed, and the person dropped the commit.
func TestSyncNamesTheTextOfAKilledCommit(t *testing.T) {
	t.Run("committed", func(t *testing.T) {
		_, a, _ := Machines(t)
		a.Write(Body, Lines+"only here\n")
		a.Killed("committed")
		a.Git("reset", "-q", "--hard", "HEAD~1")
		Contains(t, a.Command(false, nil), Body+" has a text that was never shared")
	})
	t.Run("gone", func(t *testing.T) {
		_, a, b := Machines(t)
		a.Write(Body, Lines+"only here\n")
		a.Git("add", ".")
		_ = os.RemoveAll(a.Path(Plan))
		a.Killed("gone")
		a.Git("reset", "-q", "--hard", "HEAD~2")
		Contains(t, a.Command(false, nil), Body+" has a text that was never shared")
		Arrived(t, a, b, Lines)
	})
}

// TestSyncKeepsWhatIsStaged: agi does not commit these files, and a change of somebody else comes in.
func TestSyncKeepsWhatIsStaged(t *testing.T) {
	_, a, b := Machines(t)
	const page = "sprints/new.md"
	a.Write("notes.txt", "a note\n")
	a.Write(Plan+"tickets/T9.md", "no record\n")
	a.Write(page, "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	a.Git("add", ".")
	b.Quiet(func() { b.Write(Body, Lines+"more\n") })
	a.Command(false, nil)
	if got := a.Git("diff", "--cached", "--name-only"); a.Read(Body) != Lines+"more\n" || got != "notes.txt\n"+Plan+"tickets/T9.md\n"+page {
		t.Fatalf("staged: %q", got)
	}
	_ = os.Remove(a.Path("notes.txt"))
	_ = os.Remove(a.Path(Plan + "tickets/T9.md"))
	a.Write(page, "settled\n")
	Contains(t, a.Command(false, nil), "notes.txt was deleted on this machine", "tickets/T9.md was deleted on this machine")
	a.Quiet(nil)
	b.Quiet(nil)
	a.Clean()
	if b.Read(page) != "settled\n" {
		t.Errorf("the page is %q", b.Read(page))
	}
}

// TestSyncOfALargeFileInTheWay: it came after agi was killed, so agi notices it only when it writes.
func TestSyncOfALargeFileInTheWay(t *testing.T) {
	_, a, b := Machines(t)
	b.Quiet(func() { b.Write(Body, Lines+"more\n") })
	a.Killed("next")
	a.Write(Body, strings.Repeat("a long line\n", 1_000_000))
	Contains(t, a.Command(false, nil), a.Path(Body)+" is larger than 10 MiB", "move it out of the clone")
	_ = os.Remove(a.Path(Body))
	a.Quiet(nil)
	Arrived(t, a, b, Lines+"more\n")
}

// TestSyncKeepsTheNotesOfAnother: a second agi wrote down what it had to say, and was killed.
func TestSyncKeepsTheNotesOfAnother(t *testing.T) {
	_, a, _ := Machines(t)
	a.M.Use()
	first := a.C.NewSync(false, TestLimit)
	if err := first.Before(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.Write(Body, Lines+"only here\n")
	a.Killed("committed")
	a.Git("reset", "-q", "--hard", "HEAD~1")
	a.Killed("merge")
	said := strings.Join(first.Notes(), "\n") + a.Command(false, nil)
	Contains(t, said, Body+" has a text that was never shared")
	a.Quiet(nil)
}

// TestKeepNotes: a sync whose notes nobody reads leaves them for the next command, which says them once.
func TestKeepNotes(t *testing.T) {
	r, a, _ := Machines(t)
	DeleteForEveryone(r, Plan+"tickets/T1.json")
	a.Write(Plan+"tickets/T1.json", `{"state": "done"}`)
	a.M.Use()
	s := a.C.NewSync(true, TestLimit)
	if err := s.Before(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.KeepNotes(); err != nil {
			t.Fatal(err)
		}
	}
	const note = "tickets/T1.json was deleted on one side and changed on the other"
	if said := a.Command(false, nil); strings.Count(said, note) != 1 {
		t.Errorf("the next command says %q", said)
	}
	a.Quiet(nil)
}

// TestSyncKeepsTheBodyOfAKeptRecord: somebody deleted the ticket for everyone while its record changed here.
func TestSyncKeepsTheBodyOfAKeptRecord(t *testing.T) {
	r, a, b := Machines(t)
	DeleteForEveryone(r, Plan+"tickets/T1.json", Body)
	a.Write(Plan+"tickets/T1.json", `{"state": "done"}`)
	Contains(t, a.Command(false, nil), Body+" was deleted in the plan repo", "agi kept both")
	Arrived(t, a, b, Lines)
}

// TestSyncOfADroppedLargeFile: agi refused the commit, and the person undid it.
func TestSyncOfADroppedLargeFile(t *testing.T) {
	for name, undo := range map[string]func(a *Machine){
		"reset": func(a *Machine) { a.Git("reset", "-q", "--hard", "HEAD~1") },
		"amend": func(a *Machine) {
			a.Git("rm", "-q", "--cached", Plan+"tickets/T7.json")
			a.Git("commit", "-q", "--amend", "--allow-empty", "-m", "by hand")
			_ = os.Remove(a.Path(Plan + "tickets/T7.json"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := Machines(t)
			a.Write(Plan+"tickets/T7.json", strings.Repeat(" ", 12<<20)+"{}")
			a.Git("add", ".")
			a.ByHand()
			Contains(t, a.Command(false, nil), "larger than 10 MiB")
			undo(a)
			Contains(t, a.Command(false, nil), "tickets/T7.json has a text that was never shared")
			a.Quiet(func() { a.Write(Body, Lines+"mine\n") })
			Arrived(t, a, b, Lines+"mine\n")
		})
	}
}

// TestSyncAfterAPullByHand: the deletions that came with it were not made here.
func TestSyncAfterAPullByHand(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() { _ = os.Remove(a.Path(Body)); _ = os.Remove(a.Path("sprints/roadmap.md")) })
	b.Write(Plan+"tickets/T2.json", "{}\n")
	b.Git("add", ".")
	b.Git("commit", "-q", "-m", "by hand")
	b.Online("fetch", "-q", "origin")
	b.Git("merge", "-q", "--no-edit", "refs/remotes/origin/main")
	b.Quiet(nil)
}

// TestSyncAfterAResetToBeforeTheSettings: the branch has no plan-repo.json, and files are there already.
func TestSyncAfterAResetToBeforeTheSettings(t *testing.T) {
	_, a, b := Machines(t)
	a.Git("reset", "-q", "--hard", "HEAD~2")
	a.Write(Plan+"tickets/T1.json", "{}\n")
	a.Write(Body, Lines+"mine\n")
	a.Write(Plan+"tickets/T2.json", "{}\n")
	Contains(t, a.Command(false, nil), Body+" was changed on this machine and in the plan repo")
	a.Write(Body, Lines+"mine\n")
	a.Quiet(nil)
	Arrived(t, a, b, Lines+"mine\n")
	if b.Read(Plan+"tickets/T2.json") == "" {
		t.Error("the new ticket did not arrive")
	}
}

// TestSyncNamesAFileInTheWayOfARebase: agi asks for a rebase, which git does not start while a file is in its way.
func TestSyncNamesAFileInTheWayOfARebase(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() { a.Write(Plan+"plan.json", `{"title": "theirs"}`) })
	b.Write("README.md", "read me\n")
	a.Write("README.md", "read me\n")
	a.Git("add", "README.md")
	a.ByHand()
	a.Quiet(nil)
	b.Write(Plan+"plan.json", `{"title": "ours"}`)
	Contains(t, b.Command(false, nil), "Move "+b.Path("README.md")+" out of the clone")
	_ = os.Remove(b.Path("README.md"))
	Contains(t, b.Command(false, nil), "git rebase --autostash origin/main")
	if _, err := b.C.Git(t.Context(), "rebase", "--autostash", "origin/main"); err == nil || strings.Contains(err.Error(), "untracked") {
		t.Errorf("the rebase did not come to the conflict: %v", err)
	}
}

// TestSyncNamesWhatWasStagedMeanwhile: agi was killed while a new version came in, and the person went on.
func TestSyncNamesWhatWasStagedMeanwhile(t *testing.T) {
	for _, point := range []string{"next", "index", "branch"} {
		for _, deleted := range []bool{false, true} {
			t.Run(fmt.Sprint(point, deleted), func(t *testing.T) {
				r, a, b := Machines(t)
				b.Quiet(nil)
				if deleted {
					DeleteForEveryone(r, Body)
				} else {
					a.Quiet(func() { a.Write(Body, Lines+"theirs\n") })
				}
				b.Killed(point)
				b.Write(Body, "mine\n")
				b.Git("add", Body)
				_ = os.Remove(b.Path(Body))
				Contains(t, b.Command(false, nil), Body+" has a new version from the plan repo", "cat-file -p ")
				b.Quiet(nil)
			})
		}
	}
}

// TestSyncLeavesADeletedBodyDeleted: the record stays, so the body was meant, also when the record changed here.
func TestSyncLeavesADeletedBodyDeleted(t *testing.T) {
	r, a, b := Machines(t)
	b.Quiet(nil)
	DeleteForEveryone(r, Body)
	b.Write(Plan+"tickets/T1.json", `{"state": "done"}`)
	b.Quiet(nil)
	a.Quiet(nil)
	for _, m := range []*Machine{a, b} {
		if got := m.Read(Body); got != "" {
			t.Errorf("%s: the body is back: %q", m.M.Name, got)
		}
	}
}

// TestSyncNamesADroppedTextThatItDoesNotShare: it is still on the disk, but nothing would name it once it is gone.
func TestSyncNamesADroppedTextThatItDoesNotShare(t *testing.T) {
	const page, record = "sprints/new.md", Plan + "tickets/T7"
	t.Run("page", func(t *testing.T) {
		_, a, _ := Machines(t)
		a.Write(page, "a page\n")
		a.Git("add", page)
		a.ByHand()
		_ = a.Command(true, nil)
		a.Git("reset", "-q", "HEAD~1")
		Contains(t, a.Command(true, nil), page+" has a text that was never shared", page+" is a new page")
	})
	t.Run("body", func(t *testing.T) {
		_, a, _ := Machines(t)
		_ = a.Command(true, func() { a.Write(record+".json", "{}"); a.Write(record+".md", "a body\n") })
		a.Git("reset", "-q", "HEAD~1")
		_ = os.Remove(a.Path(record + ".json"))
		Contains(t, a.Command(true, nil), record+".md has a text that was never shared", record+".json has a text that was never shared")
	})
	t.Run("shared again", func(t *testing.T) {
		_, a, _ := Machines(t)
		_ = a.Command(true, func() { a.Write(record+".json", "{}"); a.Write(record+".md", "a body\n") })
		a.Git("reset", "-q", "HEAD~1")
		if said := a.Command(true, nil); strings.Contains(said, "never shared") {
			t.Error(said)
		}
	})
}

// TestSyncOfABinaryFileThatBothChanged: git does not merge these, and agi showed only that it had failed.
func TestSyncOfABinaryFileThatBothChanged(t *testing.T) {
	_, a, b := Machines(t)
	for i, m := range []*Machine{a, b} {
		m.Write("logo.png", fmt.Sprint("\x00", i))
		m.Git("add", "logo.png")
		m.ByHand()
	}
	a.Quiet(nil)
	Contains(t, b.Command(false, nil), "logo.png was changed on this machine and in the plan repo", "git rebase")
}

// TestSyncNamesADroppedTextOnceItsFileIsGone: it was in the file when agi looked, but agi could not commit it.
func TestSyncNamesADroppedTextOnceItsFileIsGone(t *testing.T) {
	refuse := func(t *testing.T, a *Machine) string {
		planrepo.OnlySteps(t)
		planrepo.BeforeCommit(1, "no", func(context.Context, *planrepo.Clone, []planrepo.CommitFile) error { return errors.New("refused") })
		said := a.Command(false, nil)
		Contains(t, said, "refused")
		planrepo.OnlySteps(t)
		return said
	}
	for name, stop := range map[string]func(t *testing.T, a *Machine) string{
		"refused": refuse,
		"killed":  func(_ *testing.T, a *Machine) string { a.Killed("named"); return "" },
		"a record is gone": func(t *testing.T, a *Machine) string {
			_ = os.Remove(a.Path(Plan + "plan.json"))
			return refuse(t, a)
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, _ := Machines(t)
			_ = a.Command(true, func() { a.Write(Body, Lines+"precious\n") })
			a.Git("reset", "-q", "HEAD~1")
			said := stop(t, a)
			_ = os.Remove(a.Path(Body))
			Contains(t, said+a.Command(false, nil), Body+" has a text that was never shared")
		})
	}
	t.Run("committed again", func(t *testing.T) {
		_, a, b := Machines(t)
		_ = a.Command(true, func() { a.Write(Body, Lines+"precious\n") })
		a.Git("reset", "-q", "HEAD~1")
		a.Quiet(nil)
		Arrived(t, a, b, Lines+"precious\n")
	})
}

// TestSyncOfAFileThatLeftTheIndex: git names it twice then, as deleted and as untracked.
func TestSyncOfAFileThatLeftTheIndex(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		for _, args := range [][]string{{"rm", "-q", "-f"}, {"rm", "-q", "--cached"}} {
			t.Run(fmt.Sprint(conflict, args), func(t *testing.T) {
				_, a, b := Machines(t)
				if conflict {
					Both(a, b, Body, "yours\n", "mine\n")
					Contains(t, b.Command(false, nil), Body)
				}
				b.Git(append(args, Body)...)
				b.Write(Body, Lines+"new\n")
				b.Quiet(nil)
				Arrived(t, b, a, Lines+"new\n")
			})
		}
	}
}

// TestSyncNamesADroppedTextWhenAnotherFileIsCommitted: agi holds its file back, and commits something else.
func TestSyncNamesADroppedTextWhenAnotherFileIsCommitted(t *testing.T) {
	t.Run("damaged meanwhile", func(t *testing.T) {
		_, a, _ := Machines(t)
		_ = a.Command(true, func() { a.Write(Body, Lines+"precious\n") })
		a.Git("reset", "-q", "HEAD~1")
		a.Write(Plan+"tickets/T5.json", "{}")
		planrepo.SetAt(t, func(at, _ string) error {
			if at == "named" {
				a.Write(Body, Lines+"precious\n\x00")
			}
			return nil
		})
		said := a.Command(true, nil)
		planrepo.SetAt(t, func(string, string) error { return nil })
		_ = os.Remove(a.Path(Body))
		Contains(t, said+a.Command(true, nil), Body+" has a text that was never shared")
	})
	t.Run("cherry-pick", func(t *testing.T) {
		_, a, _ := Machines(t)
		fence := func(line string) string { return "```\n" + line + "\n```\n" }
		a.Quiet(func() { a.Write(Body, fence("old")) })
		_ = a.Command(true, func() { a.Write(Body, fence("precious")) })
		dropped := strings.TrimSpace(a.Git("rev-parse", "HEAD"))
		a.Git("reset", "-q", "--hard", "HEAD~1")
		a.Write(Body, fence("other"))
		a.Git("add", Body)
		a.ByHand()
		if _, err := a.C.Git(t.Context(), "cherry-pick", "-n", dropped); err == nil {
			t.Fatal("no conflict")
		}
		said := a.Command(true, func() { a.Write(Plan+"tickets/T5.json", "{}") })
		a.Git("reset", "-q", "--hard")
		Contains(t, said+a.Command(true, nil), Body+" has a text that was never shared")
	})
}
