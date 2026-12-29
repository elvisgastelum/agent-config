package planrepo_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

const (
	plan  = "plans/12-2026/shop/"
	body  = plan + "tickets/T1.md"
	lines = "one\ntwo\nthree\nfour\nfive\nsix\nseven\n"
)

// machine is one side of a two-clone test.
type machine struct {
	*testing.T
	m *planrepotest.Clone
	c *planrepo.Clone
}

// testLimit is long, so that a busy machine does not end the syncs of tests that are not about the limit.
const testLimit = 5 * time.Minute

// machines gives two machines whose managed clones hold one plan with a ticket and its body.
func machines(t *testing.T) (r *planrepotest.Repo, a, b *machine) {
	r = planrepotest.New(t)
	r.A.Write(plan+"plan.json", "{}\n")
	r.A.Write(plan+"tickets/T1.json", "{}\n")
	r.A.Write(body, lines)
	r.A.Write("sprints/roadmap.md", lines)
	r.A.Commit("a plan")
	r.A.Git("push", "-q")
	return r, &machine{t, r.A, r.A.Connect(r).Clone}, &machine{t, r.B, r.B.Connect(r).Clone}
}

func (m *machine) path(name string) string { return filepath.Join(m.c.Root, filepath.FromSlash(name)) }
func (m *machine) write(name, text string) { m.Helper(); writeText(m.T, m.path(name), text, 0o644) }
func (m *machine) read(name string) string { m.Helper(); return readText(m.T, m.path(name)) }

// command is one agi command on the machine that does work. It returns what the sync said.
func (m *machine) command(noPush bool, work func()) string {
	m.Helper()
	m.m.Use()
	s := m.c.NewSync(noPush, testLimit)
	said := []string{}
	note := func(err error) {
		if err != nil {
			said = append(said, err.Error())
		}
	}
	note(s.Before(m.Context()))
	if work != nil {
		work()
	}
	note(s.After(m.Context()))
	return strings.Join(append(s.Notes(), said...), "\n")
}

// quiet is command for a sync that has nothing to say.
func (m *machine) quiet(work func()) {
	m.Helper()
	if said := m.command(false, work); said != "" {
		m.Fatalf("%s: %s", m.m.Name, said)
	}
}

func (m *machine) git(args ...string) string {
	m.Helper()
	m.m.Use()
	return strings.TrimSpace(mustGit(m.T, m.c, args...))
}

// online runs git as the person does, who may use every remote.
func (m *machine) online(args ...string) string {
	m.Helper()
	m.m.Use()
	return m.m.Git(append([]string{"-C", m.c.Root}, args...)...)
}

// clean checks that nothing waits on the machine and that no trace of a sync is left.
func (m *machine) clean() {
	m.Helper()
	if out := m.git("status", "--porcelain"); out != "" {
		m.Errorf("%s: git status:\n%s", m.m.Name, out)
	}
	if out := m.git("for-each-ref", "--format=%(refname)", "refs/agi"); out != "refs/agi/accepted\nrefs/agi/last" && out != "" {
		m.Errorf("%s: refs are left: %s", m.m.Name, out)
	}
	if left, _ := filepath.Glob(filepath.Join(m.c.Home, "sync-*")); len(left) > 0 {
		m.Errorf("%s: %v", m.m.Name, left)
	}
}

func contains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("%q is missing in:\n%s", p, text)
		}
	}
}

func TestSyncSharesChanges(t *testing.T) {
	_, a, b := machines(t)
	b.quiet(nil)
	a.quiet(func() {
		a.write(plan+"progress/events/E1.json", "{}\n")
		a.write(plan+"tickets/T2.json", "{}\n")
	})
	// b changes something else and has not fetched since: its push is rejected and tried again.
	b.m.Use()
	s := b.c.NewSync(false, testLimit)
	if err := s.Before(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b.read(plan+"tickets/T2.json") == "" {
		t.Fatal("the change of the other machine is missing")
	}
	a.quiet(func() { a.write(plan+"progress/events/E2.json", "{}\n") })
	b.m.Use()
	b.write(plan+"progress/events/E3.json", "{}\n")
	if err := s.After(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.quiet(nil)
	for _, m := range []*machine{a, b} {
		for _, e := range []string{"E1", "E2", "E3"} {
			if m.read(plan+"progress/events/"+e+".json") == "" {
				t.Errorf("%s lacks %s", m.m.Name, e)
			}
		}
		m.clean()
	}
	if out := a.git("log", "--merges", "--format=%h"); out != "" {
		t.Errorf("the history has merges: %s", out)
	}
	if out := a.git("log", "-1", "--format=%an <%ae> %B"); !strings.HasPrefix(out, "ben <ben@example.com> agi: ") {
		t.Errorf("last commit: %s", out)
	}
	before := a.git("rev-parse", "HEAD")
	a.quiet(nil)
	if after := a.git("rev-parse", "HEAD"); after != before {
		t.Error("a command that changed nothing made a commit")
	}
}

func TestSyncOffline(t *testing.T) {
	r, a, b := machines(t)
	away := r.Remote + ".away"
	if err := os.Rename(r.Remote, away); err != nil {
		t.Fatal(err)
	}
	for _, e := range []string{"E1", "E2"} {
		contains(t, a.command(false, func() { a.write(plan+"progress/events/"+e+".json", "{}\n") }), "could not reach the plan repo git.example.com/team/plans", "kept on this machine")
	}
	if err := os.Rename(away, r.Remote); err != nil {
		t.Fatal(err)
	}
	b.quiet(func() { b.write(plan+"progress/events/E3.json", "{}\n") })
	a.quiet(nil)
	b.quiet(nil)
	if b.read(plan+"progress/events/E1.json") == "" || b.read(plan+"progress/events/E2.json") == "" || a.read(plan+"progress/events/E3.json") == "" {
		t.Error("an offline change did not arrive")
	}
	a.clean()
}

func TestSyncNoPush(t *testing.T) {
	r, a, b := machines(t)
	b.quiet(func() { b.write(plan+"progress/events/E2.json", "{}\n") })
	remote := r.A.Git("ls-remote", r.URL())
	if said := a.command(true, func() { a.write(plan+"progress/events/E1.json", "{}\n") }); said != "" {
		t.Error(said)
	}
	if a.read(plan+"progress/events/E2.json") == "" {
		t.Error("a planning run does not fetch")
	}
	a.clean() // committed
	if now := r.A.Git("ls-remote", r.URL()); now != remote {
		t.Error("a planning run pushed")
	}
	a.quiet(nil)
	b.quiet(nil)
	if b.read(plan+"progress/events/E1.json") == "" {
		t.Error("the next command did not push")
	}
}

// both lets a and b change one file before either sees the change of the other, and a push first.
func both(a, b *machine, name, ofA, ofB string) {
	a.Helper()
	a.write(name, ofA)
	b.write(name, ofB)
	a.quiet(nil)
}

func swap(old, new string) string { return strings.Replace(lines, old+"\n", new+"\n", 1) }

func TestSyncMergesBodies(t *testing.T) {
	_, a, b := machines(t)
	both(a, b, body, swap("two", "two a"), swap("six", "six b"))
	b.quiet(nil)
	a.quiet(nil)
	for _, m := range []*machine{a, b} {
		contains(t, m.read(body), "two a", "six b")
		m.clean()
	}
	// Deleted on one side and changed on the other: the text stays.
	both(a, b, body, "", swap("one", "one b"))
	if err := os.Remove(a.path(body)); err != nil {
		t.Fatal(err)
	}
	contains(t, a.command(false, nil), body+" was deleted on this machine, and agi deletes it for everyone")
	contains(t, b.command(false, nil), body, "agi kept the changed file")
	a.quiet(nil)
	contains(t, a.read(body), "one b")
}

func TestSyncConflict(t *testing.T) {
	for name, ours := range map[string]string{
		body: swap("two", "two b"),
		// A page never merges, also when the lines are far apart.
		"sprints/roadmap.md": swap("six", "six b"),
	} {
		t.Run(filepath.Base(name), func(t *testing.T) {
			_, a, b := machines(t)
			theirs := swap("two", "two a")
			both(a, b, name, theirs, ours)
			event := func(id string) func() { return func() { b.write(plan+"progress/events/"+id+".json", "{}\n") } }
			contains(t, b.command(false, event("E1")), name+" was changed on this machine and in the plan repo", b.path(name))
			mixed := b.read(name)
			contains(t, mixed, "<<<<<<< this machine ", ">>>>>>> plan repo ", "two a\n")
			if strings.Count(ours, " b\n") != strings.Count(mixed, " b\n") {
				t.Errorf("the text of this machine is lost:\n%s", mixed)
			}
			// Later commands say it again, leave the file alone and share everything else.
			contains(t, b.command(false, event("E2")), name)
			a.quiet(nil)
			if b.read(name) != mixed || a.read(name) != theirs || a.read(plan+"progress/events/E1.json") == "" || a.read(plan+"progress/events/E2.json") == "" {
				t.Errorf("after two commands:\n%s\non the other machine:\n%s", b.read(name), a.read(name))
			}
			// The file changes there again: it is not written over, and the settled text wins no line back.
			a.quiet(func() { a.write(name, theirs+"more\n") })
			contains(t, b.command(false, event("E3")), name, "Settle that first")
			if b.read(name) != mixed {
				t.Error("the file with the conflict was overwritten")
			}
			b.write(name, strings.Replace(theirs, "six", "six b", 1))
			said := b.command(false, nil)
			if name == body {
				if said != "" {
					t.Error(said)
				}
				a.quiet(nil)
				if want := strings.Replace(theirs, "six", "six b", 1) + "more\n"; a.read(name) != want || b.read(name) != want {
					t.Errorf("settled: %q and %q", a.read(name), b.read(name))
				}
				b.clean()
			} else {
				contains(t, said, name) // both changed the page again, so a person decides again
			}
		})
	}
}

// TestSyncConflictInFence: markers in a code fence may be an example, but those of agi never are, whatever a
// person did to the file with git.
func TestSyncConflictInFence(t *testing.T) {
	text := "text\n```\ncode\n```\n"
	for name, do := range map[string]func(b *machine){
		"nothing":   func(*machine) {},
		"add":       func(b *machine) { b.git("add", ".") },
		"reset":     func(b *machine) { b.git("reset", "-q") },
		"commit -a": func(b *machine) { b.git("commit", "-q", "-a", "--allow-empty", "-m", "by hand") },
		"clone lost its refs": func(b *machine) {
			for _, ref := range strings.Fields(b.git("for-each-ref", "--format=%(refname)", "refs/agi/open")) {
				b.git("update-ref", "-d", ref)
			}
		},
	} {
		for _, file := range []string{body, "sprints/roadmap.md"} {
			t.Run(name+" "+filepath.Base(file), func(t *testing.T) {
				_, a, b := machines(t)
				a.quiet(func() { a.write(file, text) })
				b.quiet(nil)
				theirs := strings.Replace(text, "code", "code a", 1)
				both(a, b, file, theirs, strings.Replace(text, "code", "code b", 1))
				for range 2 {
					contains(t, b.command(false, nil), file)
					do(b)
				}
				a.quiet(func() { a.write(plan+"tickets/T2.json", "{}\n") })
				contains(t, b.command(false, nil), file) // also after a later merge
				a.quiet(nil)
				if a.read(file) != theirs {
					t.Errorf("the other machine got %q", a.read(file))
				}
				b.write(file, strings.Replace(text, "code", "code c", 1))
				b.quiet(nil)
				b.clean()
				// The same lines as an example, without a conflict.
				b.quiet(func() { b.write(file, "```\n<<<<<<< this machine\na\n=======\nb\n>>>>>>> plan repo\n```\n") })
				b.clean()
			})
		}
	}
	// A conflict of git itself is one as long as git says so.
	t.Run("merge of a person", func(t *testing.T) {
		_, a, _ := machines(t)
		a.quiet(func() { a.write(body, text) })
		a.write(body, strings.Replace(text, "code", "code a", 1))
		stash := a.git("stash", "create")
		a.write(body, strings.Replace(text, "code", "code b", 1))
		a.quiet(nil)
		_, _ = a.c.Git(t.Context(), "stash", "apply", stash)
		for range 2 {
			contains(t, a.command(false, nil), body)
			contains(t, a.git("ls-files", "-u"), body)
		}
	})
}

// TestSyncAfterACrash stops a sync at each point, as a kill would. Meanwhile a body is edited and the remote
// moves on. The next command loses nothing and leaves no trace.
func TestSyncAfterACrash(t *testing.T) {
	crash := errors.New("crash")
	for _, c := range []struct {
		point, file string
		conflict    bool
	}{
		{"committed", "", false}, {"merge", "", false}, {"next", "", false}, {"file", body, false},
		{"file", plan + "tickets/T2.json", false}, {"removed", "", false}, {"index", "", false}, {"branch", "", false}, {"branch", "", true},
	} {
		t.Run(c.point+filepath.Base(c.file), func(t *testing.T) {
			_, a, b := machines(t)
			a.write(plan+"tickets/T2.json", "{}\n")
			ours := swap("six", "six b")
			if c.conflict {
				ours = swap("two", "two b")
			}
			both(a, b, body, swap("two", "two a"), ours)
			b.write(plan+"progress/events/E1.json", "{}\n")
			stopped := false
			planrepo.SetAt(t, func(point, file string) error {
				if stopped || point != c.point || c.file != "" && file != c.file {
					return nil
				}
				stopped = true
				return crash
			})
			b.m.Use()
			if err := b.c.NewSync(false, testLimit).Before(t.Context()); !errors.Is(err, crash) {
				t.Fatalf("no crash: %v", err)
			}
			text := b.read(body) // whole, and either old or new
			if !c.conflict && text != ours && !strings.Contains(text, "two a") {
				t.Errorf("half a file: %q", text)
			}
			b.write(body, text+"later\n")
			a.quiet(func() { a.write(plan+"tickets/T3.json", "{}\n"); a.write(body, a.read(body)[len("one\n"):]) })
			said := b.command(false, nil)
			got := b.read(body)
			contains(t, got, "later\n", "two a\n", " b\n")
			if c.conflict {
				contains(t, said, body)
				return
			}
			if said != "" || strings.Contains(got, "one\n") {
				t.Errorf("%s\n%s", said, got)
			}
			a.quiet(nil)
			if a.read(body) != got || a.read(plan+"progress/events/E1.json") == "" || b.read(plan+"tickets/T3.json") == "" {
				t.Errorf("the machines differ:\n%s\n%s", a.read(body), got)
			}
			b.clean()
		})
	}
}

// TestSyncWhileAnEditorWrites changes a body at each point of a sync that brings in a change of it.
func TestSyncWhileAnEditorWrites(t *testing.T) {
	_, a, b := machines(t)
	for i, point := range []string{"merge", "next", "file"} {
		const line = "one\n"
		mark := string(rune('A' + i))
		a.quiet(func() { a.write(body, mark+a.read(body)) })
		done := false
		planrepo.SetAt(t, func(at, _ string) error {
			if at == point && !done {
				done = true
				b.write(body, b.read(body)+line)
			}
			return nil
		})
		b.quiet(nil)
		b.quiet(nil)
		if got := b.read(body); !done || !strings.HasPrefix(got, mark) || strings.Count(got, line) != i+2 {
			t.Errorf("%s: %q", point, got)
		}
		a.quiet(nil)
		if a.read(body) != b.read(body) {
			t.Errorf("%s: the edit did not arrive", point)
		}
	}
	b.clean()
}

// TestSyncStops: states of the remote that agi does not follow. The change of this machine and the plans stay.
func TestSyncStops(t *testing.T) {
	r, a, b := machines(t)
	b.quiet(nil)
	refused := func(name string, parts ...string) {
		t.Helper()
		head := b.git("rev-parse", "refs/remotes/origin/main")
		was := r.A.Git("ls-remote", r.URL())
		event := plan + "progress/events/" + name + ".json"
		contains(t, b.command(false, func() { b.write(event, "{}\n") }), parts...)
		if b.read(event) == "" || b.read(body) == "" || b.read("plan-repo.json") != planrepotest.Settings {
			t.Errorf("%s: a file is gone", name)
		}
		if out := b.git("status", "--porcelain"); out != "" {
			t.Errorf("%s: git status: %s", name, out)
		}
		if now := r.A.Git("ls-remote", r.URL()); now != was {
			t.Errorf("%s: something was pushed", name)
		}
		if b.git("rev-parse", "HEAD") == head {
			t.Errorf("%s: the change is not committed", name)
		}
	}
	good := r.A.Git("rev-parse", "HEAD")
	push := func(message string, change func()) {
		t.Helper()
		change()
		r.A.Commit(message)
		r.A.Git("push", "-q")
	}
	push("ignore", func() { r.A.Write(".gitignore", "*.x\n") })
	refused("tree", ".gitignore", "agi does not use commit")
	push("newer", func() {
		r.A.Git("rm", "-q", ".gitignore")
		r.A.Write("plan-repo.json", strings.Replace(planrepotest.Settings, "\"format\": 1", "\"format\": 9", 1))
	})
	refused("newer", "plan-repo.json", "agi self-update", "keeps the plans it has")
	push("broken", func() { r.A.Write("plan-repo.json", "{") })
	refused("broken", "plan-repo.json", "invalid JSON")
	push("settings gone", func() { r.A.Git("rm", "-q", "plan-repo.json") })
	refused("gone", "plan-repo.json", "was deleted in the plan repo")

	last := r.A.Git("rev-parse", "HEAD")
	r.A.Git("push", "-q", "-f", "origin", good+":refs/heads/main")
	refused("rewritten", "was rewritten", b.c.Home)
	r.A.Git("push", "-q", "origin", last+":refs/heads/main")
	r.A.Git("push", "-q", "origin", "HEAD:refs/heads/other")
	r.A.Git("--git-dir="+r.Remote, "update-ref", "-d", "refs/heads/main")
	refused("deleted", "no longer has the branch main")
	r.A.Git("push", "-q", "origin", last+":refs/heads/main")

	// Once the remote is good again everything arrives.
	push("repaired", func() { r.A.Write("plan-repo.json", planrepotest.Settings) })
	b.quiet(nil)
	b.clean()
	a.quiet(nil)
	for _, name := range []string{"tree", "newer", "broken", "gone", "rewritten", "deleted"} {
		if a.read(plan+"progress/events/"+name+".json") == "" {
			t.Errorf("%s did not arrive", name)
		}
	}

	// A record that changed on both sides cannot be merged. A person settles it with git.
	both(a, b, plan+"plan.json", `{"a": 1}`, `{"b": 1}`)
	before := b.read(plan + "plan.json")
	said := b.command(false, nil)
	contains(t, said, plan+"plan.json was changed on this machine and in the plan repo", "git rebase --autostash origin/main", "git rebase --continue")
	if b.read(plan+"plan.json") != before {
		t.Error("the record changed")
	}
	b.m.Use()
	if _, err := b.c.Git(t.Context(), "rebase", "origin/main"); err == nil {
		t.Fatal("no conflict")
	}
	contains(t, b.command(false, nil), "by hand", "git rebase --abort")
	b.write(plan+"plan.json", `{"a": 1, "b": 1}`)
	b.git("add", "-A")
	b.git("rebase", "--continue")
	contains(t, b.command(false, nil), plan+"plan.json has a text that was never shared") // the one before
	b.quiet(nil)
	b.clean()
}

func TestSyncHoldsBack(t *testing.T) {
	_, a, b := machines(t)
	a.write("notes.txt", "mine")
	a.write(plan+"tickets/T1.json~", "x")
	a.write(plan+"tickets/.tmp-1", "x")
	a.write(plan+"other/T1.json", "{}")
	a.write(plan+"tickets/T5.json", `{"half": `)
	a.write(plan+"tickets/T9.md", "no record")
	a.write(plan+"epics/E1.json", "{}\n")
	a.write(plan+"epics/E1.md", "half a letter \xc3")
	a.write("sprints/new.md", "draft")
	a.write("plan-repo.json", planrepotest.Settings+" ")
	a.write("sprints/roadmap.md", lines+"eight\n")
	if err := os.Remove(a.path(plan + "tickets/T1.json")); err != nil {
		t.Fatal(err)
	}
	said := a.command(false, nil)
	contains(t, said, "notes.txt is not a file that agi shares", plan+"other/T1.json is not", plan+"tickets/T5.json is not valid JSON",
		plan+"tickets/T9.md describes no record", plan+"epics/E1.md is not UTF-8 text", "sprints/new.md is a new page",
		"plan-repo.json is not a file that agi shares", plan+"tickets/T1.json had been deleted on this machine")
	if a.read(plan+"tickets/T1.json") == "" {
		t.Error("the record is still gone")
	}
	if strings.Contains(said, "~") || strings.Contains(said, ".tmp") {
		t.Errorf("a temporary file is named:\n%s", said)
	}
	b.quiet(nil)
	if out := b.git("show", "--format=", "--name-only", "HEAD"); out != plan+"epics/E1.json\nsprints/roadmap.md" {
		t.Errorf("shared:\n%s", out)
	}
}

func TestSyncSteps(t *testing.T) {
	r, a, b := machines(t)
	planrepo.OnlySteps(t)
	var ran []string
	var block error
	planrepo.BeforeCommit(20, "second", func(context.Context, *planrepo.Clone, []planrepo.CommitFile) error {
		ran = append(ran, "second")
		return nil
	})
	planrepo.BeforeCommit(10, "first", func(_ context.Context, _ *planrepo.Clone, files []planrepo.CommitFile) error {
		for _, f := range files {
			ran = append(ran, f.Path+"="+string(f.Data))
			if strings.Contains(string(f.Data), "token") {
				return errors.New("a secret in " + f.Path)
			}
		}
		return nil
	})
	event := plan + "progress/events/E1.json"
	a.quiet(func() { a.write(event, "{}\n") })
	if got := strings.Join(ran, " "); got != event+"={}\n second "+event+"={}\n second" { // for the commit, then for the push
		t.Errorf("ran %q", got)
	}
	was := a.git("rev-parse", "HEAD")
	contains(t, a.command(false, func() { a.write(body, "a token") }), "first: a secret in "+body)
	if a.git("rev-parse", "HEAD") != was || a.read(body) != "a token" {
		t.Error("the commit was made, or the file is gone")
	}
	a.write(body, lines)

	// A merged text is new, so the step sees it before it is committed.
	both(a, b, body, swap("two", "two a"), swap("six", "six b"))
	ran = nil
	b.quiet(nil)
	contains(t, strings.Join(ran, " "), body+"="+strings.Replace(swap("two", "two a"), "six", "six b", 1))

	// What an after-fetch step writes is pushed at once. Its error keeps everything on this machine.
	planrepo.AfterFetch(1, "claims", func(ctx context.Context, c *planrepo.Clone, commit string) error {
		if out, err := c.Git(ctx, "rev-parse", "refs/remotes/origin/main"); err != nil || strings.TrimSpace(out) != commit {
			t.Errorf("commit = %s, want %s, %v", commit, out, err)
		}
		if block == nil {
			writeText(t, filepath.Join(c.Root, filepath.FromSlash(plan+"progress/events/E2.json")), "{}\n", 0o644)
		}
		return block
	})
	a.quiet(nil)
	remote := r.A.Git("ls-remote", r.URL())
	block = errors.New("an id is taken")
	contains(t, b.command(false, func() { b.write(plan+"progress/events/E3.json", "{}\n") }), "claims: an id is taken")
	if b.read(plan+"progress/events/E2.json") == "" {
		t.Error("what the step wrote did not arrive")
	}
	if r.A.Git("ls-remote", r.URL()) != remote {
		t.Error("something was pushed after a step failed")
	}
	defer func() {
		if recover() == nil {
			t.Error("two steps with one order")
		}
	}()
	planrepo.AfterFetch(1, "other", nil)
}

// TestSyncGivesUp: another machine pushes right before every push.
func TestSyncGivesUp(t *testing.T) {
	r, a, _ := machines(t)
	planrepo.OnlySteps(t)
	tries := 0
	planrepo.AfterFetch(1, "rival", func(context.Context, *planrepo.Clone, string) error {
		tries++
		r.B.Git("pull", "-q")
		r.B.Git("commit", "-q", "--allow-empty", "-m", "rival")
		r.B.Git("push", "-q")
		return nil
	})
	contains(t, a.command(false, func() { a.write(plan+"tickets/T2.json", "{}\n") }), "first, 5 times in a row", "kept on this machine")
	if tries != planrepo.PushTries+1 { // one in Before
		t.Errorf("%d tries", tries)
	}
	planrepo.OnlySteps(t)
	a.quiet(nil)
	a.clean()
}

func TestSyncWithoutAName(t *testing.T) {
	r, a, b := machines(t)
	b.quiet(func() { b.write(plan+"tickets/T2.json", "{}\n") })
	config := filepath.Join(r.A.Home, ".gitconfig")
	text := readText(t, config)
	writeText(t, config, strings.Replace(strings.Replace(text, "name = ana", "", 1), "email = ana@example.com", "", 1), 0o600)
	a.quiet(nil) // reading needs no name
	if a.read(plan+"tickets/T2.json") == "" {
		t.Error("nothing was fetched")
	}
	contains(t, a.command(false, func() { a.write(plan+"tickets/T3.json", "{}\n") }), "git config --global user.email")
	writeText(t, config, text, 0o600)
	a.quiet(nil)
	a.clean()
}

func TestSyncOfAnEmptyRemote(t *testing.T) {
	r := planrepotest.New(t)
	planrepo.AllowFileRemotes(t)
	r.A.Git("--git-dir="+r.Remote, "update-ref", "-d", "refs/heads/main")
	c := locate(t, t.TempDir(), planrepotest.PlanRemote)
	if err := c.Make(t.Context(), planrepotest.Yes); err != nil {
		t.Fatal(err)
	}
	m := &machine{t, r.A, c}
	m.quiet(nil)
	r.A.Write("plan-repo.json", planrepotest.Settings)
	r.A.Commit("set up")
	r.A.Git("push", "-q", "origin", "HEAD:refs/heads/main")
	m.quiet(nil)
	if m.read("plan-repo.json") != planrepotest.Settings {
		t.Error("the first commit did not arrive")
	}
	m.clean()
}

// TestSyncOfManyAgents: commands that run at once on one machine take turns and lose nothing.
func TestSyncOfManyAgents(t *testing.T) {
	_, a, b := machines(t)
	a.m.Use()
	const n = 6
	done := make(chan error, n)
	for i := range n {
		go func() {
			s := a.c.NewSync(false, 60*time.Second)
			err := s.Before(t.Context())
			if err == nil {
				err = os.WriteFile(a.path(plan+"tickets/N"+string(rune('0'+i))+".json"), []byte("{}\n"), 0o644)
			}
			done <- errors.Join(err, s.After(t.Context()))
		}()
	}
	for range n {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	a.clean()
	b.quiet(nil)
	if got, _ := filepath.Glob(b.path(plan + "tickets/N*.json")); len(got) != n {
		t.Errorf("arrived: %v", got)
	}
}

// TestSyncSilentRemote: a server that does not answer holds a command only for the limit, and the lock of the
// clone not at all. The next command does not try.
func TestSyncSilentRemote(t *testing.T) {
	r, a, _ := machines(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a.m.Use()
	config := filepath.Join(r.A.Home, ".gitconfig")
	writeText(t, config, strings.Replace(readText(t, config), "insteadOf = ", "insteadOf = x", 1)+
		"[url \"ssh://git.example.com/\"]\n\tinsteadOf = https://git.example.com/\n", 0o600)
	t.Setenv("GIT_ALLOW_PROTOCOL", "ssh")
	t.Setenv("GIT_SSH_VARIANT", "simple")
	t.Setenv("GIT_SSH_COMMAND", "'"+filepath.ToSlash(exe)+"' -test.run=TestSilentServer --")
	started := filepath.Join(t.TempDir(), "started")
	t.Setenv("SILENT_SERVER", started)
	planrepo.OnlySSH(t)
	done := make(chan error, 1)
	begin := time.Now()
	go func() { done <- a.c.NewSync(false, 2*time.Second).Before(t.Context()) }()
	for deadline := begin.Add(20 * time.Second); readText(t, started) == ""; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("ssh was not started")
		}
	}
	_, unlock, err := a.c.Lock(t.Context())
	if err != nil || len(done) > 0 {
		t.Fatalf("the clone is locked while the server is silent: %v", err)
	}
	unlock()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "did not answer within 2s") {
		t.Errorf("err = %v", err)
	}
	if took := time.Since(begin); took > 10*time.Second {
		t.Errorf("it took %v", took)
	}
	begin = time.Now()
	contains(t, a.command(false, nil), "did not answer a moment ago")
	if took := time.Since(begin); took > 1900*time.Millisecond {
		t.Errorf("the next command took %v", took)
	}
}

// TestSilentServer is the ssh command of TestSyncSilentRemote.
func TestSilentServer(t *testing.T) {
	file := paths.FromOS().Var("SILENT_SERVER")
	if file == "" || len(os.Args) < 3 {
		t.Skip("only for TestSyncSilentRemote")
	}
	writeText(t, file, "x", 0o600)
	time.Sleep(8 * time.Second)
}

func TestQuietEnv(t *testing.T) {
	r := planrepotest.New(t)
	c := r.A.Connect(r).Clone
	get := func(environ ...string) string {
		t.Helper()
		env, err := c.QuietEnv(t.Context(), environ)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(env, " ")
	}
	contains(t, get(), "GIT_SSH_COMMAND=ssh -o BatchMode=yes", "GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never")
	if got := get("GIT_SSH_COMMAND=mine", "GIT_ASKPASS=mine"); strings.Contains(got, "GIT_SSH") || strings.Contains(got, "GIT_ASKPASS") {
		t.Errorf("the settings of the person are replaced: %s", got)
	}
	r.A.Git("config", "--global", "core.sshCommand", "mine")
	r.A.Git("config", "--global", "core.askPass", "mine")
	if got := get(); strings.Contains(got, "GIT_SSH") || strings.Contains(got, "GIT_ASKPASS") {
		t.Errorf("the config of the person is replaced: %s", got)
	}
}

// TestSyncRenames: a file whose name changes only in case, which is one file on some disks, a file that
// becomes a folder, and one name used for both.
func TestSyncRenames(t *testing.T) {
	r, a, b := machines(t)
	b.quiet(nil)
	push := func() {
		t.Helper()
		r.A.Commit("rename")
		r.A.Git("push", "-q")
		b.quiet(nil)
		b.quiet(nil) // nothing of it is taken for a change of this machine
		b.clean()
		if now := r.A.Git("--git-dir="+r.Remote, "rev-parse", "main"); now != r.A.Git("rev-parse", "HEAD") {
			t.Fatalf("something was pushed: %s", r.A.Git("--git-dir="+r.Remote, "show", "--stat", "main"))
		}
	}
	r.A.Git("mv", "sprints/roadmap.md", "sprints/Roadmap.md")
	push()
	r.A.Git("mv", "sprints/Roadmap.md", "sprints/x")
	r.A.Git("mv", "sprints/x", "sprints/roadmap.md")
	r.A.Write("sprints/roadmap.md", lines+"new\n")
	push()
	r.A.Git("rm", "-q", "sprints/roadmap.md")
	r.A.Write("sprints/roadmap.md/index.md", lines)
	push()
	r.A.Git("rm", "-q", "-r", "sprints/roadmap.md")
	r.A.Write("sprints/roadmap.md", lines)
	push()
	if b.read("sprints/roadmap.md") != lines {
		t.Errorf("roadmap: %q", b.read("sprints/roadmap.md"))
	}

	a.quiet(nil)
	b.write("sprints/s1/notes.md", "b")
	b.git("add", "sprints")
	a.write("sprints/s1", "a")
	a.git("add", "sprints")
	a.quiet(nil)
	contains(t, b.command(false, nil), "sprints/s1 is a file in the plan repo")
	if b.read("sprints/s1/notes.md") != "b" {
		t.Error("the page is gone")
	}
	a.quiet(nil)
	if a.read("sprints/s1") != "a" {
		t.Error("the page of the other machine is gone")
	}
}

// TestSyncOfHandMadeCommits: what a person committed in the clone goes through the steps as well, also when a
// later commit took it back.
func TestSyncOfHandMadeCommits(t *testing.T) {
	r, a, b := machines(t)
	planrepo.OnlySteps(t)
	planrepo.BeforeCommit(1, "scan", func(_ context.Context, _ *planrepo.Clone, files []planrepo.CommitFile) error {
		for _, f := range files {
			if strings.Contains(string(f.Data), "token") {
				return errors.New("a secret in " + f.Path)
			}
		}
		return nil
	})
	a.write(body, "a token\n")
	a.git("commit", "-q", "-a", "-m", "by hand")
	contains(t, a.command(false, nil), "scan: a secret in "+body)
	a.write(body, lines+"more\n")
	a.quiet(nil)
	if out := r.A.Git("--git-dir="+r.Remote, "log", "-p", "main"); strings.Contains(out, "token") {
		t.Error("the secret is in the history of the remote")
	}
	b.quiet(nil)
	contains(t, b.read(body), "more\n")
	a.write(body, "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	a.git("commit", "-q", "-a", "-m", "by hand")
	contains(t, a.command(false, nil), body, "holds the markers of a conflict")
	a.clean()
}

// idRE is a marker line that agi wrote.
var idRE = regexp.MustCompile(`(?m)^((?:<<<<<<< this machine|>>>>>>> plan repo)) [0-9a-f]{8}$`)

// TestSyncOfAnEmptiedPage: one side deletes the text of a page and the other changes it.
func TestSyncOfAnEmptiedPage(t *testing.T) {
	_, a, b := machines(t)
	const page = "sprints/roadmap.md"
	both(a, b, page, "", swap("one", "one b"))
	contains(t, b.command(false, nil), page+" was changed on this machine and in the plan repo")
	if got := idRE.ReplaceAllString(b.read(page), "$1"); got != "<<<<<<< this machine\n"+swap("one", "one b")+"=======\n>>>>>>> plan repo\n" {
		t.Errorf("%q", got)
	}
	b.write(page, "settled\n")
	b.git("add", page)
	b.quiet(nil)
	a.quiet(nil)
	if a.read(page) != "settled\n" {
		t.Errorf("%q", a.read(page))
	}
}

func TestSyncDropsStaleLocks(t *testing.T) {
	_, a, b := machines(t)
	old := time.Now().Add(-time.Hour)
	for _, name := range []string{"refs/agi/next", "refs/heads/main", "index"} {
		lock := filepath.Join(b.c.Root, ".git", filepath.FromSlash(name)+".lock")
		writeText(t, lock, "", 0o644)
		if err := os.Chtimes(lock, old, old); err != nil {
			t.Fatal(err)
		}
	}
	a.quiet(func() { a.write(body, "new\n") })
	b.quiet(nil)
	if b.read(body) != "new\n" {
		t.Error("the change did not arrive")
	}
}

// TestSyncOfARemovedPlan: a folder that somebody deleted in the clone is not deleted for the others.
func TestSyncOfARemovedPlan(t *testing.T) {
	_, a, b := machines(t)
	if err := os.RemoveAll(a.path(plan)); err != nil {
		t.Fatal(err)
	}
	contains(t, a.command(false, nil), plan+"plan.json and 2 more had been deleted on this machine")
	arrived := func() {
		t.Helper()
		b.quiet(nil)
		for _, m := range []*machine{a, b} {
			if m.read(body) != lines || m.read(plan+"tickets/T1.json") == "" || m.read(plan+"plan.json") == "" {
				t.Errorf("%s: the plan is gone", m.m.Name)
			}
			m.clean()
		}
	}
	arrived()
	// Also when the deletion is a commit, and beside another change.
	a.git("rm", "-q", "-r", plan)
	a.git("commit", "-q", "-m", "by hand")
	contains(t, a.command(false, func() { a.write("sprints/roadmap.md", "new\n") }), "had been deleted on this machine")
	arrived()
	if b.read("sprints/roadmap.md") != "new\n" {
		t.Error("the other change did not arrive")
	}
	for i := range 14 {
		a.write("file"+string(rune('a'+i)), "x")
	}
	if said := a.command(false, nil); strings.Count(said, "\n") != 10 || !strings.Contains(said, "4 more files are not shared") {
		t.Errorf("notes:\n%s", said)
	}
}

// TestSyncAfterARewriteDuringACommand: the push must not bring back what was taken out since the fetch.
func TestSyncAfterARewriteDuringACommand(t *testing.T) {
	r, a, b := machines(t)
	good := a.git("rev-parse", "HEAD")
	a.quiet(func() { a.write(plan+"progress/events/E1.json", "{}\n") })
	said := b.command(false, func() {
		b.write(plan+"progress/events/E2.json", "{}\n")
		r.A.Git("push", "-q", "-f", "origin", good+":refs/heads/main")
	})
	contains(t, said, "was rewritten")
	if at := r.A.Git("--git-dir="+r.Remote, "rev-parse", "main"); at != good {
		t.Errorf("the remote has %s, want %s", at, good)
	}
	if b.read(plan+"progress/events/E2.json") == "" {
		t.Error("the change is gone")
	}
}

// TestSyncThingsInTheWay: agi finds out before it starts to write, so it can go on with everything else later.
func TestSyncThingsInTheWay(t *testing.T) {
	_, a, b := machines(t)
	b.write("sprints/shop", "mine")
	a.write("sprints/shop/one.md", "one")
	a.git("add", "sprints")
	a.quiet(nil)
	event := func() { b.write(plan+"progress/events/E1.json", "{}\n") }
	contains(t, b.command(false, event), "sprints/shop/one.md is new in the plan repo", b.path("sprints/shop"))
	if b.read("sprints/shop") != "mine" || b.git("for-each-ref", "refs/agi/next") != "" || b.git("status", "--porcelain") != "?? sprints/shop" {
		t.Error("agi began to write")
	}
	if err := os.Remove(b.path("sprints/shop")); err != nil {
		t.Fatal(err)
	}
	b.quiet(nil)
	b.clean()

	// A file becomes a folder and back, each time with a crash after the removal and before the branch moves.
	crash := errors.New("crash")
	for i, point := range []string{"removed", "branch"} {
		for _, step := range []struct{ gone, new string }{{"sprints/shop/one.md", "sprints/shop"}, {"sprints/shop", "sprints/shop/one.md"}} {
			a.git("rm", "-q", step.gone)
			a.write(step.new, "text")
			a.git("add", "sprints")
			a.command(false, nil)
			b.m.Use()
			planrepo.SetAt(t, func(at, _ string) error {
				if at == point {
					return crash
				}
				return nil
			})
			if err := b.c.NewSync(false, testLimit).Before(t.Context()); !errors.Is(err, crash) {
				t.Fatalf("%d: %v", i, err)
			}
			planrepo.SetAt(t, func(string, string) error { return nil })
			b.quiet(nil)
			b.clean()
			if b.read(step.new) != "text" {
				t.Errorf("%s: %s did not arrive", point, step.new)
			}
		}
	}
	b.write("sprints/shop/draft.md", "mine")
	a.git("rm", "-q", "sprints/shop/one.md")
	a.write("sprints/shop", "text")
	a.git("add", "sprints")
	a.command(false, nil)
	contains(t, b.command(false, nil), "sprints/shop is new in the plan repo", b.path("sprints/shop/draft.md"))
	if b.read("sprints/shop/one.md") != "text" || b.read("sprints/shop/draft.md") != "mine" {
		t.Error("a page is gone")
	}
}

// TestSyncOfABrokenClone: the message names the cause.
func TestSyncOfABrokenClone(t *testing.T) {
	_, a, b := machines(t)
	both(a, b, body, "a\n", "b\n")
	b.write("plan-repo.json", "{")
	contains(t, b.command(false, nil), "plan-repo.json", "invalid JSON")
	if b.read(body) != "b\n" {
		t.Error("the body changed")
	}
}

// TestSyncAfterAFetchByHand: git fetch in the clone moves refs/remotes/origin/main to a commit that nobody
// checked. agi writes nothing of it, neither with a fetch of its own nor without.
func TestSyncAfterAFetchByHand(t *testing.T) {
	r, _, b := machines(t)
	good := r.A.Git("rev-parse", "HEAD")
	blob := object(t, r.A, "blob", []byte("x"))
	up := tree(t, r.A, [2]string{"100644 escaped.txt", blob})
	settings := r.A.Git("rev-parse", "HEAD:plan-repo.json")
	bad := tree(t, r.A, [2]string{"40000 ..", up}, [2]string{"100644 plan-repo.json", settings})
	commit := object(t, r.A, "commit", []byte("tree "+bad+"\nparent "+good+"\nauthor x <x@x> 1 +0000\ncommitter x <x@x> 1 +0000\n\nx\n"))
	// During a command, which then does not fetch again before it pushes.
	contains(t, b.command(false, func() {
		r.A.Git("push", "-q", "origin", commit+":refs/heads/main")
		r.B.Git("-C", b.c.Root, "fetch", "-q")
		b.write(plan+"progress/events/E1.json", "{}\n")
	}), "agi does not use commit", "leaves its folder")
	if at := b.git("rev-parse", "refs/remotes/origin/main"); at != commit {
		t.Fatalf("origin/main = %s", at)
	}
	for range 2 {
		contains(t, b.command(false, nil), "agi does not use commit", "leaves its folder")
	}
	if _, err := os.Lstat(filepath.Join(b.c.Home, "escaped.txt")); err == nil {
		t.Error("a file was written outside the clone")
	}
	if out := b.git("for-each-ref", "refs/agi/next"); out != "" || b.git("rev-parse", "HEAD") == commit {
		t.Errorf("agi began to use the commit: %s", out)
	}

	// The server is repaired by force, which is no rewritten history for whoever never used the commit.
	r.A.Git("push", "-q", "-f", "origin", good+":refs/heads/main")
	b.quiet(nil)
	last := b.git("rev-parse", "HEAD")
	// A fetch by hand does not hide a history that was rewritten either.
	r.A.Git("push", "-q", "-f", "origin", good+":refs/heads/main")
	r.B.Git("-C", b.c.Root, "fetch", "-q")
	contains(t, b.command(false, nil), "was rewritten")
	if at := r.A.Git("--git-dir="+r.Remote, "rev-parse", "main"); at != good || last == good {
		t.Errorf("the remote has %s: something was pushed back", at)
	}
}
