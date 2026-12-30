package restore_test

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestSyncRestoresUnpushedText: what a commit by hand deleted comes back as it was right before, not as the plan
// repo has it.
func TestSyncRestoresUnpushedText(t *testing.T) {
	edited := strings.Replace(Lines, "one", "ONE", 1)
	for name, test := range map[string]struct {
		remove func(a *Machine)
		want   string // the body afterwards, edited when empty
	}{
		"one commit": {remove: func(a *Machine) {
			a.Git("rm", "-q", "-r", Plan)
			a.ByHand()
		}},
		"several commits": {remove: func(a *Machine) {
			for _, name := range []string{"tickets/T1.md", "tickets/T9.json", "tickets/T1.json", "tickets/T9.md", "plan.json"} {
				a.Git("rm", "-q", Plan+name)
				a.ByHand()
			}
		}},
		"edited by hand before": {remove: func(a *Machine) {
			a.Write(Body, strings.Replace(edited, "three", "THREE", 1))
			a.Git("commit", "-q", "-a", "-m", "by hand")
			a.Git("rm", "-q", "-r", Plan)
			a.ByHand()
		}, want: strings.Replace(edited, "three", "THREE", 1)},
		"deleted twice": {remove: func(a *Machine) {
			a.Git("rm", "-q", "-r", Plan)
			a.ByHand()
			a.Git("revert", "--no-edit", "HEAD")
			a.Write(Body, strings.Replace(edited, "two", "TWO", 1))
			a.Git("commit", "-q", "-a", "-m", "by hand")
			a.Git("rm", "-q", "-r", Plan)
			a.ByHand()
		}, want: strings.Replace(edited, "two", "TWO", 1)},
		"kept on the disk with an edit": {remove: func(a *Machine) {
			a.Git("rm", "-q", "-r", "--cached", Plan)
			a.ByHand()
			a.Write(Body, strings.Replace(edited, "seven", "SEVEN", 1))
		}, want: strings.Replace(edited, "seven", "SEVEN", 1)},
		"written again by an editor": {remove: func(a *Machine) {
			a.Git("rm", "-q", "-r", Plan)
			a.ByHand()
			a.Write(Body, strings.Replace(edited, "seven", "SEVEN", 1))
			a.Write("sprints/roadmap.md", "not committed\n")
		}, want: strings.Replace(edited, "seven", "SEVEN", 1)},
		"an old text written again by an editor": {remove: func(a *Machine) {
			a.Git("rm", "-q", "-r", Plan)
			a.ByHand()
			a.Write(Body, strings.Replace(Lines, "seven", "SEVEN", 1))
		}, want: strings.Replace(edited, "seven", "SEVEN", 1)},
		"the whole plan repo": {remove: func(a *Machine) {
			a.Git("rm", "-q", "-r", ".")
			a.ByHand()
		}},
	} {
		for _, ahead := range []bool{false, true} { // whether the plan repo has a change to merge as well
			t.Run(fmt.Sprintf("%s, merge %v", name, ahead), func(t *testing.T) {
				_, a, b := Machines(t)
				Unpushed(a)
				test.remove(a)
				want := test.want
				if want == "" {
					want = edited
				}
				if ahead {
					b.Quiet(func() { b.Write(Body, strings.Replace(Lines, "five", "FIVE", 1)) })
					want = strings.Replace(want, "five", "FIVE", 1)
				}
				said := a.Command(false, nil)
				if name != "kept on the disk with an edit" {
					Contains(t, said, BroughtBack)
				}
				Arrived(t, a, b, want)
				if b.Read(Plan+"tickets/T9.md") != "nine\n" || b.Read(Plan+"tickets/T9.json") == "" {
					t.Error("the new ticket is gone")
				}
			})
		}
	}
}

// TestSyncRestoresWithoutPush: also a command that does not push, or cannot, brings the text back.
func TestSyncRestoresWithoutPush(t *testing.T) {
	_, a, _ := Machines(t)
	Unpushed(a)
	a.Git("rm", "-q", "-r", Plan)
	a.ByHand()
	Contains(t, a.Command(true, nil), BroughtBack)
	if got := a.Read(Body); !strings.HasPrefix(got, "ONE\n") {
		t.Errorf("the body is %q", got)
	}
	a.Clean()
}

// TestSyncRestoresFromAMerge: a merge by hand deleted the plan, whose body two branches had changed.
func TestSyncRestoresFromAMerge(t *testing.T) {
	for name, test := range map[string]struct {
		main, side string
		deleted    bool // each branch deleted the plan itself, not the merge
	}{
		"one side changed":           {Lines, strings.Replace(Lines, "seven", "SEVEN", 1), false},
		"both changed":               {strings.Replace(Lines, "one", "ONE", 1), strings.Replace(Lines, "seven", "SEVEN", 1), false},
		"both changed, then deleted": {strings.Replace(Lines, "one", "ONE", 1), strings.Replace(Lines, "seven", "SEVEN", 1), true},
		"both changed one line":      {strings.Replace(Lines, "one", "mine", 1), strings.Replace(Lines, "one", "yours", 1), false},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := Machines(t)
			branch := a.Git("symbolic-ref", "--short", "HEAD")
			a.Git("switch", "-q", "-c", "side")
			for i, text := range []string{test.side, test.main} {
				if i == 1 {
					a.Git("switch", "-q", branch)
				}
				a.Write(Body, text)
				a.Write(fmt.Sprintf("sprints/%d.md", i), "x\n")
				a.Git("add", ".")
				a.ByHand()
				if test.deleted {
					a.Git("rm", "-q", "-r", Plan)
					a.ByHand()
				}
			}
			a.Git("merge", "-q", "--no-commit", "-s", "ours", "side")
			if !test.deleted {
				a.Git("rm", "-q", "-r", "-f", Plan)
			}
			a.ByHand()
			a.Git("branch", "-q", "-D", "side")
			said := a.Command(false, nil)
			Contains(t, said, BroughtBack)
			if strings.Contains(name, "one line") {
				Contains(t, said, "was changed on this machine and in the plan repo")
				got := a.Read(Body)
				Contains(t, got, "mine", "yours", "<<<<<<< this machine ", ">>>>>>> plan repo ")
				a.Quiet(func() { a.Write(Body, Lines+"settled\n") })
				Arrived(t, a, b, Lines+"settled\n")
				return
			}
			want := strings.Replace(Lines, "seven", "SEVEN", 1)
			if test.main != Lines {
				want = strings.Replace(want, "one", "ONE", 1)
			}
			Arrived(t, a, b, want)
		})
	}
}

// TestSyncRestoresAnOpenConflict: the commit has only the version of the plan repo, so the one of this machine
// must not go with the file.
func TestSyncRestoresAnOpenConflict(t *testing.T) {
	for _, byHand := range []bool{false, true} {
		t.Run(fmt.Sprint("commit ", byHand), func(t *testing.T) {
			_, a, b := Machines(t)
			b.Quiet(func() { b.Write(Body, strings.Replace(Lines, "one", "yours", 1)) })
			a.Write(Body, strings.Replace(Lines, "one", "mine", 1))
			Contains(t, a.Command(false, nil), "was changed on this machine and in the plan repo")
			before := a.Read(Body)
			Contains(t, before, "mine", "yours")
			if byHand {
				a.Git("rm", "-q", "-r", "-f", Plan)
				a.ByHand()
			} else if err := os.RemoveAll(a.Path(Plan)); err != nil {
				t.Fatal(err)
			}
			Contains(t, a.Command(false, nil), BroughtBack, "was changed on this machine and in the plan repo")
			if got := a.Read(Body); got != before {
				t.Errorf("the body is %q, want %q", got, before)
			}
			a.Quiet(func() { a.Write(Body, "settled\n") })
			Arrived(t, a, b, "settled\n")
			if out := a.Git("for-each-ref", "refs/agi/open"); out != "" {
				t.Errorf("a settled conflict is still kept: %s", out)
			}
			// What a person settled does not come back.
			a.Git("rm", "-q", "-r", Plan)
			a.ByHand()
			Contains(t, a.Command(false, nil), BroughtBack)
			Arrived(t, a, b, "settled\n")
		})
	}
}

// TestSyncAWholeCloneRemoved: all files are gone, also plan-repo.json.
func TestSyncAWholeCloneRemoved(t *testing.T) {
	_, a, b := Machines(t)
	Unpushed(a)
	for _, name := range []string{"plans", "sprints", planrepo.SettingsFile} {
		if err := os.RemoveAll(a.Path(name)); err != nil {
			t.Fatal(err)
		}
	}
	Contains(t, a.Command(false, nil), BroughtBack)
	if a.Read(planrepo.SettingsFile) == "" {
		t.Error("the settings are still gone")
	}
	Arrived(t, a, b, strings.Replace(Lines, "one", "ONE", 1))
}

// TestSyncIgnoresIgnoreFiles: such a file on one machine must not keep a record from the others without a word.
func TestSyncIgnoresIgnoreFiles(t *testing.T) {
	for _, file := range []string{".git/info/exclude", ".gitignore", Plan + ".gitignore"} {
		t.Run(file, func(t *testing.T) {
			_, a, b := Machines(t)
			a.Write(file, "E*.json\nT9*\n*.md\n*.txt\n.*\nprds/\n")
			said := a.Command(false, func() {
				a.Write(Plan+"progress/events/E1.json", "{}\n")
				a.Write(Plan+"tickets/T9.json", "{}\n")
				a.Write(Plan+"tickets/T9.md", "nine\n")
				a.Write(Plan+"notes.txt", "x")
				a.Write("prds/shop/new.md", "x")
			})
			if !strings.Contains(said, "prds/shop/new.md is a new page") && file != Plan+".gitignore" {
				t.Errorf("the command said %q", said)
			}
			b.Quiet(nil)
			if b.Read(Plan+"progress/events/E1.json") == "" || b.Read(Plan+"tickets/T9.json") == "" || b.Read(Plan+"tickets/T9.md") != "nine\n" {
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
		"too large":     {Plan + "tickets/T9.md", "100644", strings.Repeat("long line\n", 1_200_000), "Remove or rename", "was never shared"},
		"a link":        {Plan + "tickets/T9.json", "120000", "T1.json", "Remove or rename", "is a link"},
		"not JSON":      {Plan + "tickets/T9.json", "100644", "{", "Repair or delete", "is not valid JSON"},
		"a known link":  {Plan + "tickets/T1.json", "120000", "T9.json", "Remove or rename", "is a link"},
		"known, broken": {Plan + "tickets/T1.json", "100644", "{", "Repair or delete", "is not valid JSON"},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := Machines(t)
			from := filepath.Join(t.TempDir(), "file")
			WriteText(t, from, test.text, 0o644)
			id := a.Git("hash-object", "-w", "--no-filters", from)
			if test.file == Plan+"tickets/T9.md" {
				a.Write(Plan+"tickets/T9.json", "{}\n")
				a.Git("add", ".")
			}
			a.Git("update-index", "--add", "--cacheinfo", test.mode+","+id+","+test.file)
			a.ByHand()
			if test.mode == "100644" {
				a.Write(test.file, test.text)
			} else {
				_ = os.Remove(a.Path(test.file))
				a.Git("update-index", "--assume-unchanged", test.file)
			}
			Contains(t, a.Command(false, nil), test.says)
			a.Git("update-index", "--no-assume-unchanged", test.file)
			a.Git("rm", "-q", "-f", test.file)
			a.ByHand()
			Contains(t, a.Command(false, nil), test.file, test.note)
			Arrived(t, a, b, Lines)
			if got := b.Read(Plan + "tickets/T1.json"); got != "{}\n" {
				t.Errorf("T1.json is %q", got)
			}
			if test.file != Plan+"tickets/T1.json" && b.Read(test.file) != "" {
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
			_, a, b := Machines(t)
			a.Quiet(func() { a.Write(Body, Lines+"more\n") })
			for _, r := range renames {
				a.Git("mv", Plan+r[0], "plans/12-2026/x")
				a.Git("mv", "plans/12-2026/x", path.Join(Plan, r[1]))
			}
			a.ByHand()
			a.Git("rm", "-q", "-r", "plans")
			a.ByHand()
			Contains(t, a.Command(false, nil), BroughtBack)
			a.Quiet(nil)
			b.Quiet(nil)
			for _, m := range []*Machine{a, b} {
				m.Clean()
				if out := strings.ToLower(m.Git("ls-files", "plans")); strings.Count(out, "t1.json") != 1 || strings.Count(out, "t1.md") != 1 || strings.Count(out, "plan.json") != 1 {
					t.Errorf("%s has\n%s", m.M.Name, out)
				}
			}
		})
	}
}

// TestSyncOfAMisplacedRecord: under a folder with another case agi would not find the records.
func TestSyncOfAMisplacedRecord(t *testing.T) {
	_, a, b := Machines(t)
	a.Git("mv", Plan+"tickets", Plan+"x")
	a.Git("mv", Plan+"x", Plan+"Tickets")
	a.Git("mv", Plan+"plan.json", Plan+"x")
	a.Git("mv", Plan+"x", Plan+"Plan.json")
	a.ByHand()
	a.Write(Plan+"Tickets/T1.md", Lines+"edited\n")
	Contains(t, a.Command(false, nil), Plan+"plan.json has a name in which", "and 2 more")
	Arrived(t, a, b, Lines+"edited\n")
	if out := b.Git("ls-files", "plans"); out != Plan+"plan.json\n"+Plan+"tickets/T1.json\n"+Body {
		t.Errorf("the plan repo has\n%s", out)
	}
}

// TestSyncRestoresAConflictInFence: the markers may be inside a code fence.
func TestSyncRestoresAConflictInFence(t *testing.T) {
	fenced := func(word string) string { return "text\n```\n" + word + "\n```\nmore\n" }
	for name, remove := range map[string]func(a *Machine){
		"rm":     func(a *Machine) { _ = os.RemoveAll(a.Path(Plan)) },
		"git rm": func(a *Machine) { a.Git("rm", "-q", "-r", "-f", Plan) },
		"commit": func(a *Machine) { a.Git("rm", "-q", "-r", "-f", Plan); a.ByHand() },
	} {
		t.Run(name, func(t *testing.T) {
			_, a, b := Machines(t)
			a.Quiet(func() { a.Write(Body, fenced("old")) })
			b.Quiet(func() { b.Write(Body, fenced("yours")) })
			a.Write(Body, fenced("mine"))
			const open = "was changed on this machine and in the plan repo"
			Contains(t, a.Command(false, nil), open)
			remove(a)
			Contains(t, a.Command(false, nil), BroughtBack, open)
			Contains(t, a.Command(false, nil), open)
			Contains(t, a.Read(Body), "mine", "yours")
			b.Quiet(nil)
			if got := b.Read(Body); got != fenced("yours") {
				t.Errorf("the other machine got %q", got)
			}
			a.Quiet(func() { a.Write(Body, fenced("both")) })
			Arrived(t, a, b, fenced("both"))
		})
	}
}

// TestSyncRestoresStagedText: git add was the last that saw it.
func TestSyncRestoresStagedText(t *testing.T) {
	_, a, b := Machines(t)
	a.Write(Body, Lines+"staged\n")
	a.Write(Plan+"tickets/T9.json", "{}\n")
	a.Write(Plan+"tickets/T9.md", "nine\n")
	a.Write("sprints/new.md", "a page\n")
	a.Git("add", ".")
	for _, name := range []string{Plan, "sprints/new.md"} {
		if err := os.RemoveAll(a.Path(name)); err != nil {
			t.Fatal(err)
		}
	}
	Contains(t, a.Command(false, nil), BroughtBack, "sprints/new.md was deleted on this machine", "was never shared")
	Arrived(t, a, b, Lines+"staged\n")
	if b.Read(Plan+"tickets/T9.md") != "nine\n" || b.Read("sprints/new.md") != "" {
		t.Error("the wrong files arrived")
	}
}

// TestSyncRestoresAConflictOfGit: it came back once with the markers of git, which are not in the commit.
func TestSyncRestoresAConflictOfGit(t *testing.T) {
	_, a, _ := Machines(t)
	a.Write(Body, "mine\n<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	a.Git("add", ".")
	a.ByHand()
	for range 2 {
		a.Git("rm", "-r", "-q", "-f", Plan)
		Contains(t, a.Command(false, nil), BroughtBack)
		Contains(t, a.Command(false, nil), "Edit "+a.Path(Body))
		Contains(t, a.Read(Body), "mine", "<<<<<<< HEAD")
		a.Write(Body, a.Read(Body)+"more\n") // not settled yet
		Contains(t, a.Command(false, nil), "Edit "+a.Path(Body))
	}
}

// TestSyncRestoresAMisspelledRecord: agi never saw it under the name that it finds.
func TestSyncRestoresAMisspelledRecord(t *testing.T) {
	_, a, b := Machines(t)
	const dir = "plans/01-2027/shop/"
	a.Write(dir+"Tickets/T9.json", "{}\n")
	a.Write(dir+"Tickets/T9.md", "nine\n")
	a.Git("add", ".")
	a.ByHand()
	a.Git("rm", "-q", dir+"Tickets/T9.json")
	a.ByHand()
	Contains(t, a.Command(false, nil), BroughtBack)
	b.Quiet(nil)
	if b.Read(dir+"tickets/T9.json") == "" || b.Read(dir+"tickets/T9.md") != "nine\n" {
		t.Error("the ticket did not arrive")
	}
}

// TestSyncNamesFilesDeletedByHand: with what agi did, how to see the text, and the command to use instead. A file
// that the command itself removed is no news.
func TestSyncNamesFilesDeletedByHand(t *testing.T) {
	_, a, b := Machines(t)
	gone := func(names ...string) {
		for _, name := range names {
			if err := os.RemoveAll(a.Path(name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	gone(Plan + "tickets")
	Contains(t, a.Command(false, nil), "plan repo git.example.com/team/plans: "+Plan+"tickets/T1.json and 1 more had been deleted on this machine, and agi brought it back. "+
		`Do not delete files in the clone by hand. To remove a record for everyone, run agi run query --plan 12-2026/shop "DELETE FROM tickets WHERE id = 'T1'"`)
	b.Quiet(nil)

	head := a.Git("rev-parse", "--short=12", "HEAD")
	gone(Body, "sprints/roadmap.md")
	said := a.Command(true, nil)
	for name, instead := range map[string]string{
		Body:                 `To clear a body, run agi run query --plan 12-2026/shop "UPDATE tickets SET body = NULL WHERE id = 'T1'"`,
		"sprints/roadmap.md": "To remove a sprint page or the roadmap for everyone, run agi run sprint remove sprints/roadmap.md",
	} {
		Contains(t, said, fmt.Sprintf("%s was deleted on this machine, and agi deletes it for everyone. git -C %s show %s:%s still shows it. Do not delete files in the clone by hand. %s",
			name, a.C.Root, head, name, instead))
	}
	a.Quiet(nil)

	a.Quiet(func() { a.Write(Body, Lines); a.Write(Plan+"plan.md", Lines) })
	a.Quiet(func() { gone(Body) })
	b.Quiet(nil)
	if _, err := os.Stat(b.Path(Body)); err == nil {
		t.Error("the body is still there")
	}
	for i := range 12 {
		a.Write(fmt.Sprintf("%stickets/N%d.json", Plan, i), "{}\n")
		a.Write(fmt.Sprintf("%stickets/N%d.md", Plan, i), Lines)
	}
	a.Quiet(nil)
	for i := range 12 {
		gone(fmt.Sprintf("%stickets/N%d.md", Plan, i))
	}
	if said := a.Command(false, nil); strings.Count(said, "\n") != 10 || !strings.Contains(said, "2 more files were deleted on this machine") {
		t.Errorf("the messages are %s", said)
	}
}

// TestSyncOfALargeFileInAMisspelledFolder: agi refuses it as it is, and does not try to rename it.
func TestSyncOfALargeFileInAMisspelledFolder(t *testing.T) {
	_, a, _ := Machines(t)
	a.Write(Plan+"tickets/T7.json", strings.Repeat(" ", 12<<20)+"{}")
	a.Git("add", ".")
	a.ByHand()
	a.Git("mv", Plan+"tickets", Plan+"moving")
	a.Git("mv", Plan+"moving", Plan+"Tickets")
	a.ByHand()
	Contains(t, a.Command(false, nil), "larger than 10 MiB")
	a.Git("rm", "-q", a.Git("ls-files", ":(icase)"+Plan+"tickets/T7.json"))
	a.ByHand()
	Contains(t, a.Command(false, nil), "/T7.json was deleted on this machine")
	a.Quiet(nil)
}

// TestSyncOfAPlanInTwoSpellings: agi gave only one of the files its known name, and its advice went in a circle.
func TestSyncOfAPlanInTwoSpellings(t *testing.T) {
	_, a, b := Machines(t)
	if _, err := os.Lstat(a.Path("PLANS")); err == nil {
		t.Skip("this disk ignores case")
	}
	const other = "plans/12-2026/Shop/"
	a.Git("mv", Plan+"tickets", Plan+"Tickets")
	a.Git("mv", strings.TrimSuffix(Plan, "/"), strings.TrimSuffix(other, "/"))
	a.ByHand()
	a.Write(Body, "a stray text\n")
	a.Git("add", ".")
	a.ByHand()
	for range 3 { // as the message says
		if at := regexp.MustCompile(`because "([^"]+)"`).FindStringSubmatch(a.Command(false, nil)); at != nil {
			a.Git("rm", "-r", "-q", "-f", at[1])
			a.ByHand()
		}
	}
	a.Quiet(nil)
	b.Quiet(nil)
	if got := b.Read(other + "tickets/T1.md"); got != Lines {
		t.Errorf("the body is %q", got)
	}
}
