package planrepo_test

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

const usualSeeds = 4

var (
	randomSeed  = flag.Uint64("random.seed", 1, "the first seed of TestSyncRandom")
	randomSeeds = flag.Uint64("random.seeds", usualSeeds, "how many seeds TestSyncRandom runs")
	randomSteps = flag.Int("random.steps", 14, "how many random things happen for each seed")
)

// TestSyncRandom does random things in two clones, by hand and with agi, and checks the rules of restore.go after
// each sync. Every text that it writes has a word of its own, so it can find out where the text is now. Look at a
// failure with -run TestSyncRandom/<seed> -random.seed <seed> -random.seeds 1.
//
// Long runs with other seeds still find a known gap: a text is lost without a word when a person runs several git
// commands in the clone by hand that drop commits or staged texts (reset, amend, stash) and deletes the files too.
// The usual seeds do not get there. The findings of IPT-60 in the plan store have the steps.
func TestSyncRandom(t *testing.T) {
	began := time.Now()
	for seed := *randomSeed; seed < *randomSeed+*randomSeeds; seed++ {
		if *randomSeeds == usualSeeds && time.Since(began) > 10*time.Second {
			t.Logf("a slow machine: stopped before seed %d", seed)
			return
		}
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r, a, b := machines(t)
			w := &world{T: t, rnd: rand.New(rand.NewPCG(seed, 0)), r: r, owed: [2]map[string]bool{{}, {}}, seen: [2]map[string]bool{{}, {}}, records: map[string]bool{}, bodies: map[string]bool{}, gone: map[string]bool{}, alone: map[string]bool{}}
			w.m = [2]*machine{a, b}
			planrepo.OnlySteps(t)
			planrepo.BeforeCommit(1, "check", func(context.Context, *planrepo.Clone, []planrepo.CommitFile) error {
				if w.refuse {
					return errors.New("refused")
				}
				return nil
			})
			if seed%3 == 0 { // nobody sees the markers of a conflict in here
				a.quiet(func() { a.write(body, "```\n"+lines+"```\n") })
				b.quiet(nil)
			}
			for range *randomSteps {
				w.step(w.rnd.IntN(2))
				if t.Failed() {
					break
				}
			}
			for range 2 {
				for i := range w.m {
					if !t.Failed() {
						w.sync(i, false)
					}
				}
			}
			if !t.Failed() && a.git("rev-parse", "HEAD^{tree}") != b.git("rev-parse", "HEAD^{tree}") {
				t.Error("the two clones do not have the same files")
			}
			if t.Failed() {
				t.Logf("what happened:\n%s", strings.Join(w.log, "\n"))
			}
		})
	}
}

type world struct {
	*testing.T
	rnd     *rand.Rand
	r       *planrepotest.Repo
	m       [2]*machine
	words   int
	owed    [2]map[string]bool // the words that a machine wrote and that must be somewhere
	seen    [2]map[string]bool // the words that were in a commit that agi used, so agi has to name them
	records map[string]bool    // every record that the plan repo ever had, in lower case
	bodies  map[string]bool    // every body that it ever had
	gone    map[string]bool    // the bodies that somebody deleted, and perhaps not their records
	alone   map[string]bool    // the bodies whose record somebody deleted for everyone, or never committed
	refuse  bool               // the step before a commit fails
	beside  bool               // agi is at work and has the lock, for which a person's git does not ask
	moved   bool               // somebody moved a plan. agi brings only records back, with their bodies
	log     []string
}

func (w *world) say(format string, args ...any) { w.log = append(w.log, fmt.Sprintf(format, args...)) }

// git runs git as the person does. A command that has nothing to do may fail.
func (w *world) git(i int, args ...string) string {
	w.m[i].m.Use()
	if args[0] == "log" || args[0] == "diff" || args[0] == "grep" { // also what has a zero byte
		args = slices.Insert(slices.Clone(args), 1, "--text")
	}
	var out string
	var err error
	if w.beside {
		var data []byte
		data, err = exec.Command("git", append([]string{"-C", w.m[i].c.Root}, args...)...).Output()
		out = string(data)
	} else {
		out, err = w.m[i].c.Git(w.Context(), args...)
	}
	w.say("  %d$ git %.150s: %v", i, strings.Join(args, " "), err)
	return out
}

func (w *world) word(i int) string {
	w.words++
	word := fmt.Sprintf("word%dx", w.words)
	w.owed[i][word] = true
	return word
}

var wordRE = regexp.MustCompile(`word\d+x`)

// files are the paths below the folder of the plan repo of machine i that match.
func (w *world) files(i int, match func(name string) bool) (names []string) {
	root := w.m[i].c.Root
	_ = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Name() == ".git" {
			return fs.SkipDir
		}
		rel, _ := filepath.Rel(root, file)
		if rel = filepath.ToSlash(rel); !d.IsDir() && match(rel) {
			names = append(names, rel)
		}
		return nil
	})
	return names
}

func (w *world) pick(names ...string) string {
	if len(names) == 0 {
		return ""
	}
	return names[w.rnd.IntN(len(names))]
}

func isText(name string) bool { return strings.HasSuffix(name, ".md") }
func isRecord(name string) bool {
	return strings.HasPrefix(name, "plans/") && strings.HasSuffix(name, ".json")
}

// remove deletes files without git or with it. A text that git never saw is really gone then.
func (w *world) remove(i int, name string, how int) {
	m := w.m[i]
	gone := map[string]bool{}
	target, _ := os.Stat(m.path(name))
	below := func(file string) bool { // the case of a name may not matter on this disk
		for ; ; file = path.Dir(file) {
			if st, err := os.Stat(m.path(file)); err == nil && os.SameFile(st, target) {
				return true
			}
			if file == "." {
				return false
			}
		}
	}
	for _, file := range w.files(i, below) {
		if isRecord(file) && !json.Valid([]byte(w.git(i, "show", "HEAD:"+file))) {
			w.alone[strings.ToLower(strings.TrimSuffix(file, ".json")+".md")] = true // no version of it comes back
		}
		w.gone[strings.ToLower(file)] = w.gone[strings.ToLower(file)] || file == name || how == 0 || w.alone[strings.ToLower(file)] // perhaps it alone, so it stays so
		for _, word := range wordRE.FindAllString(m.read(file), -1) {
			gone[word] = true
		}
	}
	m.m.Use()
	index := ""
	if how == 0 {
		index = w.staged(i, ".") // git rm -f forgets the index too
	}
	known := index + w.git(i, "log", "-p", "-m", "HEAD") + w.git(i, "show", "--stat=1", "HEAD")
	for _, ref := range strings.Fields(w.git(i, "for-each-ref", "--format=%(objectname)", "refs/agi/open")) {
		known += w.git(i, "cat-file", "-p", ref)
	}
	for word := range gone {
		if !strings.Contains(known, word) && !w.seen[i][word] {
			delete(w.owed[0], word)
			delete(w.owed[1], word)
		}
	}
	if how == 0 {
		w.say("  %d$ rm -r %s", i, name)
		if name == "." {
			for _, dir := range []string{"plans", "sprints", planrepo.SettingsFile} {
				_ = os.RemoveAll(m.path(dir))
			}
			return
		}
		_ = os.RemoveAll(m.path(name))
		return
	}
	w.forget(i, name)
	w.git(i, "rm", "-r", "-q", "-f", name)
}

// staged are the texts in the index below name, also those of a conflict.
func (w *world) staged(i int, name string) (text string) {
	for _, line := range strings.Split(w.git(i, "ls-files", "-u", "--", name), "\n") {
		if f := strings.Fields(line); len(f) > 3 && f[2] != "1" {
			text += w.git(i, "cat-file", "-p", f[1])
		}
	}
	return text + w.git(i, "grep", "--cached", "-h", "word", "--", name)
}

// forget is for a git command that drops what is staged below name: a text that only the index had is gone then.
func (w *world) forget(i int, name string) {
	known := w.git(i, "log", "-p", "-m", "HEAD")
	for _, file := range w.files(i, func(string) bool { return true }) {
		known += w.m[i].read(file)
	}
	for _, word := range wordRE.FindAllString(w.staged(i, name), -1) {
		if !strings.Contains(known, word) {
			w.settledWords(word)
		}
	}
}

func (w *world) add(i int) {
	w.forget(i, ".")
	w.git(i, "add", ".")
	// A new text over the old one is an edit, also when the file was gone in between.
	for _, line := range strings.Split(w.git(i, "diff", "--cached", "--diff-filter=M", "HEAD"), "\n") {
		if strings.HasPrefix(line, "-") {
			w.settledWords(line)
		}
	}
}

func (w *world) edit(i int, name string) {
	m := w.m[i]
	word := w.word(i)
	text := m.read(name)
	if text == "" {
		w.settledWords(w.staged(i, name)) // this text comes in the place of that one
	}
	if record := strings.TrimSuffix(name, ".md") + ".json"; text == "" && (!strings.HasPrefix(name, "plans/") || m.read(record) != "") {
		w.settledWords(w.git(i, "show", "HEAD:"+name)) // it replaces that one
	}
	if w.git(i, "rev-list", "-1", "refs/agi/last", "^HEAD") == "" { // and the conflict that is not in the file any more
		for _, ref := range strings.Fields(w.git(i, "for-each-ref", "--format=%(objectname)", "refs/agi/open")) {
			for _, word := range wordRE.FindAllString(w.git(i, "cat-file", "-p", ref), -1) {
				if !strings.Contains(text, word) {
					w.settledWords(word)
				}
			}
		}
	}
	list := strings.SplitAfter(text, "\n")
	at := w.rnd.IntN(len(list))
	w.say("  %d$ write %s to line %d of %s", i, word, at, name)
	m.write(name, strings.Join(slices.Insert(list, at, word+"\n"), ""))
}

// meddle changes a file in the middle of the work of agi, or after agi was killed in it. Only then there is time
// to delete it again too: what comes and goes while one command runs is not for agi to see.
func (w *world) meddle(i int, killed bool) {
	name := w.pick(append(w.files(i, isText), body)...)
	w.say("  meanwhile")
	w.beside = true
	defer func() { w.beside = false }()
	w.edit(i, name)
	if w.rnd.IntN(3) == 0 {
		return
	}
	if w.rnd.IntN(4) == 0 {
		w.m[i].write(name, w.m[i].read(name)+"\x00") // agi cannot share it any more
	}
	w.forget(i, name)
	w.git(i, "add", name)
	if killed && w.rnd.IntN(2) == 0 {
		w.remove(i, name, 0)
	}
}

func (w *world) step(i int) {
	m := w.m[i]
	text := w.pick(w.files(i, isText)...)
	record := w.pick(w.files(i, isRecord)...)
	target := w.pick(text, record, path.Dir("x/"+plan), "plans/12-2026/shop", plan+"tickets", "sprints", ".")
	if target == "" || strings.HasPrefix(target, "x/") {
		target = "plans"
	}
	commit := func() {
		w.git(i, "commit", "-q", "-m", "by hand")
	}
	n := w.rnd.IntN(41)
	w.say("machine %d, step %d", i, n)
	w.lonely(i)
	switch n {
	case 0, 1, 2:
		if text == "" {
			text = body
		}
		w.edit(i, text)
	case 3:
		w.edit(0, body)
		w.edit(1, body)
	case 4:
		name := fmt.Sprintf("%stickets/T%d", plan, 2+w.rnd.IntN(4))
		m.write(name+".json", "{}\n")
		if w.rnd.IntN(3) > 0 {
			w.edit(i, name+".md")
		}
	case 5:
		page := fmt.Sprintf("sprints/%d.md", w.rnd.IntN(3))
		w.edit(i, page)
		w.git(i, "add", page) // only this one, or git forgets those that are staged and gone
	case 6:
		w.add(i)
	case 7, 8:
		w.add(i)
		commit()
	case 9:
		w.remove(i, target, 0)
	case 10:
		w.remove(i, target, 1)
	case 11, 12:
		w.remove(i, target, 1)
		commit()
	case 13: // a name that differs only in case, of a file or a folder
		name := w.pick(text, record, "plans/12-2026/shop", plan+"tickets")
		if name == "" {
			return
		}
		base := path.Base(name)
		other := strings.ToUpper(base[:1]) + base[1:]
		if other == base {
			other = strings.ToLower(base[:1]) + base[1:]
		}
		if w.alone[strings.ToLower(name)] {
			w.gone[strings.ToLower(name)] = true
		}
		w.git(i, "mv", name, "moving")
		w.git(i, "mv", "moving", path.Join(path.Dir(name), other))
		commit()
	case 14: // a merge that may lose the plan
		branch := strings.TrimSpace(w.git(i, "symbolic-ref", "--short", "HEAD"))
		w.add(i)
		commit()
		w.git(i, "branch", "-f", "side")
		w.edit(i, body)
		w.add(i)
		commit()
		w.git(i, "switch", "-q", "side")
		w.edit(i, body)
		w.add(i)
		commit()
		if w.rnd.IntN(2) == 0 {
			w.remove(i, plan[:len(plan)-1], 1)
			commit()
		}
		w.git(i, "switch", "-q", branch)
		w.git(i, "merge", "-q", "--no-commit", "-s", "ours", "side")
		w.remove(i, plan[:len(plan)-1], 1)
		commit()
		if w.git(i, "diff", "--name-only", "HEAD^1", "HEAD") == "" { // nothing was lost: the person chose one side
			w.settledWords(w.git(i, "diff", "side", "HEAD"))
		}
		w.git(i, "branch", "-D", "side")
	case 15: // a file that agi refuses, committed by hand
		name, mode, data := plan+"tickets/T7.json", "100644", "{"
		switch w.rnd.IntN(6) {
		case 0:
			mode, data = "120000", "T1.json"
		case 3:
			if w.rnd.IntN(2) == 0 {
				data = strings.Repeat("a long line\n", 1_000_000)
			}
		case 1:
			name = plan + "tickets/T1.json"
		case 2:
			name, data = plan+"tickets/T1.md", "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n"
		}
		from := filepath.Join(w.TempDir(), "file")
		writeText(w.T, from, data, 0o644)
		id := strings.TrimSpace(w.git(i, "hash-object", "-w", "--no-filters", from))
		w.add(i)
		commit()
		w.settledWords(m.read(name)) // another text replaces it
		w.git(i, "update-index", "--add", "--cacheinfo", mode+","+id+","+name)
		commit()
		w.git(i, "checkout", "-f", "HEAD", "--", name)
	case 16, 17:
		point := w.pick("named", "gone", "committed", "merge", "next", "removed", "file", "index", "branch")
		after := w.rnd.IntN(3)
		planrepo.SetAt(w.T, func(at, _ string) error {
			if at != point {
				return nil
			}
			if after--; after >= 0 {
				return nil
			}
			if n == 16 {
				return errors.New("killed at " + point)
			}
			if after == -1 {
				w.meddle(i, false)
			}
			return nil
		})
		m.m.Use()
		s := m.c.NewSync(w.rnd.IntN(2) == 0, testLimit)
		err := s.Before(w.Context())
		if err == nil || !strings.Contains(err.Error(), "killed") {
			err = errors.Join(err, s.After(w.Context()))
		}
		said := fmt.Sprint(err)
		if !strings.Contains(said, "killed") {
			said = strings.Join(append(s.Notes(), said), "\n")
		}
		if strings.Contains(said, "killed at") {
			w.say("  %d$ agi was killed at %s", i, point) // and nobody saw what it had to say
			if w.rnd.IntN(2) == 0 {
				w.meddle(i, true)
			}
		} else {
			w.named(i, said)
		}
		planrepo.SetAt(w.T, func(string, string) error { return nil })
	case 18: // what a person does who does not trust agi to fetch
		m.online("fetch", "-q", "origin")
		w.drops(i, func() {
			w.git(i, "merge", "-q", "--no-edit", "refs/remotes/origin/main")
			w.git(i, "merge", "--abort") // which may drop an edit that was not committed
		})
	case 19:
		w.forget(i, ".")
		w.git(i, "reset", "-q")
	case 20: // without git, to a name that is new or differs only in case
		to := w.pick("plans/12-2026/Shop", "plans/12-2026/store", "plans/01-2027/shop")
		if _, err := os.Lstat(m.path(to)); err != nil {
			_ = os.MkdirAll(filepath.Dir(m.path(to)), 0o755)
			w.moved = true
			w.say("  %d$ mv shop %s: %v", i, to, os.Rename(m.path("plans/12-2026/shop"), m.path(to)))
		}
	case 21: // something is only half there
		name, data := w.pick(record, planrepo.SettingsFile), "{"
		if text != "" && w.rnd.IntN(3) == 0 {
			var list []string // a conflict is settled, but agi cannot share it
			for _, line := range strings.SplitAfter(m.read(text), "\n") {
				if !strings.HasPrefix(line, "<<<<<<<") && !strings.HasPrefix(line, "=======") && !strings.HasPrefix(line, ">>>>>>>") {
					list = append(list, line)
				}
			}
			w.say("  %d$ write a zero byte to %s", i, text)
			m.write(text, strings.Join(list, "")+"\x00")
			return
		}
		if w.rnd.IntN(4) == 0 {
			name, data = plan+"tickets/T6.md", strings.Repeat("a long line\n", 1_000_000)
			m.write(plan+"tickets/T6.json", "{}\n")
		}
		if name != "" {
			w.say("  %d$ write %d bytes to %s", i, len(data), name)
			if name == planrepo.SettingsFile {
				_ = os.Remove(m.path(name))
				return
			}
			w.settledWords(m.read(name))
			m.write(name, data)
		}
	case 22, 23: // a commit goes away
		if w.git(i, "rev-list", "-1", "--skip=1", "HEAD") == "" {
			return // the first one
		}
		w.drops(i, func() {
			if n == 22 {
				w.git(i, "reset", "-q", "--hard", "HEAD~1")
				return
			}
			if w.git(i, "rev-list", "-1", "--merges", "HEAD", "^HEAD~1") == "" && w.rnd.IntN(2) == 0 {
				w.git(i, "checkout", "HEAD~1", "--", ".")
			}
			w.git(i, "commit", "-q", "-a", "--amend", "--allow-empty", "-m", "amended")
			// A file that the first commit had deleted and that is there again is an edit now.
			for _, line := range strings.Split(w.git(i, "diff", "--diff-filter=M", "HEAD~1", "HEAD"), "\n") {
				if strings.HasPrefix(line, "-") {
					w.settledWords(line)
				}
			}
		})
	case 24: // work set aside, and brought back over what came since
		w.drops(i, func() {
			id := strings.TrimSpace(w.git(i, "stash", "create"))
			if id == "" {
				return
			}
			w.git(i, "reset", "-q", "--hard")
			w.unread(i)
			w.git(i, "stash", "apply", id)
		})
	case 25: // somebody deletes a ticket for everyone, without agi
		w.deleteUpstream(plan + "tickets/T" + fmt.Sprint(1+w.rnd.IntN(3)))
	case 26, 27: // nobody reads what agi says, so a conflict stays open
		w.unread(i)
	case 28, 29: // somebody changes texts in the plan repo without agi
		w.upstream()
	case 30: // the files stay, but git forgets them
		if w.git(i, "rev-list", "-1", "--skip=1", "HEAD") != "" {
			w.drops(i, func() { w.git(i, "reset", "-q", "HEAD~1") })
		}
	case 31: // one file as it was in the last commit
		if text != "" {
			w.drops(i, func() { w.git(i, "checkout", "HEAD", "--", text) })
		}
	case 32: // the file stays, but git forgets it
		w.forget(i, target)
		w.git(i, "rm", "-r", "-q", "--cached", target)
	case 33: // a commit that went away comes back as changes
		w.drops(i, func() {
			w.git(i, "cherry-pick", "-n", w.pick("refs/agi/last", "HEAD@{1}", "refs/remotes/origin/main"))
		})
	default:
		w.sync(i, w.rnd.IntN(3) == 0)
	}
}

// unread is an agi command whose messages nobody follows. They do name texts, once.
func (w *world) unread(i int) {
	w.refuse = w.rnd.IntN(3) == 0
	w.named(i, w.m[i].command(w.rnd.IntN(3) == 0, func() {
		if w.rnd.IntN(3) == 0 {
			w.edit(i, w.pick(append(w.files(i, isText), body)...)) // the command itself writes too
		}
	}))
	w.refuse = false
}

// drops runs git commands that drop commits or files. agi knows what it committed or used itself. Any other text
// is gone when no commit and no file has it.
func (w *world) drops(i int, do func()) {
	all := func() string {
		known := w.git(i, "log", "-p", "-m", "HEAD") + w.git(i, "log", "-p", "-m", "refs/agi/last", "--")
		for _, ref := range strings.Fields(w.git(i, "for-each-ref", "--format=%(objectname)", "refs/agi/open")) {
			known += w.git(i, "cat-file", "-p", ref)
		}
		for _, name := range w.files(i, func(string) bool { return true }) {
			known += w.m[i].read(name)
		}
		return known
	}
	before := all() + w.git(i, "grep", "--cached", "-h", "word")
	own := w.git(i, "log", "-p", "-m", "--grep=^agi: ", "HEAD") // it knows these, also when it was killed after them
	do()
	after := own + all()
	for _, word := range wordRE.FindAllString(before, -1) {
		if !strings.Contains(after, word) {
			w.settledWords(word)
		}
	}
}

// upstream edits files in a clone that agi does not know, on one line of history or on two that it merges. A file
// that agi does not share is among them.
func (w *world) upstream() {
	w.say("someone edits upstream")
	a := w.r.A
	a.Use()
	a.Git("fetch", "-q", "origin", "main")
	a.Git("checkout", "-q", "-f", "--detach", "FETCH_HEAD")
	edit := func(name string, at int) {
		for _, now := range strings.Fields(a.Git("ls-tree", "-r", "--name-only", "HEAD")) {
			if strings.EqualFold(now, name) {
				name = now
			}
		}
		old, _ := a.TryGit("show", "HEAD:"+name)
		list := strings.SplitAfter(old, "\n")
		w.words++
		word := fmt.Sprintf("word%dx\n", w.words)
		w.say("  upstream: write %s to %s", strings.TrimSpace(word), name)
		a.Write(name, strings.Join(slices.Insert(list, min(at, len(list)-1), word), ""))
		a.Git("add", name)
		a.Git("commit", "-q", "-m", "by hand")
	}
	name := w.pick("sprints/roadmap.md", "README.md", body)
	if _, err := a.TryGit("cat-file", "-e", "HEAD:"+plan+"tickets/T1.json"); err != nil {
		name = "README.md"
	}
	start := strings.TrimSpace(a.Git("rev-parse", "HEAD"))
	edit(name, 0)
	if w.rnd.IntN(2) == 0 {
		one := strings.TrimSpace(a.Git("rev-parse", "HEAD"))
		a.Git("checkout", "-q", "-f", "--detach", start)
		edit(name, 100)
		if _, err := a.TryGit("merge", "-q", "--no-edit", one); err != nil {
			a.Git("reset", "-q", "--hard")
		}
	}
	a.Git("push", "-q", "origin", "HEAD:main")
}

func (w *world) deleteUpstream(ticket string) {
	w.say("someone deletes %s upstream", ticket)
	a := w.r.A
	a.Use()
	for _, args := range [][]string{{"fetch", "-q", "origin", "main"}, {"checkout", "-q", "-f", "--detach", "FETCH_HEAD"}} {
		a.Git(args...)
	}
	text := ""
	files := []string{ticket + ".json"}
	if w.rnd.IntN(2) == 0 {
		text, _ = a.TryGit("show", "HEAD:"+ticket+".md")
		files = append(files, ticket+".md")
		w.gone[strings.ToLower(ticket)+".md"] = true
	}
	if _, err := a.TryGit(append([]string{"rm", "-q", "--ignore-unmatch"}, files...)...); err != nil {
		w.Fatal(err)
	}
	if out, err := a.TryGit("commit", "-q", "-m", "by hand"); err != nil {
		w.say("  nothing to delete: %s", out)
		return
	}
	a.Git("push", "-q", "origin", "HEAD:main")
	w.settledWords(text)
	delete(w.records, strings.ToLower(ticket)+".json")
	w.alone[strings.ToLower(ticket)+".md"] = true
}

var (
	showRE  = regexp.MustCompile(`(?:show|cat-file -p) ([0-9a-f]{12,40}(?::\S+)?)`)
	refRE   = regexp.MustCompile(`checkout ([0-9a-f]{12}) -- (\S+), or ([0-9a-f]{12}) instead`)
	knownRE = regexp.MustCompile(`^plans/12-2026/[^/]+/(?:plan|tickets/[^/]+)\.json$`)
	pathRE  = regexp.MustCompile(`: ("?)([^" ]+)"? [a-z]`)
	becauRE = regexp.MustCompile(`because "([^"]+)"`)
)

// named takes note of the texts that a message tells the person where to find.
func (w *world) named(i int, said string) {
	w.say("  %d$ agi: %s", i, strings.ReplaceAll(said, w.m[i].c.Root, "<clone>"))
	for _, word := range wordRE.FindAllString(w.git(i, "log", "-p", "-m", "refs/agi/last", "--"), -1) {
		w.seen[i][word] = true
	}
	for _, at := range showRE.FindAllStringSubmatch(said, -1) {
		text := w.git(i, "show", at[1])
		if text == "" && strings.Contains(at[1], ":") {
			w.Errorf("the message names %s, which is not there", at[1])
		}
		w.settledWords(text)
	}
}

func (w *world) settledWords(text string) {
	for _, word := range wordRE.FindAllString(text, -1) {
		delete(w.owed[0], word)
		delete(w.owed[1], word)
	}
}

// lonely takes note of the bodies that a person has committed without their record.
func (w *world) lonely(i int) {
	files := strings.Fields(strings.ToLower(w.git(i, "ls-tree", "-r", "--name-only", "HEAD")))
	for _, name := range files {
		if isText(name) && !slices.Contains(files, strings.TrimSuffix(name, ".md")+".json") {
			w.alone[name] = true
		}
	}
}

// sync runs agi until it has nothing to ask of the person, who does what it says. Then it checks the rules.
func (w *world) sync(i int, noPush bool) {
	m := w.m[i]
	w.lonely(i)
	for try := 0; ; try++ {
		said := m.command(noPush, nil)
		w.named(i, said)
		if !w.follow(i, said) {
			break
		}
		if try == 12 {
			w.Errorf("machine %d is stuck: %s", i, said)
			return
		}
	}
	head := m.git("rev-parse", "HEAD")
	main := w.remote("rev-parse", "main")
	if said := m.command(noPush, nil); strings.Contains(said, back) {
		w.Errorf("machine %d brings something back again: %s", i, said)
	} else if now := m.git("rev-parse", "HEAD"); now != head {
		w.Errorf("machine %d does not come to rest: %s, then %s\n%s", i, head, now, said)
	}
	if now := w.remote("rev-parse", "main"); now != main {
		w.Errorf("machine %d pushed again: %s, then %s", i, main, now)
	}
	w.check(i)
}

func (w *world) remote(args ...string) string {
	w.r.A.Use()
	return w.r.A.Git(append([]string{"--git-dir=" + w.r.Remote}, args...)...)
}

// follow does what the message says. It is false when there was nothing to do.
func (w *world) follow(i int, said string) bool {
	m := w.m[i]
	did := false
	for _, line := range strings.Split(said, "\n") {
		name := ""
		if at := pathRE.FindStringSubmatch(line); at != nil {
			name = at[2]
		}
		var move string // the file that the message says to move, by its full path
		for _, word := range strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == ',' || r == ':' }) {
			if strings.HasPrefix(word, m.c.Root+string(filepath.Separator)) {
				move = strings.TrimSuffix(word, ".")
			}
		}
		switch {
		case strings.Contains(line, "Remove or rename that path"):
			w.remove(i, becauRE.FindStringSubmatch(line)[1], 1)
			w.git(i, "commit", "-q", "-m", "as told")
		case strings.Contains(line, "Remove or rename it in"):
			w.remove(i, name, 1)
			w.git(i, "commit", "-q", "-m", "as told")
		case strings.Contains(line, "Edit ") && strings.Contains(line, "keep the right text"), strings.Contains(line, "Settle it in"):
			var keep []string
			for _, text := range strings.SplitAfter(m.read(name), "\n") {
				if !strings.HasPrefix(text, "<<<<<<<") && !strings.HasPrefix(text, "=======") && !strings.HasPrefix(text, ">>>>>>>") {
					keep = append(keep, text)
				}
			}
			m.write(name, strings.Join(keep, ""))
		case strings.Contains(line, "Move that file out"), strings.Contains(line, "Move that away"), strings.Contains(line, "move it out of the clone"), strings.Contains(line, "out of the clone, then run"),
			strings.Contains(line, "Repair or delete"):
			if rel, err := filepath.Rel(m.c.Root, move); err == nil && move != "" {
				w.settledWords(m.read(filepath.ToSlash(rel))) // the person has it
			}
			w.alone[strings.ToLower(strings.TrimSuffix(name, ".json")+".md")] = true
			w.gone[strings.ToLower(name)] = true // it was damaged, and the person took the easy way
			if err := os.RemoveAll(move); err != nil || move == "" {
				w.Errorf("cannot do what it says: %s", line)
			}
		case strings.Contains(line, "Bring back the right one"):
			at := refRE.FindStringSubmatch(line)
			for _, commit := range []string{at[1], at[3]} {
				w.settledWords(w.git(i, "show", commit+":"+at[2]))
			}
			w.git(i, "checkout", at[1], "--", at[2])
		case strings.Contains(line, "run git rebase"):
			w.git(i, "rebase", "--autostash", "refs/remotes/origin/main")
			for range 20 {
				open := strings.Fields(w.git(i, "diff", "--name-only", "--diff-filter=U"))
				if len(open) == 0 && m.git("rev-parse", "--verify", "-q", "HEAD") != "" && !strings.Contains(w.git(i, "status"), "rebase in progress") {
					break
				}
				for _, file := range open {
					w.settledWords(m.read(file)) // the person has seen both
					w.git(i, "checkout", "--ours", "--", file)
				}
				w.git(i, "add", "-A")
				w.git(i, "rebase", "--continue")
			}
		case strings.Contains(line, "is not UTF-8 text, so"):
			m.write(name, strings.ReplaceAll(m.read(name), "\x00", ""))
		case strings.Contains(line, "is a new page"):
			w.git(i, "add", name)
		case strings.Contains(line, "is not valid JSON, so it is not shared"), strings.Contains(line, "describes no record"),
			strings.Contains(line, "MiB, so it is not shared"), strings.Contains(line, "bytes, so it is not shared"):
			w.settledWords(m.read(name))
			_ = os.Remove(m.path(name))
		case strings.Contains(line, "agi changed nothing"), strings.Contains(line, "keep changing"):
			w.Errorf("nobody knows what to do: %s", line)
			return false
		default:
			continue
		}
		w.say("  %d$ did as told: %s", i, strings.ReplaceAll(line, m.c.Root, "<clone>"))
		did = true
	}
	return did
}

// check holds the plan repo and machine i, which has just synced, against the rules.
func (w *world) check(i int) {
	have := map[string]bool{}
	w.r.A.Use()
	files := tar.NewReader(strings.NewReader(w.remote("archive", "main")))
	for {
		head, err := files.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			w.Fatal(err)
		}
		if head.Typeflag == tar.TypeSymlink {
			w.Errorf("the plan repo has the link %s", head.Name)
		}
		if head.Typeflag != tar.TypeReg {
			continue
		}
		data, err := io.ReadAll(files)
		if err != nil {
			w.Fatal(err)
		}
		have[strings.ToLower(head.Name)] = true
		if knownRE.MatchString(head.Name) && !json.Valid(data) {
			w.Errorf("the plan repo has %s, which is not JSON: %q", head.Name, data)
		}
		// Git's own markers are an example in a code fence, and in a file that agi does not share its author's.
		shared := strings.HasPrefix(head.Name, "plans/") || strings.HasPrefix(head.Name, "sprints/")
		if planrepo.HasConflictMarkers(string(data)) && shared || bytes.Contains(data, []byte("<<<<<<< this")) || bytes.Contains(data, []byte(">>>>>>> plan repo")) {
			w.Errorf("the plan repo has a conflict in %s:\n%s", head.Name, data)
		}
		if name := strings.ToLower(head.Name); knownRE.MatchString(name) {
			w.records[name] = true
		}
		if strings.HasPrefix(head.Name, "plans/") && isText(head.Name) {
			w.bodies[strings.ToLower(head.Name)] = true
		}
	}
	for name := range w.bodies {
		if !have[name] && (w.gone[name] || w.moved && w.alone[name]) {
			continue
		} else if !have[name] {
			w.Errorf("the body %s was deleted for everyone", name)
		} else if !have[strings.TrimSuffix(name, ".md")+".json"] && !w.alone[name] {
			w.Errorf("the body %s has no record", name)
		}
	}
	for name := range w.records {
		if !have[name] {
			w.Errorf("the record %s was deleted for everyone", name)
		}
	}
	known := w.remote("log", "-p", "-m", "--text", "main")
	for j := range w.m {
		for _, name := range w.files(j, func(string) bool { return true }) {
			known += w.m[j].read(name)
		}
	}
	known += w.git(i, "grep", "--cached", "-h", "word") // what agi does not share stays staged
	for word := range w.owed[i] {
		if !strings.Contains(known, word) {
			w.Errorf("%s is lost, which machine %d wrote", word, i)
		}
	}
	if left := w.files(i, func(name string) bool { return isRecord(name) }); len(left) == 0 {
		w.Error("the machine has no plan")
	}
}
