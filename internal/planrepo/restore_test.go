package planrepo_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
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
				contains(t, got, "mine", "yours", "<<<<<<< this machine ", ">>>>>>> plan repo ")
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
		point string
		times int
	}{{"gone", 0}, {"next", 0}, {"removed", 0}, {"file", 0}, {"file", 1}, {"file", 2}, {"index", 0}, {"branch", 0}} {
		for _, byHand := range []bool{false, true} {
			if byHand && stop.point == "gone" {
				continue
			}
			t.Run(fmt.Sprintf("%s %d, commit %v", stop.point, stop.times, byHand), func(t *testing.T) {
				_, a, b := machines(t)
				unpushed(a)
				if byHand {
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

// TestSyncOfARefusedFile: the person does what the message says, and that has to be enough.
func TestSyncOfARefusedFile(t *testing.T) {
	for name, test := range map[string]struct {
		file, mode, text string
		says, note       string
	}{
		"too large":     {plan + "tickets/T9.md", "100644", strings.Repeat("long line\n", 1_200_000), "Remove or rename", "was never shared"},
		"a link":        {plan + "tickets/T9.json", "120000", "T1.json", "Remove or rename", "is a link"},
		"not JSON":      {plan + "tickets/T9.json", "100644", "{", "Repair or delete", "is not valid JSON"},
		"a known link":  {plan + "tickets/T1.json", "120000", "T9.json", "Remove or rename", "is a link"},
		"known, broken": {plan + "tickets/T1.json", "100644", "{", "Repair or delete", "is not valid JSON"},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := machines(t)
			from := filepath.Join(t.TempDir(), "file")
			writeText(t, from, test.text, 0o644)
			id := a.git("hash-object", "-w", "--no-filters", from)
			if test.file == plan+"tickets/T9.md" {
				a.write(plan+"tickets/T9.json", "{}\n")
				a.git("add", ".")
			}
			a.git("update-index", "--add", "--cacheinfo", test.mode+","+id+","+test.file)
			a.byHand()
			if test.mode == "100644" {
				a.write(test.file, test.text)
			} else {
				_ = os.Remove(a.path(test.file))
				a.git("update-index", "--assume-unchanged", test.file)
			}
			contains(t, a.command(false, nil), test.says)
			a.git("update-index", "--no-assume-unchanged", test.file)
			a.git("rm", "-q", "-f", test.file)
			a.byHand()
			contains(t, a.command(false, nil), test.file, test.note)
			arrived(t, a, b, lines)
			if got := b.read(plan + "tickets/T1.json"); got != "{}\n" {
				t.Errorf("T1.json is %q", got)
			}
			if test.file != plan+"tickets/T1.json" && b.read(test.file) != "" {
				t.Error("the refused file came back")
			}
		})
	}
}

// TestSyncRestoresARenamedRecord: a name that differs only in case is the same file.
func TestSyncRestoresARenamedRecord(t *testing.T) {
	for name, renames := range map[string][][2]string{
		"record and body": {{"tickets/T1.json", "tickets/t1.json"}, {"tickets/T1.md", "tickets/t1.md"}},
		"only the record": {{"tickets/T1.json", "tickets/t1.json"}},
		"the plan":        {{"", "../Shop"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := machines(t)
			a.quiet(func() { a.write(body, lines+"more\n") })
			for _, r := range renames {
				a.git("mv", plan+r[0], "plans/12-2026/x")
				a.git("mv", "plans/12-2026/x", path.Join(plan, r[1]))
			}
			a.byHand()
			a.git("rm", "-q", "-r", "plans")
			a.byHand()
			contains(t, a.command(false, nil), back)
			a.quiet(nil)
			b.quiet(nil)
			for _, m := range []*machine{a, b} {
				m.clean()
				if out := strings.ToLower(m.git("ls-files", "plans")); strings.Count(out, "t1.json") != 1 || strings.Count(out, "t1.md") != 1 || strings.Count(out, "plan.json") != 1 {
					t.Errorf("%s has\n%s", m.m.Name, out)
				}
			}
		})
	}
}

// TestSyncOfAMisplacedRecord: under a folder with another case agi would not find the records.
func TestSyncOfAMisplacedRecord(t *testing.T) {
	_, a, b := machines(t)
	a.git("mv", plan+"tickets", plan+"x")
	a.git("mv", plan+"x", plan+"Tickets")
	a.git("mv", plan+"plan.json", plan+"x")
	a.git("mv", plan+"x", plan+"Plan.json")
	a.byHand()
	a.write(plan+"Tickets/T1.md", lines+"edited\n")
	contains(t, a.command(false, nil), plan+"plan.json has a name in which", "and 2 more")
	arrived(t, a, b, lines+"edited\n")
	if out := b.git("ls-files", "plans"); out != plan+"plan.json\n"+plan+"tickets/T1.json\n"+body {
		t.Errorf("the plan repo has\n%s", out)
	}
}

// TestSyncRestoresAConflictInFence: the markers may be inside a code fence.
func TestSyncRestoresAConflictInFence(t *testing.T) {
	fenced := func(word string) string { return "text\n```\n" + word + "\n```\nmore\n" }
	for name, remove := range map[string]func(a *machine){
		"rm":     func(a *machine) { _ = os.RemoveAll(a.path(plan)) },
		"git rm": func(a *machine) { a.git("rm", "-q", "-r", "-f", plan) },
		"commit": func(a *machine) { a.git("rm", "-q", "-r", "-f", plan); a.byHand() },
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := machines(t)
			a.quiet(func() { a.write(body, fenced("old")) })
			b.quiet(func() { b.write(body, fenced("yours")) })
			a.write(body, fenced("mine"))
			const open = "was changed on this machine and in the plan repo"
			contains(t, a.command(false, nil), open)
			remove(a)
			contains(t, a.command(false, nil), back, open)
			contains(t, a.command(false, nil), open)
			contains(t, a.read(body), "mine", "yours")
			b.quiet(nil)
			if got := b.read(body); got != fenced("yours") {
				t.Errorf("the other machine got %q", got)
			}
			a.quiet(func() { a.write(body, fenced("both")) })
			arrived(t, a, b, fenced("both"))
		})
	}
}

// TestSyncRestoresStagedText: git add was the last that saw it.
func TestSyncRestoresStagedText(t *testing.T) {
	_, a, b := machines(t)
	a.write(body, lines+"staged\n")
	a.write(plan+"tickets/T9.json", "{}\n")
	a.write(plan+"tickets/T9.md", "nine\n")
	a.write("sprints/new.md", "a page\n")
	a.git("add", ".")
	for _, name := range []string{plan, "sprints/new.md"} {
		if err := os.RemoveAll(a.path(name)); err != nil {
			t.Fatal(err)
		}
	}
	contains(t, a.command(false, nil), back, "sprints/new.md was deleted on this machine", "was never shared")
	arrived(t, a, b, lines+"staged\n")
	if b.read(plan+"tickets/T9.md") != "nine\n" || b.read("sprints/new.md") != "" {
		t.Error("the wrong files arrived")
	}
}

// TestSyncNamesDeletedText: a page or a body stays deleted, and a note names a text that nobody else has.
func TestSyncNamesDeletedText(t *testing.T) {
	_, a, b := machines(t)
	a.command(true, func() { a.write(body, "only here\n") })
	said := a.command(false, func() { _ = os.Remove(a.path(body)) })
	contains(t, said, body+" was deleted on this machine", "was never shared")
	_, show, _ := strings.Cut(said, " show ")
	show, _, _ = strings.Cut(show, " still")
	if got := a.git("show", show); got != "only here" {
		t.Errorf("git show %s: %q", show, got)
	}
	a.quiet(nil)
	b.quiet(nil)
	if b.read(body) != "" {
		t.Error("the body is still there")
	}
}

// TestSyncNamesDroppedCommits: git keeps what a reset or an amend dropped only for itself, so a note names it.
func TestSyncNamesDroppedCommits(t *testing.T) {
	const dropped = "has a text that was never shared, in commit"
	for name, c := range map[string]struct {
		do   func(a *machine)
		says bool
	}{
		"reset":          {func(a *machine) { a.git("reset", "-q", "--hard", "HEAD~1") }, true},
		"reset and edit": {func(a *machine) { a.git("reset", "-q", "--hard", "HEAD~1"); a.write(body, lines+"other\n") }, true},
		"amend without it": {func(a *machine) {
			a.git("checkout", "HEAD~1", "--", body)
			a.write(plan+"tickets/T2.json", "{}\n")
			a.git("add", ".")
			a.git("commit", "-q", "--amend", "-m", "by hand")
		}, true},
		"amend with more": {func(a *machine) {
			a.write(body, lines+"only here\nmore\n")
			a.git("commit", "-q", "-a", "--amend", "-m", "by hand")
		}, false},
		"soft reset": {func(a *machine) { a.git("reset", "-q", "--soft", "HEAD~1") }, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := machines(t)
			a.command(true, func() { a.write(body, lines+"only here\n") })
			c.do(a)
			said := a.command(false, nil)
			if !c.says {
				if said != "" {
					t.Error(said)
				}
			} else {
				contains(t, said, body+" "+dropped)
				_, show, _ := strings.Cut(said, " show ")
				show, _, _ = strings.Cut(show, " shows")
				contains(t, a.git("show", show), "only here")
			}
			a.quiet(nil)
			b.quiet(nil)
			a.clean()
		})
	}
	// What was shared is not lost.
	_, a, b := machines(t)
	a.quiet(func() { a.write(body, lines+"shared\n") })
	b.quiet(func() { b.write(body, lines+"changed\n") })
	a.quiet(nil)
	a.git("reset", "-q", "--hard", "HEAD~2")
	a.quiet(nil)
	arrived(t, a, b, lines+"changed\n")
}

// deleteForEveryone deletes files in the plan repo, without agi.
func deleteForEveryone(r *planrepotest.Repo, names ...string) {
	r.A.Use()
	r.A.Git("pull", "-q")
	r.A.Git(append([]string{"rm", "-q"}, names...)...)
	r.A.Git("commit", "-q", "-m", "by hand")
	r.A.Git("push", "-q", "origin", "HEAD:main")
}

// TestSyncKeepsTheRecordOfAKeptBody: somebody deleted the ticket for everyone while its body changed here.
func TestSyncKeepsTheRecordOfAKeptBody(t *testing.T) {
	const record = plan + "tickets/T1.json"
	for name, c := range map[string]struct{ deleted []string }{
		"both": {[]string{record, body}}, "the record": {[]string{record}},
	} {
		t.Run(name, func(t *testing.T) {
			r, a, b := machines(t)
			deleteForEveryone(r, c.deleted...)
			a.write(body, lines+"mine\n")
			contains(t, a.command(false, nil), record+" was deleted in the plan repo")
			a.quiet(nil)
			arrived(t, a, b, lines+"mine\n")
		})
	}
	t.Run("a new body", func(t *testing.T) {
		r, a, b := machines(t)
		a.quiet(func() { a.write(plan+"tickets/T2.json", "{}\n") })
		b.quiet(nil)
		deleteForEveryone(r, plan+"tickets/T2.json")
		b.write(plan+"tickets/T2.md", "mine\n")
		contains(t, b.command(false, nil), "tickets/T2.json was deleted in the plan repo")
		a.quiet(nil)
		if a.read(plan+"tickets/T2.json") == "" || a.read(plan+"tickets/T2.md") != "mine\n" {
			t.Error("the ticket did not arrive with its body")
		}
	})
}

// TestSyncOfABodyWithoutARecord: an edit of it must not delete it.
func TestSyncOfABodyWithoutARecord(t *testing.T) {
	t.Run("shared", func(t *testing.T) {
		r, a, b := machines(t)
		deleteForEveryone(r, plan+"tickets/T1.json")
		a.quiet(nil)
		a.quiet(func() { a.write(body, lines+"mine\n") })
		b.quiet(nil)
		if a.read(body) != lines+"mine\n" || b.read(body) != lines+"mine\n" {
			t.Errorf("%q and %q", a.read(body), b.read(body))
		}
	})
	t.Run("a damaged record", func(t *testing.T) {
		r, a, b := machines(t)
		deleteForEveryone(r, plan+"tickets/T1.json")
		a.quiet(nil)
		a.write(plan+"tickets/T1.json", "{")
		a.git("add", ".")
		a.byHand()
		contains(t, a.command(false, nil), "is not valid JSON", "Repair or delete")
		_ = os.Remove(a.path(plan + "tickets/T1.json"))
		a.write(body, lines+"mine\n")
		contains(t, a.command(false, nil), "tickets/T1.json was deleted on this machine")
		b.quiet(nil)
		if a.read(body) != lines+"mine\n" || b.read(body) != lines+"mine\n" {
			t.Errorf("%q and %q", a.read(body), b.read(body))
		}
	})
	t.Run("another case", func(t *testing.T) {
		_, a, b := machines(t)
		a.git("mv", plan+"tickets/T1.json", plan+"tickets/moving")
		a.git("mv", plan+"tickets/moving", plan+"tickets/t1.json")
		a.byHand()
		a.write(body, lines+"mine\n")
		a.quiet(nil) // the person may name a record so
		b.quiet(nil)
		if b.read(body) != lines+"mine\n" || b.read(plan+"tickets/t1.json") == "" {
			t.Errorf("the body is %q", b.read(body))
		}
	})
	t.Run("not shared", func(t *testing.T) {
		_, a, b := machines(t)
		for _, half := range []string{"{", strings.Repeat(" ", 33<<20)} {
			a.write(plan+"tickets/T8.json", half)
			a.write(plan+"tickets/T8.md", "eight\n")
			contains(t, a.command(false, nil), "tickets/T8.json", "tickets/T8.md describes T8.json, which is not shared yet")
			b.quiet(nil)
			if b.read(plan+"tickets/T8.md") != "" {
				t.Fatal("the body arrived without its record")
			}
		}
		a.quiet(func() { a.write(plan+"tickets/T8.json", "{}\n") })
		b.quiet(nil)
		if b.read(plan+"tickets/T8.md") != "eight\n" {
			t.Error("the body did not arrive")
		}
		// The record is shared, and only its new version is damaged.
		a.write(plan+"tickets/T8.json", "{")
		contains(t, a.command(false, func() { a.write(plan+"tickets/T8.md", "8\n") }), "tickets/T8.json is not valid JSON")
		b.quiet(nil)
		if b.read(plan+"tickets/T8.md") != "8\n" {
			t.Error("the new text did not arrive")
		}
	})
}

// TestSyncAfterACommitInAHalfRestore: agi was killed after it wrote some of the files, and a person commits them.
func TestSyncAfterACommitInAHalfRestore(t *testing.T) {
	for files := range 4 {
		t.Run(fmt.Sprint(files), func(t *testing.T) {
			_, a, b := machines(t)
			a.git("rm", "-r", "-q", "-f", "plans")
			left := files
			planrepo.SetAt(t, func(at, _ string) error {
				if at == "file" {
					if left--; left < 0 {
						return errors.New("killed")
					}
				}
				return nil
			})
			a.m.Use()
			_ = a.c.NewSync(false, testLimit).Before(t.Context())
			planrepo.SetAt(t, func(string, string) error { return nil })
			a.git("add", ".")
			a.git("commit", "-q", "--allow-empty", "-m", "by hand")
			a.command(false, nil)
			arrived(t, a, b, lines)
		})
	}
}

// TestSyncDeletesARestoredConflict: nobody else has the body, so the commit of the restore does not have it either.
func TestSyncDeletesARestoredConflict(t *testing.T) {
	_, a, b := machines(t)
	const ticket = plan + "tickets/T2"
	a.write(ticket+".json", "{}\n")
	a.write(ticket+".md", "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	a.git("add", ".")
	a.byHand()
	a.git("rm", "-r", "-q", "-f", plan)
	contains(t, a.command(false, nil), back, "Edit "+a.path(ticket+".md"))
	contains(t, a.command(false, nil), "Edit "+a.path(ticket+".md"))
	_ = os.Remove(a.path(ticket + ".md"))
	a.command(false, nil)
	a.quiet(nil)
	b.quiet(nil)
	if a.read(ticket+".md") != "" || b.read(ticket+".json") == "" {
		t.Error("the body came back, or the ticket is gone")
	}
}

// upstream does work in a clone that agi does not know, and pushes it.
func upstream(r *planrepotest.Repo, work func(git func(args ...string))) {
	r.A.Use()
	r.A.Git("pull", "-q")
	work(func(args ...string) { r.A.Git(args...) })
	r.A.Git("push", "-q", "origin", "HEAD:main")
}

// TestSyncAfterAResetThatKeepsTheFiles: git does not know the files then, but they are what the plan repo has.
func TestSyncAfterAResetThatKeepsTheFiles(t *testing.T) {
	r, a, b := machines(t)
	change := func(text string) {
		upstream(r, func(git func(args ...string)) {
			r.A.Write("README.md", text)
			r.A.Write("sprints/new.md", text)
			git("add", ".")
			git("commit", "-q", "-m", "by hand")
		})
	}
	change("one\n")
	a.quiet(nil)
	a.git("reset", "-q", "HEAD~1")
	a.command(false, func() { a.write(plan+"tickets/T2.json", "{}\n") })
	a.quiet(nil)
	b.quiet(nil)
	if b.read(plan+"tickets/T2.json") == "" {
		t.Fatal("the new ticket did not arrive")
	}
	_ = os.Remove(a.path("README.md"))
	change("two\n")
	a.command(false, nil)
	if got := a.read("README.md"); got != "two\n" {
		t.Errorf("README.md is %q", got)
	}
	a.write("README.md", "mine\n")
	change("three\n")
	contains(t, a.command(false, nil), "README.md was changed in the plan repo", "Move "+a.path("README.md")+" out of the clone")
	_ = os.Remove(a.path("README.md"))
	a.quiet(nil)
	if a.read("README.md") != "three\n" || a.read("sprints/new.md") != "three\n" {
		t.Errorf("%q and %q", a.read("README.md"), a.read("sprints/new.md"))
	}
}

// TestSyncNamesAConflictDroppedForAMergedText: only a merge commit of the plan repo has the text.
func TestSyncNamesAConflictDroppedForAMergedText(t *testing.T) {
	r, _, b := machines(t)
	upstream(r, func(git func(args ...string)) {
		git("checkout", "-q", "-b", "side")
		r.A.Write(body, strings.Replace(lines, "one", "one a", 1))
		git("commit", "-q", "-a", "-m", "by hand")
		git("checkout", "-q", "-")
		r.A.Write(body, strings.Replace(lines, "seven", "seven a", 1))
		git("commit", "-q", "-a", "-m", "by hand")
		git("merge", "-q", "--no-edit", "side")
	})
	b.write(body, "mine\n")
	contains(t, b.command(false, nil), body)
	b.git("checkout", "HEAD", "--", body)
	contains(t, b.command(false, nil), body+" had a conflict")
	b.quiet(nil)
}

// TestSyncRestoresAMisspelledRecord: agi never saw it under the name that it finds.
func TestSyncRestoresAMisspelledRecord(t *testing.T) {
	_, a, b := machines(t)
	const dir = "plans/01-2027/shop/"
	a.write(dir+"Tickets/T9.json", "{}\n")
	a.write(dir+"Tickets/T9.md", "nine\n")
	a.git("add", ".")
	a.byHand()
	a.git("rm", "-q", dir+"Tickets/T9.json")
	a.byHand()
	contains(t, a.command(false, nil), back)
	b.quiet(nil)
	if b.read(dir+"tickets/T9.json") == "" || b.read(dir+"tickets/T9.md") != "nine\n" {
		t.Error("the ticket did not arrive")
	}
}

// TestSyncNamesTheTextOfADeletedBranch: the plan branch is gone, and with it every commit of this machine.
func TestSyncNamesTheTextOfADeletedBranch(t *testing.T) {
	_, a, _ := machines(t)
	a.command(true, func() { a.write(body, lines+"only here\n") })
	a.git("update-ref", "-d", "HEAD")
	a.git("read-tree", "--empty")
	_ = os.RemoveAll(a.path("plans"))
	contains(t, a.command(false, nil), body+" has a text that was never shared")
	a.quiet(nil)
	if a.read(body) != lines {
		t.Errorf("the body is %q", a.read(body))
	}
}

// TestSyncOfALargeFileInAMisspelledFolder: agi refuses it as it is, and does not try to rename it.
func TestSyncOfALargeFileInAMisspelledFolder(t *testing.T) {
	_, a, _ := machines(t)
	a.write(plan+"tickets/T7.json", strings.Repeat(" ", 12<<20)+"{}")
	a.git("add", ".")
	a.byHand()
	a.git("mv", plan+"tickets", plan+"moving")
	a.git("mv", plan+"moving", plan+"Tickets")
	a.byHand()
	contains(t, a.command(false, nil), "larger than 10 MiB")
	a.git("rm", "-q", a.git("ls-files", ":(icase)"+plan+"tickets/T7.json"))
	a.byHand()
	contains(t, a.command(false, nil), "/T7.json was deleted on this machine")
	a.quiet(nil)
}

// TestSyncNamesTheDeletedTextOfADroppedCommit: agi was killed before it could bring the plan back, and then the
// commit that deleted it went away too.
func TestSyncNamesTheDeletedTextOfADroppedCommit(t *testing.T) {
	_, a, b := machines(t)
	a.write(body, lines+"only here\n")
	a.git("add", ".")
	a.byHand()
	a.git("rm", "-r", "-q", plan)
	a.byHand()
	planrepo.SetAt(t, func(at, _ string) error {
		if at == "file" {
			return errors.New("killed")
		}
		return nil
	})
	a.m.Use()
	_ = a.c.NewSync(false, testLimit).Before(t.Context())
	planrepo.SetAt(t, func(string, string) error { return nil })
	a.git("reset", "-q", "--hard", "HEAD~2")
	contains(t, a.command(false, nil), body+" has a text that was never shared")
	arrived(t, a, b, lines)
}

// killed runs the first half of a command that is killed at a point, before it can say anything.
func (m *machine) killed(point string) {
	planrepo.SetAt(m.T, func(at, _ string) error {
		if at == point {
			return errors.New("killed")
		}
		return nil
	})
	m.m.Use()
	if err := m.c.NewSync(false, testLimit).Before(m.Context()); err == nil || !strings.Contains(err.Error(), "killed") {
		m.Errorf("not killed at %s: %v", point, err)
	}
	planrepo.SetAt(m.T, func(string, string) error { return nil })
}

// TestSyncNamesTheTextOfAKilledCommit: agi committed it and was killed, and the person dropped the commit.
func TestSyncNamesTheTextOfAKilledCommit(t *testing.T) {
	t.Run("committed", func(t *testing.T) {
		_, a, _ := machines(t)
		a.write(body, lines+"only here\n")
		a.killed("committed")
		a.git("reset", "-q", "--hard", "HEAD~1")
		contains(t, a.command(false, nil), body+" has a text that was never shared")
	})
	t.Run("gone", func(t *testing.T) {
		_, a, b := machines(t)
		a.write(body, lines+"only here\n")
		a.git("add", ".")
		_ = os.RemoveAll(a.path(plan))
		a.killed("gone")
		a.git("reset", "-q", "--hard", "HEAD~2")
		contains(t, a.command(false, nil), body+" has a text that was never shared")
		arrived(t, a, b, lines)
	})
}

// TestSyncKeepsWhatIsStaged: agi does not commit these files, and a change of somebody else comes in.
func TestSyncKeepsWhatIsStaged(t *testing.T) {
	_, a, b := machines(t)
	const page = "sprints/new.md"
	a.write("notes.txt", "a note\n")
	a.write(plan+"tickets/T9.md", "no record\n")
	a.write(page, "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	a.git("add", ".")
	b.quiet(func() { b.write(body, lines+"more\n") })
	a.command(false, nil)
	if got := a.git("diff", "--cached", "--name-only"); a.read(body) != lines+"more\n" || got != "notes.txt\n"+plan+"tickets/T9.md\n"+page {
		t.Fatalf("staged: %q", got)
	}
	_ = os.Remove(a.path("notes.txt"))
	_ = os.Remove(a.path(plan + "tickets/T9.md"))
	a.write(page, "settled\n")
	contains(t, a.command(false, nil), "notes.txt was deleted on this machine", "tickets/T9.md was deleted on this machine")
	a.quiet(nil)
	b.quiet(nil)
	a.clean()
	if b.read(page) != "settled\n" {
		t.Errorf("the page is %q", b.read(page))
	}
}

// TestSyncOfALargeFileInTheWay: it came after agi was killed, so agi notices it only when it writes.
func TestSyncOfALargeFileInTheWay(t *testing.T) {
	_, a, b := machines(t)
	b.quiet(func() { b.write(body, lines+"more\n") })
	a.killed("next")
	a.write(body, strings.Repeat("a long line\n", 1_000_000))
	contains(t, a.command(false, nil), a.path(body)+" is larger than 10 MiB", "move it out of the clone")
	_ = os.Remove(a.path(body))
	a.quiet(nil)
	arrived(t, a, b, lines+"more\n")
}

// TestSyncKeepsTheNotesOfAnother: a second agi wrote down what it had to say, and was killed.
func TestSyncKeepsTheNotesOfAnother(t *testing.T) {
	_, a, _ := machines(t)
	a.m.Use()
	first := a.c.NewSync(false, testLimit)
	if err := first.Before(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.write(body, lines+"only here\n")
	a.killed("committed")
	a.git("reset", "-q", "--hard", "HEAD~1")
	a.killed("merge")
	said := strings.Join(first.Notes(), "\n") + a.command(false, nil)
	contains(t, said, body+" has a text that was never shared")
	a.quiet(nil)
}

// TestSyncRestoresAConflictOfGit: it came back once with the markers of git, which are not in the commit.
func TestSyncRestoresAConflictOfGit(t *testing.T) {
	_, a, _ := machines(t)
	a.write(body, "mine\n<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	a.git("add", ".")
	a.byHand()
	for range 2 {
		a.git("rm", "-r", "-q", "-f", plan)
		contains(t, a.command(false, nil), back)
		contains(t, a.command(false, nil), "Edit "+a.path(body))
		contains(t, a.read(body), "mine", "<<<<<<< HEAD")
		a.write(body, a.read(body)+"more\n") // not settled yet
		contains(t, a.command(false, nil), "Edit "+a.path(body))
	}
}

// TestSyncKeepsTheBodyOfAKeptRecord: somebody deleted the ticket for everyone while its record changed here.
func TestSyncKeepsTheBodyOfAKeptRecord(t *testing.T) {
	r, a, b := machines(t)
	deleteForEveryone(r, plan+"tickets/T1.json", body)
	a.write(plan+"tickets/T1.json", `{"state": "done"}`)
	contains(t, a.command(false, nil), body+" was deleted in the plan repo", "agi kept both")
	arrived(t, a, b, lines)
}

// TestSyncOfADroppedLargeFile: agi refused the commit, and the person undid it.
func TestSyncOfADroppedLargeFile(t *testing.T) {
	for name, undo := range map[string]func(a *machine){
		"reset": func(a *machine) { a.git("reset", "-q", "--hard", "HEAD~1") },
		"amend": func(a *machine) {
			a.git("rm", "-q", "--cached", plan+"tickets/T7.json")
			a.git("commit", "-q", "--amend", "--allow-empty", "-m", "by hand")
			_ = os.Remove(a.path(plan + "tickets/T7.json"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := machines(t)
			a.write(plan+"tickets/T7.json", strings.Repeat(" ", 12<<20)+"{}")
			a.git("add", ".")
			a.byHand()
			contains(t, a.command(false, nil), "larger than 10 MiB")
			undo(a)
			contains(t, a.command(false, nil), "tickets/T7.json has a text that was never shared")
			a.quiet(func() { a.write(body, lines+"mine\n") })
			arrived(t, a, b, lines+"mine\n")
		})
	}
}

// TestSyncKeepsTheRecordOfAConflict: somebody deleted the ticket while its body had a conflict here.
func TestSyncKeepsTheRecordOfAConflict(t *testing.T) {
	r, a, b := machines(t)
	both(a, b, body, "yours\n", "mine\n")
	contains(t, b.command(false, nil), body)
	deleteForEveryone(r, plan+"tickets/T1.json")
	contains(t, b.command(false, nil), "tickets/T1.json was deleted in the plan repo", "Settle that first")
	b.write(body, "ours\n")
	contains(t, b.command(false, nil), "agi kept both")
	arrived(t, b, a, "ours\n")
}

// TestSyncNamesADroppedConflict: the text of this machine was only in the file with the markers.
func TestSyncNamesADroppedConflict(t *testing.T) {
	for name, do := range map[string]func(b *machine){
		"reset":           func(b *machine) { b.git("reset", "-q", "--hard") },
		"reset to before": func(b *machine) { b.git("reset", "-q", "--hard", "HEAD~1") },
		"reset and edit": func(b *machine) {
			b.git("reset", "-q", "--hard", "HEAD~1")
			b.write(body, b.read(body)+"more\n")
		},
		"checkout":         func(b *machine) { b.git("checkout", "-q", "HEAD", "--", body) },
		"the body deleted": func(b *machine) { _ = os.Remove(b.path(body)) },
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := machines(t)
			both(a, b, body, strings.Replace(lines, "two", "yours", 1), strings.Replace(lines, "two", "mine", 1))
			contains(t, b.command(false, nil), body)
			do(b)
			said := b.command(false, nil)
			contains(t, said, body+" had a conflict")
			_, id, _ := strings.Cut(said, " cat-file -p ")
			id, _, _ = strings.Cut(id, " ")
			contains(t, b.git("cat-file", "-p", id), "mine", "yours")
			b.quiet(nil)
			b.clean()
		})
	}
	t.Run("a new body", func(t *testing.T) {
		_, a, b := machines(t)
		const other = plan + "tickets/T2"
		a.write(other+".json", "{}\n")
		b.write(other+".json", "{}\n")
		both(a, b, other+".md", "yours\n", "mine\n")
		contains(t, b.command(false, nil), other+".md")
		_ = os.RemoveAll(b.path(plan))
		contains(t, b.command(false, nil), back)
		_ = os.Remove(b.path(other + ".md"))
		contains(t, b.command(false, nil), " had a conflict")
		b.quiet(nil)
	})
}

// TestSyncAfterAPullByHand: the deletions that came with it were not made here.
func TestSyncAfterAPullByHand(t *testing.T) {
	_, a, b := machines(t)
	a.quiet(func() { _ = os.Remove(a.path(body)); _ = os.Remove(a.path("sprints/roadmap.md")) })
	b.write(plan+"tickets/T2.json", "{}\n")
	b.git("add", ".")
	b.git("commit", "-q", "-m", "by hand")
	b.online("fetch", "-q", "origin")
	b.git("merge", "-q", "--no-edit", "refs/remotes/origin/main")
	b.quiet(nil)
}

// TestSyncAfterAResetToBeforeTheSettings: the branch has no plan-repo.json, and files are there already.
func TestSyncAfterAResetToBeforeTheSettings(t *testing.T) {
	_, a, b := machines(t)
	a.git("reset", "-q", "--hard", "HEAD~2")
	a.write(plan+"tickets/T1.json", "{}\n")
	a.write(body, lines+"mine\n")
	a.write(plan+"tickets/T2.json", "{}\n")
	contains(t, a.command(false, nil), body+" was changed on this machine and in the plan repo")
	a.write(body, lines+"mine\n")
	a.quiet(nil)
	arrived(t, a, b, lines+"mine\n")
	if b.read(plan+"tickets/T2.json") == "" {
		t.Error("the new ticket did not arrive")
	}
}

// TestSyncNamesAFileInTheWayOfARebase: agi asks for a rebase, which git does not start while a file is in its way.
func TestSyncNamesAFileInTheWayOfARebase(t *testing.T) {
	_, a, b := machines(t)
	a.quiet(func() { a.write(plan+"plan.json", `{"title": "theirs"}`) })
	b.write("README.md", "read me\n")
	a.write("README.md", "read me\n")
	a.git("add", "README.md")
	a.byHand()
	a.quiet(nil)
	b.write(plan+"plan.json", `{"title": "ours"}`)
	contains(t, b.command(false, nil), "Move "+b.path("README.md")+" out of the clone")
	_ = os.Remove(b.path("README.md"))
	contains(t, b.command(false, nil), "git rebase --autostash origin/main")
	if _, err := b.c.Git(t.Context(), "rebase", "--autostash", "origin/main"); err == nil || strings.Contains(err.Error(), "untracked") {
		t.Errorf("the rebase did not come to the conflict: %v", err)
	}
}

// TestSyncNamesWhatWasStagedMeanwhile: agi was killed while a new version came in, and the person went on.
func TestSyncNamesWhatWasStagedMeanwhile(t *testing.T) {
	for _, point := range []string{"next", "index", "branch"} {
		for _, deleted := range []bool{false, true} {
			t.Run(fmt.Sprint(point, deleted), func(t *testing.T) {
				r, a, b := machines(t)
				b.quiet(nil)
				if deleted {
					deleteForEveryone(r, body)
				} else {
					a.quiet(func() { a.write(body, lines+"theirs\n") })
				}
				b.killed(point)
				b.write(body, "mine\n")
				b.git("add", body)
				_ = os.Remove(b.path(body))
				contains(t, b.command(false, nil), body+" has a new version from the plan repo", "cat-file -p ")
				b.quiet(nil)
			})
		}
	}
}

// TestSyncLeavesADeletedBodyDeleted: the record stays, so the body was meant, also when the record changed here.
func TestSyncLeavesADeletedBodyDeleted(t *testing.T) {
	r, a, b := machines(t)
	b.quiet(nil)
	deleteForEveryone(r, body)
	b.write(plan+"tickets/T1.json", `{"state": "done"}`)
	b.quiet(nil)
	a.quiet(nil)
	for _, m := range []*machine{a, b} {
		if got := m.read(body); got != "" {
			t.Errorf("%s: the body is back: %q", m.m.Name, got)
		}
	}
}

// TestSyncNamesADroppedTextThatItDoesNotShare: it is still on the disk, but nothing would name it once it is gone.
func TestSyncNamesADroppedTextThatItDoesNotShare(t *testing.T) {
	const page, record = "sprints/new.md", plan + "tickets/T7"
	t.Run("page", func(t *testing.T) {
		_, a, _ := machines(t)
		a.write(page, "a page\n")
		a.git("add", page)
		a.byHand()
		_ = a.command(true, nil)
		a.git("reset", "-q", "HEAD~1")
		contains(t, a.command(true, nil), page+" has a text that was never shared", page+" is a new page")
	})
	t.Run("body", func(t *testing.T) {
		_, a, _ := machines(t)
		_ = a.command(true, func() { a.write(record+".json", "{}"); a.write(record+".md", "a body\n") })
		a.git("reset", "-q", "HEAD~1")
		_ = os.Remove(a.path(record + ".json"))
		contains(t, a.command(true, nil), record+".md has a text that was never shared", record+".json has a text that was never shared")
	})
	t.Run("shared again", func(t *testing.T) {
		_, a, _ := machines(t)
		_ = a.command(true, func() { a.write(record+".json", "{}"); a.write(record+".md", "a body\n") })
		a.git("reset", "-q", "HEAD~1")
		if said := a.command(true, nil); strings.Contains(said, "never shared") {
			t.Error(said)
		}
	})
}

// TestSyncSettlesAConflictThatNoCommitHas: agi said that the text of this machine was gone, after it was settled.
func TestSyncSettlesAConflictThatNoCommitHas(t *testing.T) {
	_, a, _ := machines(t)
	const name = plan + "tickets/T7"
	a.write(name+".json", "{}")
	a.write(name+".md", "mine\n<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	a.git("add", ".")
	a.byHand()
	a.git("rm", "-r", "-q", "-f", plan)
	contains(t, a.command(false, nil), back, "Edit "+a.path(name+".md"))
	a.write(name+".md", "settled\n")
	a.quiet(nil)
}

// TestSyncNamesAConflictThatAnotherReplaced: the person deleted the plan with an open conflict, and then a newer
// text that has one too.
func TestSyncNamesAConflictThatAnotherReplaced(t *testing.T) {
	_, a, b := machines(t)
	both(a, b, body, "yours\n", "mine\n")
	contains(t, b.command(false, nil), body)
	b.git("rm", "-r", "-q", "-f", plan)
	b.byHand()
	b.write(plan+"tickets/T1.json", "{}\n")
	b.write(body, "another\n<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	b.git("add", ".")
	b.byHand()
	b.git("rm", "-r", "-q", "-f", plan)
	b.byHand()
	contains(t, b.command(false, nil), body+" had a conflict", "cat-file -p")
	contains(t, b.read(body), "another")
}

// TestSyncOfAPlanInTwoSpellings: agi gave only one of the files its known name, and its advice went in a circle.
func TestSyncOfAPlanInTwoSpellings(t *testing.T) {
	_, a, b := machines(t)
	if _, err := os.Lstat(a.path("PLANS")); err == nil {
		t.Skip("this disk ignores case")
	}
	const other = "plans/12-2026/Shop/"
	a.git("mv", plan+"tickets", plan+"Tickets")
	a.git("mv", strings.TrimSuffix(plan, "/"), strings.TrimSuffix(other, "/"))
	a.byHand()
	a.write(body, "a stray text\n")
	a.git("add", ".")
	a.byHand()
	for range 3 { // as the message says
		if at := becauRE.FindStringSubmatch(a.command(false, nil)); at != nil {
			a.git("rm", "-r", "-q", "-f", at[1])
			a.byHand()
		}
	}
	a.quiet(nil)
	b.quiet(nil)
	if got := b.read(other + "tickets/T1.md"); got != lines {
		t.Errorf("the body is %q", got)
	}
}

// TestSyncNamesAConflictThatAMergeReplaced: the person merged by hand what agi had not taken in yet.
func TestSyncNamesAConflictThatAMergeReplaced(t *testing.T) {
	_, a, b := machines(t)
	both(a, b, body, "yours\n", "mine\n")
	contains(t, b.command(false, nil), body)
	b.git("checkout", "HEAD", "--", body)
	a.quiet(func() { a.write(body, "newer\n") })
	b.online("fetch", "-q", "origin")
	b.git("merge", "-q", "--ff-only", "origin/main")
	contains(t, b.command(false, nil), body+" had a conflict", "cat-file -p")
}

// TestSyncKeepsAConflictUntilItsNewTextIsShared: agi forgot the text of this machine as soon as there was a new one.
func TestSyncKeepsAConflictUntilItsNewTextIsShared(t *testing.T) {
	open := func(t *testing.T) *machine {
		_, a, b := machines(t)
		both(a, b, body, "yours\n", "mine\n")
		contains(t, b.command(false, nil), body)
		return b
	}
	for name, text := range map[string]string{"large": strings.Repeat("a long line\n", 100_000), "binary": "\xff\x00"} {
		t.Run(name, func(t *testing.T) {
			b := open(t)
			b.write(body, text)
			contains(t, b.command(false, nil), body, "not shared")
			_ = os.Remove(b.path(body))
			contains(t, b.command(false, nil), body+" had a conflict", "cat-file -p")
		})
	}
	t.Run("refused", func(t *testing.T) {
		b := open(t)
		planrepo.OnlySteps(t)
		planrepo.BeforeCommit(1, "no", func(context.Context, *planrepo.Clone, []planrepo.CommitFile) error { return errors.New("refused") })
		contains(t, b.command(false, func() { b.write(body, "new\n") }), "refused")
		planrepo.OnlySteps(t)
		b.git("checkout", "--", body)
		contains(t, b.command(false, nil), body+" had a conflict", "cat-file -p")
	})
	for _, point := range []string{"committed", "merge"} {
		t.Run("settled and killed at "+point, func(t *testing.T) {
			b := open(t)
			b.write(body, "new\n")
			if point == "merge" {
				b.git("add", body)
				b.byHand()
			}
			b.killed(point)
			b.quiet(nil)
			if left := b.git("for-each-ref", "refs/agi/open"); left != "" {
				t.Errorf("still open: %s", left)
			}
		})
	}
}

// TestSyncNamesATextThatOnlyAConflictOfGitHas: git stash pop left it in the index, and the person deleted the file.
func TestSyncNamesATextThatOnlyAConflictOfGitHas(t *testing.T) {
	for _, gone := range []string{body, strings.TrimSuffix(plan, "/")} {
		t.Run(gone, func(t *testing.T) {
			_, a, _ := machines(t)
			a.write(body, "stashed\n")
			id := strings.TrimSpace(a.git("stash", "create"))
			a.git("checkout", "--", body)
			a.quiet(func() { a.write(body, "newer\n") })
			if _, err := a.c.Git(t.Context(), "stash", "apply", id); err == nil {
				t.Fatal("no conflict")
			}
			contains(t, a.command(false, nil), "Edit "+a.path(body))
			_ = os.RemoveAll(a.path(gone))
			contains(t, a.command(false, nil), body+" had a conflict of git", "cat-file -p")
		})
	}
}

// TestSyncOfABinaryFileThatBothChanged: git does not merge these, and agi showed only that it had failed.
func TestSyncOfABinaryFileThatBothChanged(t *testing.T) {
	_, a, b := machines(t)
	for i, m := range []*machine{a, b} {
		m.write("logo.png", fmt.Sprint("\x00", i))
		m.git("add", "logo.png")
		m.byHand()
	}
	a.quiet(nil)
	contains(t, b.command(false, nil), "logo.png was changed on this machine and in the plan repo", "git rebase")
}

// TestSyncNamesADroppedTextOnceItsFileIsGone: it was in the file when agi looked, but agi could not commit it.
func TestSyncNamesADroppedTextOnceItsFileIsGone(t *testing.T) {
	refuse := func(t *testing.T, a *machine) string {
		planrepo.OnlySteps(t)
		planrepo.BeforeCommit(1, "no", func(context.Context, *planrepo.Clone, []planrepo.CommitFile) error { return errors.New("refused") })
		said := a.command(false, nil)
		contains(t, said, "refused")
		planrepo.OnlySteps(t)
		return said
	}
	for name, stop := range map[string]func(t *testing.T, a *machine) string{
		"refused": refuse,
		"killed":  func(_ *testing.T, a *machine) string { a.killed("named"); return "" },
		"a record is gone": func(t *testing.T, a *machine) string {
			_ = os.Remove(a.path(plan + "plan.json"))
			return refuse(t, a)
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, _ := machines(t)
			_ = a.command(true, func() { a.write(body, lines+"precious\n") })
			a.git("reset", "-q", "HEAD~1")
			said := stop(t, a)
			_ = os.Remove(a.path(body))
			contains(t, said+a.command(false, nil), body+" has a text that was never shared")
		})
	}
	t.Run("committed again", func(t *testing.T) {
		_, a, b := machines(t)
		_ = a.command(true, func() { a.write(body, lines+"precious\n") })
		a.git("reset", "-q", "HEAD~1")
		a.quiet(nil)
		arrived(t, a, b, lines+"precious\n")
	})
}

// TestSyncOfAConflictThatIsSettledAndChanged: the second commit of one command forgot the conflict once more.
func TestSyncOfAConflictThatIsSettledAndChanged(t *testing.T) {
	_, a, b := machines(t)
	both(a, b, body, "yours\n", "mine\n")
	contains(t, b.command(false, nil), body)
	b.write(body, "settled\n")
	b.quiet(func() { b.write(body, lines) })
	arrived(t, b, a, lines)
}

// TestSyncOfAFileThatLeftTheIndex: git names it twice then, as deleted and as untracked.
func TestSyncOfAFileThatLeftTheIndex(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		for _, args := range [][]string{{"rm", "-q", "-f"}, {"rm", "-q", "--cached"}} {
			t.Run(fmt.Sprint(conflict, args), func(t *testing.T) {
				_, a, b := machines(t)
				if conflict {
					both(a, b, body, "yours\n", "mine\n")
					contains(t, b.command(false, nil), body)
				}
				b.git(append(args, body)...)
				b.write(body, lines+"new\n")
				b.quiet(nil)
				arrived(t, b, a, lines+"new\n")
			})
		}
	}
}

// TestSyncNamesADroppedTextWhenAnotherFileIsCommitted: agi holds its file back, and commits something else.
func TestSyncNamesADroppedTextWhenAnotherFileIsCommitted(t *testing.T) {
	t.Run("damaged meanwhile", func(t *testing.T) {
		_, a, _ := machines(t)
		_ = a.command(true, func() { a.write(body, lines+"precious\n") })
		a.git("reset", "-q", "HEAD~1")
		a.write(plan+"tickets/T5.json", "{}")
		planrepo.SetAt(t, func(at, _ string) error {
			if at == "named" {
				a.write(body, lines+"precious\n\x00")
			}
			return nil
		})
		said := a.command(true, nil)
		planrepo.SetAt(t, func(string, string) error { return nil })
		_ = os.Remove(a.path(body))
		contains(t, said+a.command(true, nil), body+" has a text that was never shared")
	})
	t.Run("cherry-pick", func(t *testing.T) {
		_, a, _ := machines(t)
		fence := func(line string) string { return "```\n" + line + "\n```\n" }
		a.quiet(func() { a.write(body, fence("old")) })
		_ = a.command(true, func() { a.write(body, fence("precious")) })
		dropped := strings.TrimSpace(a.git("rev-parse", "HEAD"))
		a.git("reset", "-q", "--hard", "HEAD~1")
		a.write(body, fence("other"))
		a.git("add", body)
		a.byHand()
		if _, err := a.c.Git(t.Context(), "cherry-pick", "-n", dropped); err == nil {
			t.Fatal("no conflict")
		}
		said := a.command(true, func() { a.write(plan+"tickets/T5.json", "{}") })
		a.git("reset", "-q", "--hard")
		contains(t, said+a.command(true, nil), body+" has a text that was never shared")
	})
}
