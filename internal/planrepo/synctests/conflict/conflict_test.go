package conflict_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

func TestSyncConflict(t *testing.T) {
	for name, ours := range map[string]string{
		Body: Swap("two", "two b"),
		// A page never merges, also when the lines are far apart.
		"sprints/roadmap.md": Swap("six", "six b"),
	} {
		t.Run(filepath.Base(name), func(t *testing.T) {
			_, a, b := Machines(t)
			theirs := Swap("two", "two a")
			Both(a, b, name, theirs, ours)
			event := func(id string) func() { return func() { b.Write(Plan+"progress/events/"+id+".json", "{}\n") } }
			Contains(t, b.Command(false, event("E1")), name+" was changed on this machine and in the plan repo", b.Path(name))
			mixed := b.Read(name)
			Contains(t, mixed, "<<<<<<< this machine ", ">>>>>>> plan repo ", "two a\n")
			if strings.Count(ours, " b\n") != strings.Count(mixed, " b\n") {
				t.Errorf("the text of this machine is lost:\n%s", mixed)
			}
			// Later commands say it again, leave the file alone and share everything else.
			Contains(t, b.Command(false, event("E2")), name)
			a.Quiet(nil)
			if b.Read(name) != mixed || a.Read(name) != theirs || a.Read(Plan+"progress/events/E1.json") == "" || a.Read(Plan+"progress/events/E2.json") == "" {
				t.Errorf("after two commands:\n%s\non the other machine:\n%s", b.Read(name), a.Read(name))
			}
			// The file changes there again: it is not written over, and the settled text wins no line back.
			a.Quiet(func() { a.Write(name, theirs+"more\n") })
			Contains(t, b.Command(false, event("E3")), name, "Settle that first")
			if b.Read(name) != mixed {
				t.Error("the file with the conflict was overwritten")
			}
			b.Write(name, strings.Replace(theirs, "six", "six b", 1))
			said := b.Command(false, nil)
			if name == Body {
				if said != "" {
					t.Error(said)
				}
				a.Quiet(nil)
				if want := strings.Replace(theirs, "six", "six b", 1) + "more\n"; a.Read(name) != want || b.Read(name) != want {
					t.Errorf("settled: %q and %q", a.Read(name), b.Read(name))
				}
				b.Clean()
			} else {
				Contains(t, said, name) // both changed the page again, so a person decides again
			}
		})
	}
}

// TestSyncConflictInFence: markers in a code fence may be an example, but those of agi never are, whatever a
// person did to the file with git.
func TestSyncConflictInFence(t *testing.T) {
	text := "text\n```\ncode\n```\n"
	for name, do := range map[string]func(b *Machine){
		"nothing":   func(*Machine) {},
		"add":       func(b *Machine) { b.Git("add", ".") },
		"reset":     func(b *Machine) { b.Git("reset", "-q") },
		"commit -a": func(b *Machine) { b.Git("commit", "-q", "-a", "--allow-empty", "-m", "by hand") },
		"clone lost its refs": func(b *Machine) {
			for _, ref := range strings.Fields(b.Git("for-each-ref", "--format=%(refname)", "refs/agi/open")) {
				b.Git("update-ref", "-d", ref)
			}
		},
	} {
		for _, file := range []string{Body, "sprints/roadmap.md"} {
			t.Run(name+" "+filepath.Base(file), func(t *testing.T) {
				_, a, b := Machines(t)
				a.Quiet(func() { a.Write(file, text) })
				b.Quiet(nil)
				theirs := strings.Replace(text, "code", "code a", 1)
				Both(a, b, file, theirs, strings.Replace(text, "code", "code b", 1))
				for range 2 {
					Contains(t, b.Command(false, nil), file)
					do(b)
				}
				a.Quiet(func() { a.Write(Plan+"tickets/T2.json", "{}\n") })
				Contains(t, b.Command(false, nil), file) // also after a later merge
				a.Quiet(nil)
				if a.Read(file) != theirs {
					t.Errorf("the other machine got %q", a.Read(file))
				}
				b.Write(file, strings.Replace(text, "code", "code c", 1))
				b.Quiet(nil)
				b.Clean()
				// The same lines as an example, without a conflict.
				b.Quiet(func() { b.Write(file, "```\n<<<<<<< this machine\na\n=======\nb\n>>>>>>> plan repo\n```\n") })
				b.Clean()
			})
		}
	}
	// A conflict of git itself is one as long as git says so.
	t.Run("merge of a person", func(t *testing.T) {
		_, a, _ := Machines(t)
		a.Quiet(func() { a.Write(Body, text) })
		a.Write(Body, strings.Replace(text, "code", "code a", 1))
		stash := a.Git("stash", "create")
		a.Write(Body, strings.Replace(text, "code", "code b", 1))
		a.Quiet(nil)
		_, _ = a.C.Git(t.Context(), "stash", "apply", stash)
		for range 2 {
			Contains(t, a.Command(false, nil), Body)
			Contains(t, a.Git("ls-files", "-u"), Body)
		}
	})
}

func TestSyncMergesBodies(t *testing.T) {
	_, a, b := Machines(t)
	Both(a, b, Body, Swap("two", "two a"), Swap("six", "six b"))
	b.Quiet(nil)
	a.Quiet(nil)
	for _, m := range []*Machine{a, b} {
		Contains(t, m.Read(Body), "two a", "six b")
		m.Clean()
	}
	// Deleted on one side and changed on the other: the text stays.
	Both(a, b, Body, "", Swap("one", "one b"))
	if err := os.Remove(a.Path(Body)); err != nil {
		t.Fatal(err)
	}
	Contains(t, a.Command(false, nil), Body+" was deleted on this machine, and agi deletes it for everyone")
	Contains(t, b.Command(false, nil), Body, "agi kept the changed file")
	a.Quiet(nil)
	Contains(t, a.Read(Body), "one b")
}

// TestSyncDeletesARestoredConflict: nobody else has the body, so the commit of the restore does not have it either.
func TestSyncDeletesARestoredConflict(t *testing.T) {
	_, a, b := Machines(t)
	const ticket = Plan + "tickets/T2"
	a.Write(ticket+".json", "{}\n")
	a.Write(ticket+".md", "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	a.Git("add", ".")
	a.ByHand()
	a.Git("rm", "-r", "-q", "-f", Plan)
	Contains(t, a.Command(false, nil), BroughtBack, "Edit "+a.Path(ticket+".md"))
	Contains(t, a.Command(false, nil), "Edit "+a.Path(ticket+".md"))
	_ = os.Remove(a.Path(ticket + ".md"))
	a.Command(false, nil)
	a.Quiet(nil)
	b.Quiet(nil)
	if a.Read(ticket+".md") != "" || b.Read(ticket+".json") == "" {
		t.Error("the body came back, or the ticket is gone")
	}
}

// TestSyncNamesAConflictDroppedForAMergedText: only a merge commit of the plan repo has the text.
func TestSyncNamesAConflictDroppedForAMergedText(t *testing.T) {
	r, _, b := Machines(t)
	Upstream(r, func(git func(args ...string)) {
		git("checkout", "-q", "-b", "side")
		r.A.Write(Body, strings.Replace(Lines, "one", "one a", 1))
		git("commit", "-q", "-a", "-m", "by hand")
		git("checkout", "-q", "-")
		r.A.Write(Body, strings.Replace(Lines, "seven", "seven a", 1))
		git("commit", "-q", "-a", "-m", "by hand")
		git("merge", "-q", "--no-edit", "side")
	})
	b.Write(Body, "mine\n")
	Contains(t, b.Command(false, nil), Body)
	b.Git("checkout", "HEAD", "--", Body)
	Contains(t, b.Command(false, nil), Body+" had a conflict")
	b.Quiet(nil)
}

// TestSyncKeepsTheRecordOfAConflict: somebody deleted the ticket while its body had a conflict here.
func TestSyncKeepsTheRecordOfAConflict(t *testing.T) {
	r, a, b := Machines(t)
	Both(a, b, Body, "yours\n", "mine\n")
	Contains(t, b.Command(false, nil), Body)
	DeleteForEveryone(r, Plan+"tickets/T1.json")
	Contains(t, b.Command(false, nil), "tickets/T1.json was deleted in the plan repo", "Settle that first")
	b.Write(Body, "ours\n")
	Contains(t, b.Command(false, nil), "agi kept both")
	Arrived(t, b, a, "ours\n")
}

// TestSyncNamesADroppedConflict: the text of this machine was only in the file with the markers.
func TestSyncNamesADroppedConflict(t *testing.T) {
	for name, do := range map[string]func(b *Machine){
		"reset":           func(b *Machine) { b.Git("reset", "-q", "--hard") },
		"reset to before": func(b *Machine) { b.Git("reset", "-q", "--hard", "HEAD~1") },
		"reset and edit": func(b *Machine) {
			b.Git("reset", "-q", "--hard", "HEAD~1")
			b.Write(Body, b.Read(Body)+"more\n")
		},
		"checkout":         func(b *Machine) { b.Git("checkout", "-q", "HEAD", "--", Body) },
		"the body deleted": func(b *Machine) { _ = os.Remove(b.Path(Body)) },
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := Machines(t)
			Both(a, b, Body, strings.Replace(Lines, "two", "yours", 1), strings.Replace(Lines, "two", "mine", 1))
			Contains(t, b.Command(false, nil), Body)
			do(b)
			said := b.Command(false, nil)
			Contains(t, said, Body+" had a conflict")
			_, id, _ := strings.Cut(said, " cat-file -p ")
			id, _, _ = strings.Cut(id, " ")
			Contains(t, b.Git("cat-file", "-p", id), "mine", "yours")
			b.Quiet(nil)
			b.Clean()
		})
	}
	t.Run("a new body", func(t *testing.T) {
		_, a, b := Machines(t)
		const other = Plan + "tickets/T2"
		a.Write(other+".json", "{}\n")
		b.Write(other+".json", "{}\n")
		Both(a, b, other+".md", "yours\n", "mine\n")
		Contains(t, b.Command(false, nil), other+".md")
		_ = os.RemoveAll(b.Path(Plan))
		Contains(t, b.Command(false, nil), BroughtBack)
		_ = os.Remove(b.Path(other + ".md"))
		Contains(t, b.Command(false, nil), " had a conflict")
		b.Quiet(nil)
	})
}

// TestSyncSettlesAConflictThatNoCommitHas: agi said that the text of this machine was gone, after it was settled.
func TestSyncSettlesAConflictThatNoCommitHas(t *testing.T) {
	_, a, _ := Machines(t)
	const name = Plan + "tickets/T7"
	a.Write(name+".json", "{}")
	a.Write(name+".md", "mine\n<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	a.Git("add", ".")
	a.ByHand()
	a.Git("rm", "-r", "-q", "-f", Plan)
	Contains(t, a.Command(false, nil), BroughtBack, "Edit "+a.Path(name+".md"))
	a.Write(name+".md", "settled\n")
	a.Quiet(nil)
}

// TestSyncNamesAConflictThatAnotherReplaced: the person deleted the plan with an open conflict, and then a newer
// text that has one too.
func TestSyncNamesAConflictThatAnotherReplaced(t *testing.T) {
	_, a, b := Machines(t)
	Both(a, b, Body, "yours\n", "mine\n")
	Contains(t, b.Command(false, nil), Body)
	b.Git("rm", "-r", "-q", "-f", Plan)
	b.ByHand()
	b.Write(Plan+"tickets/T1.json", "{}\n")
	b.Write(Body, "another\n<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	b.Git("add", ".")
	b.ByHand()
	b.Git("rm", "-r", "-q", "-f", Plan)
	b.ByHand()
	Contains(t, b.Command(false, nil), Body+" had a conflict", "cat-file -p")
	Contains(t, b.Read(Body), "another")
}

// TestSyncNamesAConflictThatAMergeReplaced: the person merged by hand what agi had not taken in yet.
func TestSyncNamesAConflictThatAMergeReplaced(t *testing.T) {
	_, a, b := Machines(t)
	Both(a, b, Body, "yours\n", "mine\n")
	Contains(t, b.Command(false, nil), Body)
	b.Git("checkout", "HEAD", "--", Body)
	a.Quiet(func() { a.Write(Body, "newer\n") })
	b.Online("fetch", "-q", "origin")
	b.Git("merge", "-q", "--ff-only", "origin/main")
	Contains(t, b.Command(false, nil), Body+" had a conflict", "cat-file -p")
}

// TestSyncKeepsAConflictUntilItsNewTextIsShared: agi forgot the text of this machine as soon as there was a new one.
func TestSyncKeepsAConflictUntilItsNewTextIsShared(t *testing.T) {
	open := func(t *testing.T) *Machine {
		_, a, b := Machines(t)
		Both(a, b, Body, "yours\n", "mine\n")
		Contains(t, b.Command(false, nil), Body)
		return b
	}
	for name, text := range map[string]string{"large": strings.Repeat("a long line\n", 100_000), "binary": "\xff\x00"} {
		t.Run(name, func(t *testing.T) {
			b := open(t)
			b.Write(Body, text)
			Contains(t, b.Command(false, nil), Body, "not shared")
			_ = os.Remove(b.Path(Body))
			Contains(t, b.Command(false, nil), Body+" had a conflict", "cat-file -p")
		})
	}
	t.Run("refused", func(t *testing.T) {
		b := open(t)
		planrepo.OnlySteps(t)
		planrepo.BeforeCommit(1, "no", func(context.Context, *planrepo.Clone, []planrepo.CommitFile) error { return errors.New("refused") })
		Contains(t, b.Command(false, func() { b.Write(Body, "new\n") }), "refused")
		planrepo.OnlySteps(t)
		b.Git("checkout", "--", Body)
		Contains(t, b.Command(false, nil), Body+" had a conflict", "cat-file -p")
	})
	for _, point := range []string{"committed", "merge"} {
		t.Run("settled and killed at "+point, func(t *testing.T) {
			b := open(t)
			b.Write(Body, "new\n")
			if point == "merge" {
				b.Git("add", Body)
				b.ByHand()
			}
			b.Killed(point)
			b.Quiet(nil)
			if left := b.Git("for-each-ref", "refs/agi/open"); left != "" {
				t.Errorf("still open: %s", left)
			}
		})
	}
}

// TestSyncNamesATextThatOnlyAConflictOfGitHas: git stash pop left it in the index, and the person deleted the file.
func TestSyncNamesATextThatOnlyAConflictOfGitHas(t *testing.T) {
	for _, gone := range []string{Body, strings.TrimSuffix(Plan, "/")} {
		t.Run(gone, func(t *testing.T) {
			_, a, _ := Machines(t)
			a.Write(Body, "stashed\n")
			id := strings.TrimSpace(a.Git("stash", "create"))
			a.Git("checkout", "--", Body)
			a.Quiet(func() { a.Write(Body, "newer\n") })
			if _, err := a.C.Git(t.Context(), "stash", "apply", id); err == nil {
				t.Fatal("no conflict")
			}
			Contains(t, a.Command(false, nil), "Edit "+a.Path(Body))
			_ = os.RemoveAll(a.Path(gone))
			Contains(t, a.Command(false, nil), Body+" had a conflict of git", "cat-file -p")
		})
	}
}

// TestSyncOfAConflictThatIsSettledAndChanged: the second commit of one command forgot the conflict once more.
func TestSyncOfAConflictThatIsSettledAndChanged(t *testing.T) {
	_, a, b := Machines(t)
	Both(a, b, Body, "yours\n", "mine\n")
	Contains(t, b.Command(false, nil), Body)
	b.Write(Body, "settled\n")
	b.Quiet(func() { b.Write(Body, Lines) })
	Arrived(t, b, a, Lines)
}

// TestSyncOneRecordMovedTwice: two machines moved one plan whose records have no time, and one had changed a ticket. That
// is one record with two texts, so nobody should insert it again.
func TestSyncOneRecordMovedTwice(t *testing.T) {
	_, a, b := Machines(t)
	file := Plan + "tickets/T7.json"
	a.Quiet(func() { a.Write(file, "{\"title\": \"of a\"}\n") })
	b.Write(file, "{\"title\": \"of b\"}\n") // before b has seen the one of a
	said := b.Command(false, nil)
	Contains(t, said, file+" was changed on this machine and in the plan repo")
	if strings.Contains(said, "insert it again") {
		t.Errorf("the message takes one record for two: %s", said)
	}
}

// TestSyncOneIDTwice: two machines that do not see each other make the same readable id. In one table the two are one
// file, and the message says how to keep both; in two tables they are two records, and everything reads both.
func TestSyncOneIDTwice(t *testing.T) {
	const (
		ticket   = "INSERT INTO tickets (title, outcome, done_when, size, touches) VALUES ('of %s', 'o', 'd', 'P1', 'x') RETURNING id"
		decision = "INSERT INTO decisions (topic, question, answer, decided_by) VALUES ('t', 'q', 'of %s', 'user') RETURNING id"
	)
	for table, insert := range map[string]string{"tickets": ticket, "decisions": decision} {
		t.Run(table, func(t *testing.T) {
			w := Start(t)
			a, b := w.A, w.B
			a.Quiet(func() {
				a.Write(Plan+"plan.json", strings.Replace(a.Read(Plan+"plan.json"), "{", `{"prefix": "SHO", `, 1))
			})
			b.Quiet(nil)
			record := func(m *Machine, insert string) string {
				return Query(m, "x", strings.ReplaceAll(insert, "%s", m.M.Name)).Rows[0][0].(string)
			}
			id := ""
			a.Quiet(func() { id = record(a, ticket) })
			file := Plan + "tickets/" + id + ".json"
			other := record(b, insert) // before b has seen the record of a
			made := Plan + table + "/" + other + ".json"
			text := strings.ReplaceAll(b.Read(made), other, id)
			text = regexp.MustCompile(`("created_at": ")[^"]*`).ReplaceAllString(text, "${1}2026-12-01 10:00:00.000") // the machines here share a clock
			b.Write(Plan+table+"/"+id+".json", text)
			Remove(b, made)
			said := b.Command(false, nil)
			if table == "tickets" {
				Contains(t, said, file+" is two records", "git checkout --ours "+file, "insert it again")
				if text := b.Read(file); !strings.Contains(text, "of "+b.M.Name) {
					t.Errorf("the record of this machine is gone: %s", text)
				}
				if _, err := b.C.Git(t.Context(), "rebase", "--autostash", "origin/main"); err == nil {
					t.Fatal("the rebase found nothing to settle")
				}
				b.Git("checkout", "--ours", file)
				b.Git("add", file)
				b.Git("rebase", "--continue")
				Contains(t, b.Command(false, nil), file+" has a text that was never shared") // where the record of b is
				b.Quiet(func() { record(b, insert) })
			} else if said != "" {
				t.Fatal(said)
			}
			a.Quiet(nil)
			for _, m := range []*Machine{a, b} {
				want := "of " + a.M.Name + ", of " + b.M.Name
				if got := Query(m, "x", "SELECT group_concat(title, ', ') FROM (SELECT title FROM tickets WHERE title LIKE 'of %' UNION ALL SELECT answer FROM decisions ORDER BY 1)").Rows[0][0]; got != want {
					t.Errorf("%s has %v, want %s", m.M.Name, got, want)
				}
				if got := Query(m, "x", "SELECT title FROM tickets WHERE id = '"+id+"'").Rows; len(got) != 1 || got[0][0] != "of "+a.M.Name {
					t.Errorf("%s: %s is %v", m.M.Name, id, got)
				}
				m.Clean()
			}
		})
	}
}
