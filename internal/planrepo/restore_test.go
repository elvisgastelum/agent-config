package planrepo_test

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

const back = "had been deleted on this machine"

// byHand commits everything that is staged, as a person does in the clone.
func (m *machine) byHand() {
	m.Helper()
	m.git("commit", "-q", "-m", "by hand")
}

// unpushed gives a an edit of T1.md and a new ticket T9 that only its own commits hold.
func unpushed(a *machine) {
	a.Helper()
	if said := a.command(true, func() {
		a.write(body, strings.Replace(lines, "one", "ONE", 1))
		a.write(plan+"tickets/T9.json", "{\"id\":9}\n")
		a.write(plan+"tickets/T9.md", "nine\n")
	}); said != "" {
		a.Fatal(said)
	}
}

// arrived checks that both machines have the plan with the body text, and that nothing is left to do.
func arrived(t *testing.T, a, b *machine, text string) {
	t.Helper()
	b.quiet(nil)
	a.quiet(nil)
	for _, m := range []*machine{a, b} {
		if got := m.read(body); got != text {
			t.Errorf("%s: the body is %q, want %q", m.m.Name, got, text)
		}
		for _, name := range []string{"plan.json", "tickets/T1.json"} {
			if m.read(plan+name) == "" {
				t.Errorf("%s: %s is gone", m.m.Name, name)
			}
		}
		m.clean()
	}
}

// TestSyncRestoresUnpushedText: what a commit by hand deleted comes back as it was right before, not as the plan
// repo has it.
func TestSyncRestoresUnpushedText(t *testing.T) {
	edited := strings.Replace(lines, "one", "ONE", 1)
	for name, test := range map[string]struct {
		remove func(a *machine)
		want   string // the body afterwards, edited when empty
	}{
		"one commit": {remove: func(a *machine) {
			a.git("rm", "-q", "-r", plan)
			a.byHand()
		}},
		"several commits": {remove: func(a *machine) {
			for _, name := range []string{"tickets/T1.md", "tickets/T9.json", "tickets/T1.json", "tickets/T9.md", "plan.json"} {
				a.git("rm", "-q", plan+name)
				a.byHand()
			}
		}},
		"edited by hand before": {remove: func(a *machine) {
			a.write(body, strings.Replace(edited, "three", "THREE", 1))
			a.git("commit", "-q", "-a", "-m", "by hand")
			a.git("rm", "-q", "-r", plan)
			a.byHand()
		}, want: strings.Replace(edited, "three", "THREE", 1)},
		"deleted twice": {remove: func(a *machine) {
			a.git("rm", "-q", "-r", plan)
			a.byHand()
			a.git("revert", "--no-edit", "HEAD")
			a.write(body, strings.Replace(edited, "two", "TWO", 1))
			a.git("commit", "-q", "-a", "-m", "by hand")
			a.git("rm", "-q", "-r", plan)
			a.byHand()
		}, want: strings.Replace(edited, "two", "TWO", 1)},
		"kept on the disk with an edit": {remove: func(a *machine) {
			a.git("rm", "-q", "-r", "--cached", plan)
			a.byHand()
			a.write(body, strings.Replace(edited, "seven", "SEVEN", 1))
		}, want: strings.Replace(edited, "seven", "SEVEN", 1)},
		"written again by an editor": {remove: func(a *machine) {
			a.git("rm", "-q", "-r", plan)
			a.byHand()
			a.write(body, strings.Replace(edited, "seven", "SEVEN", 1))
			a.write("sprints/roadmap.md", "not committed\n")
		}, want: strings.Replace(edited, "seven", "SEVEN", 1)},
		"an old text written again by an editor": {remove: func(a *machine) {
			a.git("rm", "-q", "-r", plan)
			a.byHand()
			a.write(body, strings.Replace(lines, "seven", "SEVEN", 1))
		}, want: strings.Replace(edited, "seven", "SEVEN", 1)},
		"the whole plan repo": {remove: func(a *machine) {
			a.git("rm", "-q", "-r", ".")
			a.byHand()
		}},
	} {
		for _, ahead := range []bool{false, true} { // whether the plan repo has a change to merge as well
			t.Run(fmt.Sprintf("%s, merge %v", name, ahead), func(t *testing.T) {
				_, a, b := machines(t)
				unpushed(a)
				test.remove(a)
				want := test.want
				if want == "" {
					want = edited
				}
				if ahead {
					b.quiet(func() { b.write(body, strings.Replace(lines, "five", "FIVE", 1)) })
					want = strings.Replace(want, "five", "FIVE", 1)
				}
				said := a.command(false, nil)
				if name != "kept on the disk with an edit" {
					contains(t, said, back)
				}
				arrived(t, a, b, want)
				if b.read(plan+"tickets/T9.md") != "nine\n" || b.read(plan+"tickets/T9.json") == "" {
					t.Error("the new ticket is gone")
				}
			})
		}
	}
}

// TestSyncRestoresWithoutPush: also a command that does not push, or cannot, brings the text back.
func TestSyncRestoresWithoutPush(t *testing.T) {
	_, a, _ := machines(t)
	unpushed(a)
	a.git("rm", "-q", "-r", plan)
	a.byHand()
	contains(t, a.command(true, nil), back)
	if got := a.read(body); !strings.HasPrefix(got, "ONE\n") {
		t.Errorf("the body is %q", got)
	}
	a.clean()
}

// TestSyncRestoresFromAMerge: a merge by hand deleted the plan, whose body two branches had changed.
func TestSyncRestoresFromAMerge(t *testing.T) {
	for name, test := range map[string]struct {
		main, side string
		deleted    bool // each branch deleted the plan itself, not the merge
	}{
		"one side changed":           {lines, strings.Replace(lines, "seven", "SEVEN", 1), false},
		"both changed":               {strings.Replace(lines, "one", "ONE", 1), strings.Replace(lines, "seven", "SEVEN", 1), false},
		"both changed, then deleted": {strings.Replace(lines, "one", "ONE", 1), strings.Replace(lines, "seven", "SEVEN", 1), true},
		"both changed one line":      {strings.Replace(lines, "one", "mine", 1), strings.Replace(lines, "one", "yours", 1), false},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := machines(t)
			branch := a.git("symbolic-ref", "--short", "HEAD")
			a.git("switch", "-q", "-c", "side")
			for i, text := range []string{test.side, test.main} {
				if i == 1 {
					a.git("switch", "-q", branch)
				}
				a.write(body, text)
				a.write(fmt.Sprintf("sprints/%d.md", i), "x\n")
				a.git("add", ".")
				a.byHand()
				if test.deleted {
					a.git("rm", "-q", "-r", plan)
					a.byHand()
				}
			}
			a.git("merge", "-q", "--no-commit", "-s", "ours", "side")
			if !test.deleted {
				a.git("rm", "-q", "-r", "-f", plan)
			}
			a.byHand()
			a.git("branch", "-q", "-D", "side")
			said := a.command(false, nil)
			contains(t, said, back)
			if strings.Contains(name, "one line") {
				contains(t, said, "was changed on this machine and in the plan repo")
				got := a.read(body)
				contains(t, got, "mine", "yours", "<<<<<<< this machine", ">>>>>>> plan repo")
				a.quiet(func() { a.write(body, lines+"settled\n") })
				arrived(t, a, b, lines+"settled\n")
				return
			}
			want := strings.Replace(lines, "seven", "SEVEN", 1)
			if test.main != lines {
				want = strings.Replace(want, "one", "ONE", 1)
			}
			arrived(t, a, b, want)
		})
	}
}

// TestSyncStoppedWhileItRestores: a crash at any moment, and then a change of the same body from elsewhere.
func TestSyncStoppedWhileItRestores(t *testing.T) {
	for _, stop := range []struct {
		byHand bool
		point  string
		times  int
	}{{false, "restore", 0}, {false, "restore", 1}, {false, "restore", 2}, {true, "next", 0}, {true, "removed", 0}, {true, "file", 0}, {true, "file", 1},
		{true, "file", 2}, {true, "index", 0}, {true, "branch", 0}} {
		t.Run(fmt.Sprintf("%s %d", stop.point, stop.times), func(t *testing.T) {
			_, a, b := machines(t)
			unpushed(a)
			if stop.byHand {
				a.git("rm", "-q", "-r", plan)
				a.byHand()
			} else if err := os.RemoveAll(a.path(plan)); err != nil {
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
			contains(t, a.command(false, nil), "killed")
			planrepo.SetAt(t, func(string, string) error { return nil })
			b.quiet(func() { b.write(body, strings.Replace(lines, "seven", "SEVEN", 1)) })
			if said := a.command(false, nil); said != "" && !strings.Contains(said, back) || strings.Contains(said, "\n") {
				t.Errorf("the next command said %q", said)
			}
			arrived(t, a, b, strings.Replace(strings.Replace(lines, "one", "ONE", 1), "seven", "SEVEN", 1))
			if b.read(plan+"tickets/T9.md") != "nine\n" {
				t.Error("the new body is gone")
			}
		})
	}
}

// TestSyncRestoresAnOpenConflict: the commit has only the version of the plan repo, so the one of this machine
// must not go with the file.
func TestSyncRestoresAnOpenConflict(t *testing.T) {
	for _, byHand := range []bool{false, true} {
		t.Run(fmt.Sprint("commit ", byHand), func(t *testing.T) {
			_, a, b := machines(t)
			b.quiet(func() { b.write(body, strings.Replace(lines, "one", "yours", 1)) })
			a.write(body, strings.Replace(lines, "one", "mine", 1))
			contains(t, a.command(false, nil), "was changed on this machine and in the plan repo")
			before := a.read(body)
			contains(t, before, "mine", "yours")
			if byHand {
				a.git("rm", "-q", "-r", "-f", plan)
				a.byHand()
			} else if err := os.RemoveAll(a.path(plan)); err != nil {
				t.Fatal(err)
			}
			contains(t, a.command(false, nil), back, "was changed on this machine and in the plan repo")
			if got := a.read(body); got != before {
				t.Errorf("the body is %q, want %q", got, before)
			}
			a.quiet(func() { a.write(body, "settled\n") })
			arrived(t, a, b, "settled\n")
			if out := a.git("for-each-ref", "refs/agi/open"); out != "" {
				t.Errorf("a settled conflict is still kept: %s", out)
			}
			// What a person settled does not come back.
			a.git("rm", "-q", "-r", plan)
			a.byHand()
			contains(t, a.command(false, nil), back)
			arrived(t, a, b, "settled\n")
		})
	}
}

// TestSyncAWholeCloneRemoved: all files are gone, also plan-repo.json.
func TestSyncAWholeCloneRemoved(t *testing.T) {
	_, a, b := machines(t)
	unpushed(a)
	for _, name := range []string{"plans", "sprints", planrepo.SettingsFile} {
		if err := os.RemoveAll(a.path(name)); err != nil {
			t.Fatal(err)
		}
	}
	contains(t, a.command(false, nil), back)
	if a.read(planrepo.SettingsFile) == "" {
		t.Error("the settings are still gone")
	}
	arrived(t, a, b, strings.Replace(lines, "one", "ONE", 1))
}

// TestSyncIgnoresIgnoreFiles: such a file on one machine must not keep a record from the others without a word.
func TestSyncIgnoresIgnoreFiles(t *testing.T) {
	for _, file := range []string{".git/info/exclude", ".gitignore", plan + ".gitignore"} {
		t.Run(file, func(t *testing.T) {
			_, a, b := machines(t)
			a.write(file, "E*.json\nT9*\n*.md\n*.txt\n.*\nprds/\n")
			said := a.command(false, func() {
				a.write(plan+"progress/events/E1.json", "{}\n")
				a.write(plan+"tickets/T9.json", "{}\n")
				a.write(plan+"tickets/T9.md", "nine\n")
				a.write(plan+"notes.txt", "x")
				a.write("prds/shop/new.md", "x")
			})
			if !strings.Contains(said, "prds/shop/new.md is a new page") && file != plan+".gitignore" {
				t.Errorf("the command said %q", said)
			}
			b.quiet(nil)
			if b.read(plan+"progress/events/E1.json") == "" || b.read(plan+"tickets/T9.json") == "" || b.read(plan+"tickets/T9.md") != "nine\n" {
				t.Error("an ignored file did not arrive")
			}
		})
	}
}
